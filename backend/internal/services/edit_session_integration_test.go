package services_test

import (
	"context"
	"os"
	"testing"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/services"
)

func TestEditSessionLock(t *testing.T) {
	url := os.Getenv("WF_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("WF_TEST_DATABASE_URL non défini")
	}
	db := openIsolated(t, url, "wf_editsession")
	if err := db.AutoMigrate(&models.User{}, &models.DocumentEditSession{}, &models.DocumentEditParticipant{}); err != nil {
		t.Fatal(err)
	}
	users := repository.NewUserRepository(db)
	mk := func(email, first string) *models.User {
		u := &models.User{Email: email, FirstName: first, LastName: "T", PasswordHash: "x", Role: models.RoleUser, IsActive: true}
		if err := users.Create(u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	a, b, c := mk("a@t.l", "Ama"), mk("b@t.l", "Bob"), mk("c@t.l", "Cleo")
	svc := services.NewEditSessionService(db, users)
	ctx := context.Background()
	const doc = uint(42)

	if err := svc.Check(ctx, doc, c.ID); err != nil {
		t.Fatalf("document libre bloqué: %v", err)
	}
	if err := svc.Join(ctx, doc, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Join(ctx, doc, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Check(ctx, doc, a.ID); err != nil {
		t.Fatalf("participant bloqué: %v", err)
	}
	err := svc.Check(ctx, doc, c.ID)
	le, ok := services.IsEditLock(err)
	if !ok || len(le.Editors) != 2 {
		t.Fatalf("non-participant non bloqué: %v", err)
	}
	if err := svc.Check(ctx, doc, 0); err == nil {
		t.Fatal("visiteur externe non bloqué")
	}
	if err := svc.Check(ctx, 99, c.ID); err != nil {
		t.Fatal("autre document bloqué")
	}

	// La version de la session est mémorisée tant que la session vit.
	svc.SetSessionVersion(ctx, doc, 7)
	if v := svc.SessionVersionID(ctx, doc); v == nil || *v != 7 {
		t.Fatal("version de session perdue")
	}

	// Un participant parti : l'autre garde l'édition, le document reste verrouillé.
	svc.Leave(ctx, doc, a.ID)
	if err := svc.Check(ctx, doc, c.ID); err == nil {
		t.Fatal("document libéré alors que Bob édite encore")
	}
	// Dernier parti : accessible tout de suite, mais la version de session survit au délai de grâce.
	svc.Leave(ctx, doc, b.ID)
	if err := svc.Check(ctx, doc, c.ID); err != nil {
		t.Fatalf("document non libéré à la fin de l'édition: %v", err)
	}
	if v := svc.SessionVersionID(ctx, doc); v == nil {
		t.Fatal("la sauvegarde de fermeture ne retrouverait plus sa version")
	}
	// Après le délai de grâce, la session est refermée.
	db.Model(&models.DocumentEditSession{}).Where("document_id = ?", doc).Update("last_activity_at", time.Now().Add(-10*time.Minute))
	_ = svc.Check(ctx, doc, c.ID)
	if v := svc.SessionVersionID(ctx, doc); v != nil {
		t.Fatal("session non refermée après le délai de grâce")
	}

	// Présence expirée (onglet fermé sans prévenir) : libéré.
	_ = svc.Join(ctx, doc, a.ID)
	db.Model(&models.DocumentEditParticipant{}).Where("document_id = ?", doc).Update("last_seen_at", time.Now().Add(-5*time.Minute))
	if err := svc.Check(ctx, doc, c.ID); err != nil {
		t.Fatalf("présence expirée toujours bloquante: %v", err)
	}
}
