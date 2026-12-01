package models

import "time"

// Statuts d'une instance de workflow.
const (
	WorkflowInstanceInProgress = "EN_COURS"
	WorkflowInstanceApproved   = "APPROUVE"
	WorkflowInstanceRejected   = "REJETE"
	WorkflowInstanceCancelled  = "ANNULE"
	// WorkflowInstanceReturned : un approbateur a renvoyé le document pour correction ;
	// l'instance reste ouverte et reprend après le dépôt d'une nouvelle version.
	WorkflowInstanceReturned = "A_CORRIGER"

	ApprovalDecisionApprove = "APPROUVE"
	ApprovalDecisionReject  = "REJETE"
	ApprovalDecisionReturn  = "RENVOYE"

	// Types d'étape.
	//   SIMPLE    : une approbation suffit ;
	//   MULTIPLE  : unanimité, chaque approbateur désigné doit approuver ;
	//   PARALLELE : quorum, RequiredApprovals approbations parmi les approbateurs, notifiés ensemble.
	StepApprovalSimple   = "SIMPLE"
	StepApprovalMultiple = "MULTIPLE"
	StepApprovalParallel = "PARALLELE"

	// Actions automatiques après approbation complète.
	WorkflowActionNone    = "NONE"
	WorkflowActionArchive = "ARCHIVE"

	WorkflowNameValidation = "Validation Document"
	WorkflowNameExpress    = "Validation express"
	WorkflowNameArchive    = "Archivage automatique"
)

// WorkflowNameIsProtected empeche suppression / remplacement etapes ou desactivation pour workflows systeme.
func WorkflowNameIsProtected(name string) bool {
	return name == WorkflowNameValidation || name == WorkflowNameExpress || name == WorkflowNameArchive
}

// Workflow définition d'un processus de validation.
type Workflow struct {
	ID          uint   `gorm:"primarykey" json:"id"`
	Name        string `gorm:"size:255;not null;uniqueIndex" json:"name"`
	Description string `gorm:"type:text" json:"description"`
	CreatedByID *uint  `json:"created_by_id,omitempty"`
	IsActive    bool   `gorm:"default:true" json:"is_active"`

	// OnApproved : action exécutée automatiquement quand toutes les étapes sont approuvées.
	OnApproved string `gorm:"size:20;default:NONE" json:"on_approved"`
	// EnforceSeparation : le demandeur ne valide pas sa propre demande et une même personne
	// ne décide pas deux étapes d'un même tour (principe des quatre yeux).
	EnforceSeparation bool `gorm:"default:true" json:"enforce_separation"`
	// AutoClassifications (liste séparée par des virgules) : le workflow est choisi automatiquement
	// pour les documents de ces classifications ; AutoPriority départage plusieurs candidats.
	AutoClassifications string `gorm:"size:255" json:"auto_classifications"`
	AutoPriority        int    `gorm:"default:0" json:"auto_priority"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	Steps     []WorkflowStep `gorm:"foreignKey:WorkflowID" json:"steps,omitempty"`
}

func (Workflow) TableName() string { return "workflows" }

// WorkflowStep étape ordonnée.
type WorkflowStep struct {
	ID           uint      `gorm:"primarykey" json:"id"`
	WorkflowID   uint      `gorm:"index;not null" json:"workflow_id"`
	Name         string    `gorm:"size:255;not null" json:"name"`
	Description  string    `gorm:"type:text" json:"description"`
	StepOrder    int       `gorm:"not null" json:"step_order"`
	ApprovalType string    `gorm:"size:50;default:SIMPLE" json:"approval_type"`
	CreatedAt    time.Time `json:"created_at"`

	// RequiredApprovals : quorum d'une étape PARALLELE (0 = tous les approbateurs désignés).
	RequiredApprovals int `gorm:"default:0" json:"required_approvals"`

	// Délais : SLAHours = délai avant escalade (0 = aucun) ; ReminderHours = intervalle des rappels (0 = 24 h).
	SLAHours      int `gorm:"column:sla_hours;default:0" json:"sla_hours"`
	ReminderHours int `gorm:"default:0" json:"reminder_hours"`
	// Escalade : personne ou rôle prévenu et habilité à décider quand le délai est dépassé.
	EscalateUserID *uint  `json:"escalate_user_id,omitempty"`
	EscalateRole   string `gorm:"size:100" json:"escalate_role,omitempty"`

	// Conditions d'application (routage) : listes séparées par des virgules ; vide = toujours.
	ConditionClassifications string `gorm:"size:255" json:"condition_classifications"`
	ConditionDepartments     string `gorm:"size:500" json:"condition_departments"`

	Approvers []WorkflowApprover `gorm:"foreignKey:StepID" json:"approvers,omitempty"`
}

func (WorkflowStep) TableName() string { return "workflow_steps" }

// WorkflowApprover qui peut valider une étape.
type WorkflowApprover struct {
	ID       uint   `gorm:"primarykey" json:"id"`
	StepID   uint   `gorm:"index;not null" json:"step_id"`
	UserID   *uint  `gorm:"index" json:"user_id,omitempty"`
	RoleName string `gorm:"size:100" json:"role_name,omitempty"`
}

func (WorkflowApprover) TableName() string { return "workflow_approvers" }

// WorkflowInstance exécution sur un document.
type WorkflowInstance struct {
	ID            uint       `gorm:"primarykey" json:"id"`
	WorkflowID    uint       `gorm:"index;not null" json:"workflow_id"`
	DocumentID    uint       `gorm:"index;not null" json:"document_id"`
	InitiatorID   uint       `gorm:"index:idx_workflow_instances_initiator_status_started,priority:1;index;not null" json:"initiator_id"`
	CurrentStepID *uint      `gorm:"index" json:"current_step_id,omitempty"`
	Status        string     `gorm:"size:50;default:EN_COURS;index:idx_workflow_instances_initiator_status_started,priority:2;index" json:"status"`
	Comment       string     `gorm:"type:text" json:"comment"`
	StartedAt     time.Time  `gorm:"index:idx_workflow_instances_initiator_status_started,priority:3" json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	// Round : tour de validation (incrémenté à chaque renvoi pour correction).
	Round int `gorm:"default:1" json:"round"`
	// StepStartedAt : début de l'étape courante (base du délai et des rappels).
	StepStartedAt  *time.Time `json:"step_started_at,omitempty"`
	EscalatedAt    *time.Time `json:"escalated_at,omitempty"`
	LastReminderAt *time.Time `json:"last_reminder_at,omitempty"`
	// Renvoi pour correction.
	ReturnedStepID    *uint `json:"returned_step_id,omitempty"`
	ReturnedAtVersion *int  `json:"returned_at_version,omitempty"`

	Workflow    *Workflow     `gorm:"foreignKey:WorkflowID" json:"workflow,omitempty"`
	Document    *Document     `gorm:"foreignKey:DocumentID" json:"document,omitempty"`
	CurrentStep *WorkflowStep `gorm:"foreignKey:CurrentStepID" json:"current_step,omitempty"`
}

func (WorkflowInstance) TableName() string { return "workflow_instances" }

// WorkflowApproval décision sur une étape.
type WorkflowApproval struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	InstanceID uint      `gorm:"index:idx_workflow_approvals_instance_step_approver,priority:1;index;not null" json:"instance_id"`
	StepID     uint      `gorm:"index:idx_workflow_approvals_instance_step_approver,priority:2;index;not null" json:"step_id"`
	ApproverID uint      `gorm:"index:idx_workflow_approvals_instance_step_approver,priority:3;index;not null" json:"approver_id"`
	Decision   string    `gorm:"size:50;not null" json:"decision"`
	Comment    string    `gorm:"type:text" json:"comment"`
	DecidedAt  time.Time `json:"decided_at"`

	// Tour de validation concerné.
	Round int `gorm:"default:1" json:"round"`
	// OnBehalfOfID : titulaire de l'habilitation quand la décision est prise par un délégué.
	OnBehalfOfID *uint `json:"on_behalf_of_id,omitempty"`
	// Preuve de la décision : attestation de lecture, mode de consultation, version et empreinte validées.
	Attested        bool       `gorm:"default:false" json:"attested"`
	AttestedAt      *time.Time `json:"attested_at,omitempty"`
	ConsultedKind   string     `gorm:"size:16" json:"consulted_kind,omitempty"`
	DocumentVersion int        `json:"document_version,omitempty"`
	ContentSHA256   string     `gorm:"size:64" json:"content_sha256,omitempty"`

	Step     *WorkflowStep `gorm:"foreignKey:StepID" json:"step,omitempty"`
	Approver *User         `gorm:"foreignKey:ApproverID" json:"approver,omitempty"`
}

func (WorkflowApproval) TableName() string { return "workflow_approvals" }
