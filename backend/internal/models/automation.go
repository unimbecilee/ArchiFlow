package models

import "time"

const (
	AutomationTriggerDocumentCreated = "document.created"

	AutomationRunOK      = "ok"
	AutomationRunError   = "error"
	AutomationRunSkipped = "skipped"
)

// AutomationRule règle « quand un document arrive, si … alors … ». Les conditions vides sont
// ignorées ; toutes les conditions renseignées doivent être vraies (ET).
type AutomationRule struct {
	ID       uint   `gorm:"primarykey" json:"id"`
	Name     string `gorm:"size:150;not null" json:"name"`
	Enabled  bool   `gorm:"default:true;index" json:"enabled"`
	Priority int    `gorm:"default:100" json:"priority"` // ordre d'exécution croissant
	Trigger  string `gorm:"size:32;not null;default:document.created" json:"trigger"`

	// Conditions
	FolderID          *uint  `gorm:"index" json:"folder_id,omitempty"`
	IncludeSubfolders bool   `json:"include_subfolders"`
	Classification    string `gorm:"size:32" json:"classification,omitempty"`
	FileExtensions    string `gorm:"size:255" json:"file_extensions,omitempty"` // « pdf,docx »
	NameContains      string `gorm:"size:255" json:"name_contains,omitempty"`
	MimePrefix        string `gorm:"size:100" json:"mime_prefix,omitempty"`

	// Actions
	SetClassification string `gorm:"size:32" json:"set_classification,omitempty"`
	AddTags           string `gorm:"size:500" json:"add_tags,omitempty"` // étiquettes séparées par des virgules
	StartWorkflowID   *uint  `json:"start_workflow_id,omitempty"`
	WorkflowComment   string `gorm:"size:500" json:"workflow_comment,omitempty"`

	CreatedByID uint      `json:"created_by_id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (AutomationRule) TableName() string { return "automation_rules" }

// AutomationRun trace l'application d'une règle à un document (au plus une fois par couple).
type AutomationRun struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	RuleID     uint      `gorm:"not null;uniqueIndex:idx_automation_run_rule_doc,priority:1" json:"rule_id"`
	DocumentID uint      `gorm:"not null;uniqueIndex:idx_automation_run_rule_doc,priority:2;index" json:"document_id"`
	Status     string    `gorm:"size:16;not null" json:"status"`
	Detail     string    `gorm:"type:text" json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
}

func (AutomationRun) TableName() string { return "automation_runs" }
