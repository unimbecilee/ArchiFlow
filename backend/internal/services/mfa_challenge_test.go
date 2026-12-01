package services

import (
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestMFAChallenge(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	now := time.Now()
	tok := NewMFAChallenge(7, "hash", now)
	if !ValidMFAChallenge(tok, 7, "hash", now.Add(time.Minute)) {
		t.Fatal("jeton valide refusé")
	}
	for name, ok := range map[string]bool{
		"autre utilisateur":   ValidMFAChallenge(tok, 8, "hash", now),
		"mot de passe changé": ValidMFAChallenge(tok, 7, "autre", now),
		"expiré":              ValidMFAChallenge(tok, 7, "hash", now.Add(6*time.Minute)),
		"vide":                ValidMFAChallenge("", 7, "hash", now),
		"altéré":              ValidMFAChallenge(tok+"x", 7, "hash", now),
	} {
		if ok {
			t.Fatalf("%s: jeton accepté", name)
		}
	}
}

// Les applications d'authentification calculent le code à partir de l'URI fournie.
func TestMFAEnrollmentCodesValidate(t *testing.T) {
	s := NewMFAService()
	secret, uri, err := s.GenerateSecret("ArchiFlow", "a@b.c")
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil || !s.ValidateCode(secret, code) {
		t.Fatalf("code refusé pour %s", uri)
	}
}
