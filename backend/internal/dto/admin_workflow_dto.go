package dto

type AdminWorkflowApproverInput struct {
	UserID   *uint  `json:"user_id" validate:"omitempty"`
	RoleName string `json:"role_name" validate:"omitempty,max=64"`
}

// AdminWorkflowStepInput décrit une étape : type, quorum, délais, escalade et conditions d'application.
type AdminWorkflowStepInput struct {
	Name         string `json:"name" validate:"required,max=200"`
	Description  string `json:"description" validate:"omitempty,max=2000"`
	StepOrder    int    `json:"step_order" validate:"required,gte=1"`
	ApprovalType string `json:"approval_type" validate:"required,oneof=SIMPLE MULTIPLE PARALLELE"`

	RequiredApprovals int `json:"required_approvals" validate:"gte=0,lte=50"`
	SLAHours          int `json:"sla_hours" validate:"gte=0,lte=2160"`
	ReminderHours     int `json:"reminder_hours" validate:"gte=0,lte=720"`

	EscalateUserID *uint  `json:"escalate_user_id" validate:"omitempty"`
	EscalateRole   string `json:"escalate_role" validate:"omitempty,max=64"`

	ConditionClassifications string `json:"condition_classifications" validate:"omitempty,max=255"`
	ConditionDepartments     string `json:"condition_departments" validate:"omitempty,max=500"`

	Approvers []AdminWorkflowApproverInput `json:"approvers" validate:"omitempty,dive"`
}

type AdminCreateWorkflowRequest struct {
	Name        string `json:"name" validate:"required,max=200"`
	Description string `json:"description" validate:"omitempty,max=2000"`
	IsActive    *bool  `json:"is_active"`

	OnApproved          string `json:"on_approved" validate:"omitempty,oneof=NONE ARCHIVE"`
	EnforceSeparation   *bool  `json:"enforce_separation"`
	AutoClassifications string `json:"auto_classifications" validate:"omitempty,max=255"`
	AutoPriority        int    `json:"auto_priority" validate:"gte=0,lte=1000"`

	Steps []AdminWorkflowStepInput `json:"steps" validate:"required,min=1,dive"`
}

type AdminUpdateWorkflowRequest struct {
	Name        *string `json:"name" validate:"omitempty,max=200"`
	Description *string `json:"description" validate:"omitempty,max=2000"`
	IsActive    *bool   `json:"is_active"`

	OnApproved          *string `json:"on_approved" validate:"omitempty,oneof=NONE ARCHIVE"`
	EnforceSeparation   *bool   `json:"enforce_separation"`
	AutoClassifications *string `json:"auto_classifications" validate:"omitempty,max=255"`
	AutoPriority        *int    `json:"auto_priority" validate:"omitempty,gte=0,lte=1000"`

	Steps *[]AdminWorkflowStepInput `json:"steps" validate:"omitempty,dive"`
}

// DecisionRequest corps des décisions (approuver, rejeter, renvoyer pour correction).
type DecisionRequest struct {
	Commentaire string `json:"commentaire" validate:"omitempty,max=4000"`
	// Attestation : l'approbateur certifie avoir pris connaissance du document (obligatoire).
	Attestation bool `json:"attestation"`
}

// CreateDelegationRequest délégation de décisions pendant une absence.
type CreateDelegationRequest struct {
	DelegateID uint   `json:"delegate_id" validate:"required,gt=0"`
	StartAt    string `json:"start_at" validate:"omitempty"`
	EndAt      string `json:"end_at" validate:"required"`
	Reason     string `json:"reason" validate:"omitempty,max=255"`
}
