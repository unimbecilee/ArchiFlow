package models

import "time"

const (
	// SignatureKindSignature : signature apposée par une personne identifiée.
	SignatureKindSignature = "SIGNATURE"
	// SignatureKindSeal : scellement automatique (archivage) par le système.
	SignatureKindSeal = "SCELLE"
)

// DocumentSignature atteste qu'une personne (ou le système) a signé / scellé un contenu précis.
// Le contenu est identifié par son empreinte SHA-256 calculée sur l'objet stocké au moment de
// l'acte, et l'ensemble est protégé par un sceau HMAC propre au serveur : toute modification de la
// ligne ou du fichier est détectée à la vérification.
type DocumentSignature struct {
	ID            uint      `gorm:"primarykey" json:"id"`
	DocumentID    uint      `gorm:"index;not null" json:"document_id"`
	VersionNumber int       `json:"version_number"`
	Kind          string    `gorm:"size:16;not null;default:SIGNATURE" json:"kind"`
	SignerID      *uint     `gorm:"index" json:"signer_id,omitempty"`
	SignerName    string    `gorm:"size:255" json:"signer_name"`
	SignerEmail   string    `gorm:"size:255" json:"signer_email"`
	Meaning       string    `gorm:"size:255" json:"meaning"`
	ContentSHA256 string    `gorm:"size:64;not null" json:"content_sha256"`
	ContentSize   int64     `json:"content_size"`
	Method        string    `gorm:"size:32" json:"method"` // password | password+mfa | system
	IP            string    `gorm:"size:64" json:"ip,omitempty"`
	SignedAt      time.Time `gorm:"not null" json:"signed_at"`
	Seal          string    `gorm:"size:64;not null" json:"seal"`
	CreatedAt     time.Time `json:"created_at"`
}

func (DocumentSignature) TableName() string { return "document_signatures" }
