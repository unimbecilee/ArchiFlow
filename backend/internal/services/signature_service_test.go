package services

import (
	"testing"
	"time"

	"archiflow/backend/internal/models"
)

func TestSealSignatureDetectsAnyChange(t *testing.T) {
	uid := uint(7)
	base := models.DocumentSignature{
		DocumentID: 3, VersionNumber: 2, Kind: models.SignatureKindSignature, SignerID: &uid,
		SignerEmail: "a@b.c", Meaning: "Lu et approuvé", ContentSHA256: "abc", ContentSize: 10,
		SignedAt: time.Unix(1700000000, 0),
	}
	ref := sealSignature(&base)
	if ref == "" || ref != sealSignature(&base) {
		t.Fatal("sceau instable")
	}
	mutations := map[string]func(s *models.DocumentSignature){
		"document": func(s *models.DocumentSignature) { s.DocumentID = 4 },
		"version":  func(s *models.DocumentSignature) { s.VersionNumber = 3 },
		"empreinte": func(s *models.DocumentSignature) { s.ContentSHA256 = "abd" },
		"taille":   func(s *models.DocumentSignature) { s.ContentSize = 11 },
		"sens":     func(s *models.DocumentSignature) { s.Meaning = "Autre" },
		"email":    func(s *models.DocumentSignature) { s.SignerEmail = "x@y.z" },
		"date":     func(s *models.DocumentSignature) { s.SignedAt = s.SignedAt.Add(time.Second) },
		"signataire": func(s *models.DocumentSignature) { o := uint(8); s.SignerID = &o },
	}
	for name, mut := range mutations {
		c := base
		mut(&c)
		if sealSignature(&c) == ref {
			t.Errorf("changement de %s non détecté", name)
		}
	}
}
