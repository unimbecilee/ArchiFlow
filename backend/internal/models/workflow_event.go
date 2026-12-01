package models

import "time"

// Types d'événements de la chronologie d'une instance (traçabilité de l'automatisation).
const (
	WorkflowEventStarted     = "DEMARRE"
	WorkflowEventStepStarted = "ETAPE_ACTIVEE"
	WorkflowEventStepSkipped = "ETAPE_IGNOREE"
	WorkflowEventDecision    = "DECISION"
	WorkflowEventDelegated   = "DECISION_PAR_DELEGUE"
	WorkflowEventReminder    = "RAPPEL"
	WorkflowEventEscalated   = "ESCALADE"
	WorkflowEventReturned    = "RENVOYE_POUR_CORRECTION"
	WorkflowEventResubmitted = "REPRIS_APRES_CORRECTION"
	WorkflowEventCancelled   = "ANNULE"
	WorkflowEventFinished    = "TERMINE"
	WorkflowEventAutoAction  = "ACTION_AUTOMATIQUE"
)

// WorkflowEvent journal chronologique d'une instance (démarrage, étapes ignorées, rappels, escalades…).
type WorkflowEvent struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	InstanceID uint      `gorm:"index;not null" json:"instance_id"`
	Round      int       `json:"round"`
	Type       string    `gorm:"size:40;not null" json:"type"`
	ActorID    *uint     `json:"actor_id,omitempty"`
	StepID     *uint     `json:"step_id,omitempty"`
	Detail     string    `gorm:"type:text" json:"detail"`
	CreatedAt  time.Time `gorm:"index" json:"created_at"`

	Actor *User `gorm:"foreignKey:ActorID" json:"actor,omitempty"`
}

func (WorkflowEvent) TableName() string { return "workflow_events" }

// WorkflowConsultation preuve côté serveur qu'un approbateur a ouvert le document (aperçu ou
// téléchargement) pendant un tour de validation.
type WorkflowConsultation struct {
	ID          uint      `gorm:"primarykey" json:"id"`
	InstanceID  uint      `gorm:"not null;uniqueIndex:idx_workflow_consultation,priority:1" json:"instance_id"`
	UserID      uint      `gorm:"not null;uniqueIndex:idx_workflow_consultation,priority:2" json:"user_id"`
	Round       int       `gorm:"not null;uniqueIndex:idx_workflow_consultation,priority:3" json:"round"`
	Kind        string    `gorm:"size:16;not null;uniqueIndex:idx_workflow_consultation,priority:4" json:"kind"`
	ConsultedAt time.Time `json:"consulted_at"`
}

func (WorkflowConsultation) TableName() string { return "workflow_consultations" }

// Modes de consultation reconnus.
const (
	ConsultationPreview  = "preview"
	ConsultationDownload = "download"
)
