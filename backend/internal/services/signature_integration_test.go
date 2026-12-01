package services_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/services"
	"archiflow/backend/internal/utils"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestSignatureLifecycle(t *testing.T) {
	dsn := os.Getenv("WF_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("WF_TEST_DATABASE_URL non défini")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Document{}, &models.DocumentSignature{}); err != nil {
		t.Fatal(err)
	}
	hash, _ := utils.HashPassword("Secret#2026")
	u := &models.User{Email: fmt.Sprintf("sig%d@test.local", time.Now().UnixNano()), FirstName: "Sena", LastName: "Test", PasswordHash: hash, Role: models.RoleUser, IsActive: true}
	if err := db.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	doc := &models.Document{Title: "Contrat", OwnerID: u.ID, CurrentVersionNumber: 1, MinioBucket: "b", MinioObjectName: "o", ScanStatus: models.ScanStatusClean}
	if err := db.Create(doc).Error; err != nil {
		t.Fatal(err)
	}
	content := "sha-v1"
	svc := services.NewSignatureService(db, repository.NewDocumentRepository(db), repository.NewUserRepository(db), services.NewMFAService()).
		WithHasher(func(ctx context.Context, b, o string) (string, int64, error) { return content, 12, nil })
	ctx := context.Background()
	in := services.SignInput{DocumentID: doc.ID, UserID: u.ID, Password: "Secret#2026", Meaning: "Lu et approuvé", IP: "1.2.3.4"}

	bad := in
	bad.Password = "faux"
	if _, err := svc.Sign(ctx, bad); !errors.Is(err, services.ErrSignatureAuth) {
		t.Fatalf("mauvais mot de passe accepté: %v", err)
	}
	short := in
	short.Meaning = "ok"
	if _, err := svc.Sign(ctx, short); !errors.Is(err, services.ErrSignatureMeaning) {
		t.Fatalf("portée trop courte acceptée: %v", err)
	}
	if _, err := svc.Sign(ctx, in); err != nil {
		t.Fatalf("signature: %v", err)
	}
	if _, err := svc.Sign(ctx, in); !errors.Is(err, services.ErrSignatureDuplicate) {
		t.Fatalf("double signature acceptée: %v", err)
	}
	rep, err := svc.Verify(ctx, doc.ID)
	if err != nil || !rep.AllValid || len(rep.Signatures) != 1 || !rep.Signatures[0].ContentOK {
		t.Fatalf("vérification initiale: %+v %v", rep, err)
	}

	// Fichier remplacé sans nouvelle version : l'altération est détectée.
	content = "sha-tampered"
	rep, _ = svc.Verify(ctx, doc.ID)
	if rep.AllValid || rep.Signatures[0].ContentOK {
		t.Fatal("altération du fichier non détectée")
	}

	// Nouvelle version : l'ancienne signature reste valable, l'empreinte ayant changé légitimement.
	db.Model(doc).Update("current_version_number", 2)
	rep, _ = svc.Verify(ctx, doc.ID)
	if !rep.AllValid || rep.Signatures[0].CurrentFile {
		t.Fatalf("signature d'une version antérieure mal traitée: %+v", rep)
	}

	// Sceau modifié en base : détecté.
	db.Model(&models.DocumentSignature{}).Where("document_id = ?", doc.ID).Update("meaning", "Falsifié")
	rep, _ = svc.Verify(ctx, doc.ID)
	if rep.AllValid || rep.Signatures[0].SealValid {
		t.Fatal("modification de la ligne non détectée")
	}

	// Sceau d'archivage.
	if err := svc.SealDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	rows, _ := svc.List(ctx, doc.ID)
	if len(rows) != 2 || rows[1].Kind != models.SignatureKindSeal {
		t.Fatalf("sceau d'archivage absent: %+v", rows)
	}
}
