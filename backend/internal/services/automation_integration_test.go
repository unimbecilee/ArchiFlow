package services_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/seed"
	"archiflow/backend/internal/services"
)

func TestAutomationRules(t *testing.T) {
	url := os.Getenv("WF_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("WF_TEST_DATABASE_URL non défini")
	}
	db := openIsolated(t, url, "wf_automation")
	if err := db.AutoMigrate(&models.User{}, &models.Folder{}, &models.Document{}, &models.DocumentVersion{},
		&models.Workflow{}, &models.WorkflowStep{}, &models.WorkflowApprover{}, &models.WorkflowInstance{},
		&models.WorkflowApproval{}, &models.WorkflowDelegation{}, &models.WorkflowEvent{}, &models.WorkflowConsultation{},
		&models.Tag{}, &models.DocumentTagLink{}, &models.AutomationRule{}, &models.AutomationRun{}); err != nil {
		t.Fatal(err)
	}
	seed.SyncSystemWorkflows(db)
	users := repository.NewUserRepository(db)
	rec := &recorder{}
	wf := services.NewWorkflowServiceWithNotifier(repository.NewWorkflowRepository(db), repository.NewDocumentRepository(db),
		repository.NewCollaborationRepository(db), users, rec, nil)
	svc := services.NewAutomationService(db, repository.NewFolderRepository(db), repository.NewCollaborationRepository(db), wf)
	ctx := context.Background()

	owner := &models.User{Email: "o@test.local", PasswordHash: "x", Role: models.RoleUser, IsActive: true}
	if err := users.Create(owner); err != nil {
		t.Fatal(err)
	}
	mgr := &models.User{Email: "m@test.local", PasswordHash: "x", Role: models.RoleManager, IsActive: true}
	if err := users.Create(mgr); err != nil {
		t.Fatal(err)
	}
	parent := &models.Folder{Name: "Factures", OwnerID: owner.ID}
	db.Create(parent)
	child := &models.Folder{Name: "2026", OwnerID: owner.ID, ParentID: &parent.ID}
	db.Create(child)
	mk := func(name string, folder *uint, scan string) *models.Document {
		d := &models.Document{Title: name, FileName: name, OwnerID: owner.ID, FolderID: folder, Status: models.DocumentStatusDraft,
			Classification: models.ClassificationInternal, CurrentVersionNumber: 1, ScanStatus: scan, MimeType: "application/pdf"}
		if err := db.Create(d).Error; err != nil {
			t.Fatal(err)
		}
		return d
	}

	// Validation des règles.
	if err := svc.Create(ctx, &models.AutomationRule{Name: "x"}); !errors.Is(err, services.ErrAutomationInvalid) {
		t.Fatalf("règle sans action acceptée: %v", err)
	}
	if err := svc.Create(ctx, &models.AutomationRule{Name: "Mauvais circuit", AddTags: "a", StartWorkflowID: ptr(uint(9999))}); !errors.Is(err, services.ErrAutomationInvalid) {
		t.Fatalf("circuit inconnu accepté: %v", err)
	}
	var express models.Workflow
	db.Where("name = ?", "Validation express").First(&express)
	rule := &models.AutomationRule{Name: "Factures PDF", Enabled: true, FolderID: &parent.ID, IncludeSubfolders: true,
		FileExtensions: ".PDF, docx", SetClassification: models.ClassificationPublic, AddTags: "facture, à traiter",
		StartWorkflowID: &express.ID, CreatedByID: owner.ID}
	if err := svc.Create(ctx, rule); err != nil {
		t.Fatalf("création: %v", err)
	}
	if rule.FileExtensions != "pdf,docx" {
		t.Fatalf("extensions non normalisées: %q", rule.FileExtensions)
	}

	// Antivirus pas fini : on rejoue plus tard, rien n'est appliqué.
	pending := mk("a.pdf", &child.ID, models.ScanStatusPending)
	if err := svc.Evaluate(ctx, pending.ID); !errors.Is(err, services.ErrAutomationScanPending) {
		t.Fatalf("analyse en cours ignorée: %v", err)
	}
	// Document infecté : jamais.
	inf := mk("b.pdf", &child.ID, models.ScanStatusInfected)
	_ = svc.Evaluate(ctx, inf.ID)

	// Correspondance : sous-dossier + extension.
	ok := mk("facture.pdf", &child.ID, models.ScanStatusClean)
	if err := svc.Evaluate(ctx, ok.ID); err != nil {
		t.Fatal(err)
	}
	var got models.Document
	db.First(&got, ok.ID)
	var run models.AutomationRun
	db.Where("document_id = ?", ok.ID).First(&run)
	if got.Classification != models.ClassificationPublic || got.Status != models.DocumentStatusValidation {
		t.Logf("run: %s %s", run.Status, run.Detail)
		t.Fatalf("actions non appliquées: classification=%s statut=%s", got.Classification, got.Status)
	}
	var links int64
	db.Model(&models.DocumentTagLink{}).Where("document_id = ?", ok.ID).Count(&links)
	if links != 2 {
		t.Fatalf("étiquettes: %d", links)
	}
	// Idempotent.
	_ = svc.Evaluate(ctx, ok.ID)
	var runs int64
	db.Model(&models.AutomationRun{}).Where("document_id = ?", ok.ID).Count(&runs)
	if runs != 1 {
		t.Fatalf("règle appliquée %d fois", runs)
	}
	// Hors périmètre : mauvais dossier, mauvaise extension, sans sous-dossiers.
	for name, d := range map[string]*models.Document{
		"racine":    mk("c.pdf", nil, models.ScanStatusClean),
		"extension": mk("d.png", &child.ID, models.ScanStatusClean),
	} {
		_ = svc.Evaluate(ctx, d.ID)
		var n int64
		db.Model(&models.AutomationRun{}).Where("document_id = ?", d.ID).Count(&n)
		if n != 0 {
			t.Errorf("%s : règle appliquée à tort", name)
		}
	}
	rule.IncludeSubfolders = false
	if _, err := svc.Update(ctx, rule.ID, rule); err != nil {
		t.Fatal(err)
	}
	sub := mk("e.pdf", &child.ID, models.ScanStatusClean)
	_ = svc.Evaluate(ctx, sub.ID)
	var n int64
	db.Model(&models.AutomationRun{}).Where("document_id = ?", sub.ID).Count(&n)
	if n != 0 {
		t.Error("sous-dossier pris en compte alors que l'option est désactivée")
	}
	// Règle désactivée.
	rule.Enabled, rule.IncludeSubfolders = false, true
	svc.Update(ctx, rule.ID, rule)
	off := mk("f.pdf", &child.ID, models.ScanStatusClean)
	_ = svc.Evaluate(ctx, off.ID)
	db.Model(&models.AutomationRun{}).Where("document_id = ?", off.ID).Count(&n)
	if n != 0 {
		t.Error("règle désactivée appliquée")
	}
}

func ptr[T any](v T) *T { return &v }
