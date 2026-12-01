package services

import (
	"testing"
	"time"

	"archiflow/backend/internal/models"
)

func TestLinkTicket(t *testing.T) {
	t.Setenv("JWT_SECRET", "secret")
	tok, err := signTicket("share", "binding", time.Minute, uint(4))
	if err != nil {
		t.Fatal(err)
	}
	var id uint
	if err := readTicket(tok, "share", "binding", &id); err != nil || id != 4 {
		t.Fatalf("ticket valide refusé: %v %d", err, id)
	}
	expired, _ := signTicket("share", "binding", -time.Minute, uint(4))
	for name, err := range map[string]error{
		"autre usage":    readTicket(tok, "deposit", "binding", &id),
		"mot de passe":   readTicket(tok, "share", "autre", &id),
		"altéré":         readTicket("x"+tok, "share", "binding", &id),
		"expiré":         readTicket(expired, "share", "binding", &id),
		"sans signature": readTicket("abc", "share", "binding", &id),
	} {
		if err == nil {
			t.Fatalf("%s: ticket accepté", name)
		}
	}
}

func TestExternallyShareable(t *testing.T) {
	if !externallyShareable(&models.Document{Classification: models.ClassificationInternal}) {
		t.Fatal("document interne attendu partageable")
	}
	for name, doc := range map[string]models.Document{
		"confidentiel": {Classification: models.ClassificationConfidential},
		"supprimé":     {IsDeleted: true},
		"infecté":      {ScanStatus: models.ScanStatusInfected},
	} {
		if externallyShareable(&doc) {
			t.Fatalf("%s: partage externe accepté", name)
		}
	}
}
