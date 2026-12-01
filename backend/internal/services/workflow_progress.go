package services

import (
	"errors"
	"strings"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/workflowrules"
)

// InstanceStepsProgress construit le parcours des étapes : statut, quorum, échéance, escalade et
// conditions. Seules les décisions du tour courant comptent.
func (s *WorkflowService) InstanceStepsProgress(
	inst *models.WorkflowInstance,
	approvals []models.WorkflowApproval,
) []map[string]any {
	if inst == nil {
		return nil
	}
	wf, err := s.repo.GetWorkflow(inst.WorkflowID)
	if err != nil || wf == nil || len(wf.Steps) == 0 {
		return nil
	}
	now := time.Now()
	byStep := map[uint][]models.WorkflowApproval{}
	for _, a := range approvals {
		if a.Round == inst.Round || a.Round == 0 {
			byStep[a.StepID] = append(byStep[a.StepID], a)
		}
	}

	out := make([]map[string]any, 0, len(wf.Steps))
	for i := range wf.Steps {
		step := &wf.Steps[i]
		decisions := byStep[step.ID]
		var lastAt *time.Time
		reject, returned := false, false
		approvers := map[uint]struct{}{}
		for _, d := range decisions {
			switch d.Decision {
			case models.ApprovalDecisionReject:
				reject = true
			case models.ApprovalDecisionReturn:
				returned = true
			case models.ApprovalDecisionApprove:
				approvers[d.ApproverID] = struct{}{}
			}
			t := d.DecidedAt
			if lastAt == nil || t.After(*lastAt) {
				lastAt = &t
			}
		}
		required := workflowrules.RequiredApprovals(step)
		applies := workflowrules.StepApplies(step, inst.Document)
		isCurrent := inst.CurrentStepID != nil && *inst.CurrentStepID == step.ID && inst.Status == models.WorkflowInstanceInProgress

		statut := "EN_ATTENTE"
		switch {
		case reject:
			statut = models.ApprovalDecisionReject
		case returned && inst.Status == models.WorkflowInstanceReturned:
			statut = models.ApprovalDecisionReturn
		case isCurrent:
			statut = "EN_COURS"
		case workflowrules.StepSatisfied(step, len(approvers)) && len(approvers) > 0:
			statut = models.ApprovalDecisionApprove
		case !applies:
			statut = "IGNOREE"
		case inst.Status == models.WorkflowInstanceCancelled:
			statut = "ANNULE"
		case inst.Status == models.WorkflowInstanceApproved || inst.Status == models.WorkflowInstanceRejected:
			statut = "NON_PARCOURUE"
		}

		row := map[string]any{
			"id":                step.ID,
			"nom":               step.Name,
			"ordre":             step.StepOrder,
			"approval_type":     step.ApprovalType,
			"statut":            statut,
			"decisions":         len(decisions),
			"approbations":      len(approvers),
			"requis":            required,
			"sla_hours":         step.SLAHours,
			"condition":         conditionLabel(step),
			"approbateurs":      s.approverLabels(step),
			"escalade_possible": step.EscalateUserID != nil || step.EscalateRole != "",
		}
		if lastAt != nil {
			row["date"] = *lastAt
		}
		if isCurrent {
			if due := workflowrules.StepDueAt(step, inst); due != nil {
				row["echeance"] = *due
			}
			row["en_retard"] = workflowrules.IsOverdue(step, inst, now)
			row["escalade"] = inst.EscalatedAt != nil
		}
		out = append(out, row)
	}
	return out
}

// approverLabels décrit qui peut décider sur l'étape (rôles et personnes nommées).
func (s *WorkflowService) approverLabels(step *models.WorkflowStep) []map[string]any {
	out := make([]map[string]any, 0, len(step.Approvers))
	for _, a := range step.Approvers {
		item := map[string]any{}
		if a.RoleName != "" {
			item["role"] = a.RoleName
		}
		if a.UserID != nil {
			item["user_id"] = *a.UserID
			if u, err := s.userRepo.GetByID(*a.UserID); err == nil && u != nil {
				item["user_email"] = u.Email
			}
		}
		out = append(out, item)
	}
	return out
}

// GetInstanceDetail : instance et décisions, après contrôle d'accès.
func (s *WorkflowService) GetInstanceDetail(id, userID uint, role string) (*models.WorkflowInstance, []models.WorkflowApproval, error) {
	inst, err := s.repo.GetInstance(id)
	if err != nil {
		return nil, nil, err
	}
	if !models.RoleIsAdmin(role) && !models.RoleCanViewOrgWorkflows(role) && inst.InitiatorID != userID {
		approvals, _ := s.repo.ListApprovals(id)
		participant := false
		for _, a := range approvals {
			if a.ApproverID == userID {
				participant = true
				break
			}
		}
		if !participant {
			doc, derr := s.docRepo.FindByID(inst.DocumentID)
			if derr != nil || doc.OwnerID != userID {
				// Un approbateur habilité (direct, délégué, escalade) voit l'instance qu'il doit traiter.
				ok := false
				if inst.CurrentStep != nil {
					if actx, aerr := s.approverContext(userID, role); aerr == nil {
						ok, _ = actx.CanApprove(inst.CurrentStep, inst.EscalatedAt != nil)
					}
				}
				if !ok {
					return nil, nil, errors.New("forbidden")
				}
			}
		}
	}
	approvals, err := s.repo.ListApprovals(id)
	if err != nil {
		return nil, nil, err
	}
	return inst, approvals, nil
}

// InstanceEvents : chronologie de l'instance.
func (s *WorkflowService) InstanceEvents(id uint) ([]models.WorkflowEvent, error) {
	return s.repo.ListEvents(id)
}

// ConsultationKind : mode de consultation enregistré pour l'utilisateur dans le tour courant.
func (s *WorkflowService) ConsultationKind(inst *models.WorkflowInstance, userID uint) string {
	kind, _ := s.repo.ConsultationKind(inst.ID, userID, inst.Round)
	return kind
}

// DueInfo : échéance de l'étape courante (nil sans délai) et indicateur de retard.
func (s *WorkflowService) DueInfo(inst *models.WorkflowInstance) (due *time.Time, overdue bool) {
	if inst == nil || inst.CurrentStep == nil || inst.Status != models.WorkflowInstanceInProgress {
		return nil, false
	}
	return workflowrules.StepDueAt(inst.CurrentStep, inst), workflowrules.IsOverdue(inst.CurrentStep, inst, time.Now())
}

// ParseClassificationList normalise une liste de classifications (« confidentiel, public » → « CONFIDENTIEL,PUBLIC »).
func ParseClassificationList(csv string) (string, error) {
	var out []string
	for _, p := range strings.Split(csv, ",") {
		p = strings.ToUpper(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		switch p {
		case models.ClassificationPublic, models.ClassificationInternal, models.ClassificationConfidential:
			out = append(out, p)
		default:
			return "", errors.New("classification inconnue : " + p)
		}
	}
	return strings.Join(out, ","), nil
}
