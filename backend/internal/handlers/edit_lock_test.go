package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/services"

	"github.com/labstack/echo/v4"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestEditLockGuardHTTP(t *testing.T) {
	dsn := os.Getenv("WF_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("WF_TEST_DATABASE_URL non défini")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	db.Exec("DROP TABLE IF EXISTS document_edit_participants, document_edit_sessions")
	if err := db.AutoMigrate(&models.User{}, &models.DocumentEditSession{}, &models.DocumentEditParticipant{}); err != nil {
		t.Fatal(err)
	}
	users := repository.NewUserRepository(db)
	editor := &models.User{Email: "ed@guard.test", FirstName: "Ama", PasswordHash: "x", Role: models.RoleUser, IsActive: true}
	other := &models.User{Email: "ot@guard.test", FirstName: "Bob", PasswordHash: "x", Role: models.RoleAdmin, IsActive: true}
	for _, u := range []*models.User{editor, other} {
		if err := users.Create(u); err != nil {
			t.Fatal(err)
		}
	}
	svc := services.NewEditSessionService(db, users)
	e := echo.New()
	as := func(uid uint) echo.MiddlewareFunc {
		return func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c echo.Context) error { c.Set("userID", uid); return next(c) }
		}
	}
	ok := func(c echo.Context) error { return c.String(http.StatusOK, "contenu") }
	e.GET("/ed/documents/:id/download", ok, as(editor.ID), EditLockGuard(svc))
	e.GET("/ot/documents/:id/download", ok, as(other.ID), EditLockGuard(svc))
	call := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	if r := call("/ot/documents/7/download"); r.Code != 200 {
		t.Fatalf("document libre refusé: %d", r.Code)
	}
	_ = svc.Join(context.Background(), 7, editor.ID)
	if r := call("/ed/documents/7/download"); r.Code != 200 {
		t.Fatalf("participant refusé: %d", r.Code)
	}
	r := call("/ot/documents/7/download")
	if r.Code != http.StatusLocked || !contains(r.Body.String(), "Ama") || !contains(r.Body.String(), "edit_locked") {
		t.Fatalf("non-participant (même admin) non bloqué: %d %s", r.Code, r.Body.String())
	}
	svc.Leave(context.Background(), 7, editor.ID)
	if r := call("/ot/documents/7/download"); r.Code != 200 {
		t.Fatalf("document non libéré après l'édition: %d", r.Code)
	}
}

func contains(s, sub string) bool { return len(s) >= len(sub) && (func() bool { for i := 0; i+len(sub) <= len(s); i++ { if s[i:i+len(sub)] == sub { return true } }; return false })() }
