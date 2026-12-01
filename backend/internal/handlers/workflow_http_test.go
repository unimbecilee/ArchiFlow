package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"archiflow/backend/internal/handlers"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/seed"
	"archiflow/backend/internal/services"

	"github.com/labstack/echo/v4"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Parcours HTTP complet du workflow sur une vraie base PostgreSQL (ignoré sans WF_TEST_DATABASE_URL).

type quiet struct{}

func (quiet) Send(uint, string, string, string, string) error { return nil }
func (quiet) SendMany([]uint, string, string, string, string) {}

func TestWorkflowHTTPFlow(t *testing.T) {
	url := os.Getenv("WF_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("WF_TEST_DATABASE_URL non défini")
	}
	db := openIsolated(t, url, "wf_http")
	if err := db.AutoMigrate(&models.User{}, &models.Folder{}, &models.Document{}, &models.DocumentVersion{},
		&models.Workflow{}, &models.WorkflowStep{}, &models.WorkflowApprover{}, &models.WorkflowInstance{},
		&models.WorkflowApproval{}, &models.WorkflowDelegation{}, &models.WorkflowEvent{}, &models.WorkflowConsultation{}); err != nil {
		t.Fatal(err)
	}
	seed.SyncSystemWorkflows(db)
	repo := repository.NewWorkflowRepository(db)
	users := repository.NewUserRepository(db)
	svc := services.NewWorkflowServiceWithNotifier(repo, repository.NewDocumentRepository(db), repository.NewCollaborationRepository(db), users, quiet{}, nil)
	del := services.NewWorkflowDelegationServiceWithNotifier(repo, users, quiet{}, nil)
	h := handlers.NewWorkflowHandler(svc, del, nil)

	mk := func(role string) *models.User {
		u := &models.User{Email: role + "@t.local", PasswordHash: "x", Role: role, IsActive: true}
		if err := users.Create(u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	owner, mgr, admin := mk(models.RoleUser), mk(models.RoleManager), mk(models.RoleAdmin)
	doc := &models.Document{Title: "Contrat", OwnerID: owner.ID, Status: models.DocumentStatusDraft, Classification: models.ClassificationConfidential, CurrentVersionNumber: 1, ContentSHA256: "f00"}
	db.Create(doc)
	db.Create(&models.DocumentVersion{DocumentID: doc.ID, VersionNumber: 1})

	e := echo.New()
	g := e.Group("/api", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			id, _ := strconv.Atoi(c.Request().Header.Get("X-User"))
			c.Set("userID", uint(id))
			c.Set("role", c.Request().Header.Get("X-Role"))
			return next(c)
		}
	})
	g.GET("/workflows/route", h.Route)
	g.POST("/workflows/validation/start", h.StartValidation)
	g.GET("/workflows/instances/pending", h.Pending)
	g.GET("/workflows/instances/:id", h.GetInstance)
	g.POST("/workflows/instances/:id/approve", h.Approve)
	g.POST("/workflows/instances/:id/reject", h.Reject)
	g.POST("/workflows/instances/:id/return", h.Return)
	g.POST("/workflows/instances/:id/resubmit", h.Resubmit)
	g.GET("/workflows/delegates", h.ListDelegates)
	g.GET("/workflows/delegations", h.ListDelegations)
	g.POST("/workflows/delegations", h.CreateDelegation)
	g.DELETE("/workflows/delegations/:id", h.RevokeDelegation)

	call := func(method, path string, u *models.User, body string) (int, map[string]any) {
		var rd *strings.Reader
		if body != "" {
			rd = strings.NewReader(body)
		} else {
			rd = strings.NewReader("")
		}
		req := httptest.NewRequest(method, path, rd)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User", strconv.Itoa(int(u.ID)))
		req.Header.Set("X-Role", u.Role)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	data := func(m map[string]any) map[string]any { d, _ := m["data"].(map[string]any); return d }

	// Circuit prévu pour un document confidentiel : trois étapes applicables.
	code, out := call("GET", fmt.Sprintf("/api/workflows/route?document_id=%d", doc.ID), owner, "")
	if code != 200 || len(data(out)["applicable_step_ids"].([]any)) != 3 {
		t.Fatalf("route : %d %v", code, out)
	}
	// Démarrage.
	code, out = call("POST", "/api/workflows/validation/start", owner, fmt.Sprintf(`{"document_id":%d}`, doc.ID))
	if code != 201 || data(out)["workflow_nom"] != "Validation Document" {
		t.Fatalf("start : %d %v", code, out)
	}
	id := int(data(out)["id"].(float64))
	decide := fmt.Sprintf("/api/workflows/instances/%d", id)

	// File d'attente du responsable : pas encore consulté.
	code, out = call("GET", "/api/workflows/instances/pending", mgr, "")
	items, _ := out["data"].([]any)
	if code != 200 || len(items) != 1 || items[0].(map[string]any)["consulte"] != "" {
		t.Fatalf("pending : %d %v", code, out)
	}
	if items[0].(map[string]any)["echeance"] == nil {
		t.Fatal("l'échéance de l'étape doit être exposée")
	}
	// Attestation absente → 422 ; consultation absente → 409.
	if code, out = call("POST", decide+"/approve", mgr, `{"commentaire":"ok"}`); code != 422 || out["code"] != "ATTESTATION_REQUIRED" {
		t.Fatalf("attestation : %d %v", code, out)
	}
	if code, out = call("POST", decide+"/approve", mgr, `{"attestation":true}`); code != 409 || out["code"] != "CONSULTATION_REQUIRED" {
		t.Fatalf("consultation : %d %v", code, out)
	}
	svc.RecordConsultation(doc.ID, mgr.ID, mgr.Role, models.ConsultationPreview)
	// Renvoi sans motif → 422.
	if code, out = call("POST", decide+"/return", mgr, `{"attestation":true}`); code != 422 || out["code"] != "COMMENT_REQUIRED" {
		t.Fatalf("motif : %d %v", code, out)
	}
	// Champ inconnu refusé (corps strict).
	if code, _ = call("POST", decide+"/approve", mgr, `{"attestation":true,"x":1}`); code != 400 {
		t.Fatalf("corps strict : %d", code)
	}
	// Un non-approbateur reçoit 403.
	if code, out = call("POST", decide+"/approve", owner, `{"attestation":true}`); code != 403 || out["code"] != "NOT_APPROVER" {
		t.Fatalf("non approbateur : %d %v", code, out)
	}
	// Décision valide.
	if code, out = call("POST", decide+"/approve", mgr, `{"attestation":true,"commentaire":"conforme"}`); code != 200 {
		t.Fatalf("approve : %d %v", code, out)
	}
	// Détail : étapes, chronologie, preuve.
	code, out = call("GET", decide, admin, "")
	d := data(out)
	steps, _ := d["etapes"].([]any)
	events, _ := d["evenements"].([]any)
	appr, _ := d["approvals"].([]any)
	if code != 200 || len(steps) != 3 || len(events) < 3 || len(appr) != 1 {
		t.Fatalf("détail : %d %v", code, out)
	}
	first := appr[0].(map[string]any)
	if first["attested"] != true || first["consulted_kind"] != "preview" || first["content_sha256"] != "f00" {
		t.Fatalf("preuve : %v", first)
	}
	if steps[1].(map[string]any)["statut"] != "EN_COURS" || steps[1].(map[string]any)["condition"] == "" {
		t.Fatalf("étape confidentialité attendue en cours : %v", steps[1])
	}
	// Délégation : un responsable délègue à l'utilisateur ; liste et révocation.
	code, out = call("POST", "/api/workflows/delegations", mgr, fmt.Sprintf(`{"delegate_id":%d,"end_at":"%s"}`, owner.ID, time.Now().AddDate(0, 0, 30).Format("2006-01-02")))
	if code != 201 {
		t.Fatalf("délégation : %d %v", code, out)
	}
	did := int(data(out)["id"].(float64))
	code, out = call("GET", "/api/workflows/delegations", owner, "")
	rows, _ := out["data"].([]any)
	if code != 200 || len(rows) != 1 || rows[0].(map[string]any)["direction"] != "recue" {
		t.Fatalf("liste délégations : %d %v", code, out)
	}
	if code, _ = call("DELETE", "/api/workflows/delegations/"+strconv.Itoa(did), owner, ""); code != 400 {
		t.Fatalf("seul le délégant révoque : %d", code)
	}
	if code, _ = call("DELETE", "/api/workflows/delegations/"+strconv.Itoa(did), mgr, ""); code != http.StatusOK {
		t.Fatalf("révocation : %d", code)
	}
	if code, out = call("GET", "/api/workflows/delegates", mgr, ""); code != 200 || len(out["data"].([]any)) < 2 {
		t.Fatalf("annuaire : %d %v", code, out)
	}
}

// openIsolated ouvre la base dans un schéma dédié au paquet de test : les paquets de test tournent en
// parallèle et ne doivent pas se supprimer mutuellement leurs tables.
func openIsolated(t *testing.T, url, schema string) *gorm.DB {
	t.Helper()
	admin, err := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connexion : %v", err)
	}
	if err := admin.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error; err != nil {
		t.Fatal(err)
	}
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	db, err := gorm.Open(postgres.Open(url+sep+"search_path="+schema), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connexion (schéma) : %v", err)
	}
	return db
}
