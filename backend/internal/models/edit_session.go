package models

import "time"

// DocumentEditSession : un document est en cours d'édition collaborative (au plus une session).
// VersionID désigne la version créée par cette session : les sauvegardes suivantes la remplacent
// au lieu d'en ajouter une nouvelle.
type DocumentEditSession struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	DocumentID uint      `gorm:"uniqueIndex;not null" json:"document_id"`
	VersionID  *uint     `json:"version_id,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	// LastActivityAt : dernière présence ou sauvegarde ; la session survit un court délai après le
	// départ du dernier participant pour absorber la sauvegarde de fermeture de l'éditeur.
	LastActivityAt time.Time `json:"last_activity_at"`
}

func (DocumentEditSession) TableName() string { return "document_edit_sessions" }

// DocumentEditParticipant : une personne qui a l'éditeur ouvert (battement de cœur toutes les 30 s).
type DocumentEditParticipant struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	DocumentID uint      `gorm:"not null;uniqueIndex:idx_edit_participant,priority:1" json:"document_id"`
	UserID     uint      `gorm:"not null;uniqueIndex:idx_edit_participant,priority:2" json:"user_id"`
	JoinedAt   time.Time `json:"joined_at"`
	LastSeenAt time.Time `gorm:"index" json:"last_seen_at"`
}

func (DocumentEditParticipant) TableName() string { return "document_edit_participants" }
