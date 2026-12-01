package services

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"archiflow/backend/internal/dto"
	"archiflow/backend/internal/models"
)

func validateApprovalType(t string) error {
	switch t {
	case "", models.StepApprovalSimple, models.StepApprovalMultiple, models.StepApprovalParallel:
		return nil
	default:
		return fmt.Errorf("invalid approval_type: %s", t)
	}
}

func (s *WorkflowService) validateAndBuildSteps(steps []dto.AdminWorkflowStepInput) ([]models.WorkflowStep, error) {
	if len(steps) == 0 {
		return nil, errors.New("at least one step required")
	}
	orderSeen := map[int]struct{}{}
	out := make([]models.WorkflowStep, 0, len(steps))
	for _, st := range steps {
		if strings.TrimSpace(st.Name) == "" {
			return nil, errors.New("step name required")
		}
		if st.StepOrder < 1 {
			return nil, errors.New("step_order must be >= 1")
		}
		if _, dup := orderSeen[st.StepOrder]; dup {
			return nil, errors.New("duplicate step_order")
		}
		orderSeen[st.StepOrder] = struct{}{}
		if err := validateApprovalType(st.ApprovalType); err != nil {
			return nil, err
		}
		if len(st.Approvers) == 0 {
			return nil, fmt.Errorf("étape « %s » : au moins un approbateur est requis", st.Name)
		}
		ws := models.WorkflowStep{
			Name:              strings.TrimSpace(st.Name),
			Description:       st.Description,
			StepOrder:         st.StepOrder,
			ApprovalType:      st.ApprovalType,
			RequiredApprovals: st.RequiredApprovals,
			SLAHours:          st.SLAHours,
			ReminderHours:     st.ReminderHours,
			EscalateRole:      strings.TrimSpace(st.EscalateRole),
		}
		if ws.ApprovalType == "" {
			ws.ApprovalType = models.StepApprovalSimple
		}
		if ws.ApprovalType != models.StepApprovalParallel {
			ws.RequiredApprovals = 0 // le quorum n'a de sens que pour PARALLELE
		}
		if ws.RequiredApprovals > len(st.Approvers) && ws.ApprovalType == models.StepApprovalParallel {
			// Un quorum supérieur au nombre d'entrées reste possible (un rôle peut couvrir plusieurs personnes).
			if ws.RequiredApprovals > 50 {
				return nil, errors.New("quorum trop élevé")
			}
		}
		if ws.EscalateRole != "" && !models.IsValidRole(ws.EscalateRole) {
			return nil, fmt.Errorf("invalid escalate_role: %s", ws.EscalateRole)
		}
		if st.EscalateUserID != nil && *st.EscalateUserID > 0 {
			if _, err := s.userRepo.GetByID(*st.EscalateUserID); err != nil {
				return nil, fmt.Errorf("escalate_user_id %d not found", *st.EscalateUserID)
			}
			id := *st.EscalateUserID
			ws.EscalateUserID = &id
		}
		classes, err := ParseClassificationList(st.ConditionClassifications)
		if err != nil {
			return nil, err
		}
		ws.ConditionClassifications = classes
		ws.ConditionDepartments = strings.TrimSpace(st.ConditionDepartments)

		for _, a := range st.Approvers {
			if (a.UserID == nil || *a.UserID == 0) && a.RoleName == "" {
				return nil, errors.New("approver needs user_id or role_name")
			}
			if a.RoleName != "" && !models.IsValidRole(a.RoleName) {
				return nil, fmt.Errorf("invalid role_name: %s", a.RoleName)
			}
			wa := models.WorkflowApprover{RoleName: strings.TrimSpace(a.RoleName)}
			if a.UserID != nil && *a.UserID > 0 {
				if _, err := s.userRepo.GetByID(*a.UserID); err != nil {
					return nil, fmt.Errorf("user_id %d not found", *a.UserID)
				}
				uid := *a.UserID
				wa.UserID = &uid
			}
			ws.Approvers = append(ws.Approvers, wa)
		}
		out = append(out, ws)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StepOrder < out[j].StepOrder })
	return out, nil
}

func (s *WorkflowService) AdminListAllWorkflows() ([]models.Workflow, error) {
	return s.repo.ListAllWorkflows()
}

func (s *WorkflowService) AdminCountInstances(workflowID uint) (int64, error) {
	return s.repo.CountInstancesForWorkflow(workflowID)
}

func (s *WorkflowService) AdminCreateWorkflow(initiatorUserID uint, req dto.AdminCreateWorkflowRequest) (*models.Workflow, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("name required")
	}
	if models.WorkflowNameIsProtected(name) {
		return nil, errors.New("reserved workflow name")
	}
	taken, err := s.repo.WorkflowNameTaken(name, 0)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, errors.New("workflow name already exists")
	}
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}
	enforce := true
	if req.EnforceSeparation != nil {
		enforce = *req.EnforceSeparation
	}
	onApproved := req.OnApproved
	if onApproved == "" {
		onApproved = models.WorkflowActionNone
	}
	auto, err := ParseClassificationList(req.AutoClassifications)
	if err != nil {
		return nil, err
	}
	steps, err := s.validateAndBuildSteps(req.Steps)
	if err != nil {
		return nil, err
	}
	wf := &models.Workflow{
		Name:                name,
		Description:         req.Description,
		IsActive:            active,
		OnApproved:          onApproved,
		EnforceSeparation:   enforce,
		AutoClassifications: auto,
		AutoPriority:        req.AutoPriority,
	}
	if initiatorUserID > 0 {
		wf.CreatedByID = &initiatorUserID
	}
	wf.Steps = steps
	if err := s.repo.CreateWorkflow(wf); err != nil {
		return nil, err
	}
	return s.repo.GetWorkflow(wf.ID)
}

func (s *WorkflowService) AdminUpdateWorkflow(workflowID uint, req dto.AdminUpdateWorkflowRequest) (*models.Workflow, error) {
	wf, err := s.repo.GetWorkflow(workflowID)
	if err != nil {
		return nil, err
	}
	protected := models.WorkflowNameIsProtected(wf.Name)
	instanceCount, err := s.repo.CountInstancesForWorkflow(workflowID)
	if err != nil {
		return nil, err
	}

	fields := map[string]any{"name": wf.Name, "description": wf.Description, "is_active": wf.IsActive}

	if req.Name != nil {
		newName := strings.TrimSpace(*req.Name)
		if newName == "" {
			return nil, errors.New("name empty")
		}
		if protected && newName != wf.Name {
			return nil, errors.New("cannot rename protected workflow")
		}
		if !protected && newName != wf.Name {
			if models.WorkflowNameIsProtected(newName) {
				return nil, errors.New("reserved workflow name")
			}
			taken, err := s.repo.WorkflowNameTaken(newName, workflowID)
			if err != nil {
				return nil, err
			}
			if taken {
				return nil, errors.New("workflow name already exists")
			}
		}
		fields["name"] = newName
	}
	if req.Description != nil {
		fields["description"] = *req.Description
	}
	if req.IsActive != nil {
		if protected && !*req.IsActive {
			return nil, errors.New("cannot deactivate protected workflow")
		}
		fields["is_active"] = *req.IsActive
	}
	if req.OnApproved != nil || req.EnforceSeparation != nil || req.AutoClassifications != nil || req.AutoPriority != nil {
		if protected {
			return nil, errors.New("cannot change automation settings of a protected workflow")
		}
		if req.OnApproved != nil {
			if *req.OnApproved == "" {
				fields["on_approved"] = models.WorkflowActionNone
			} else {
				fields["on_approved"] = *req.OnApproved
			}
		}
		if req.EnforceSeparation != nil {
			fields["enforce_separation"] = *req.EnforceSeparation
		}
		if req.AutoClassifications != nil {
			auto, err := ParseClassificationList(*req.AutoClassifications)
			if err != nil {
				return nil, err
			}
			fields["auto_classifications"] = auto
		}
		if req.AutoPriority != nil {
			fields["auto_priority"] = *req.AutoPriority
		}
	}

	var newSteps []models.WorkflowStep
	if req.Steps != nil {
		if protected {
			return nil, errors.New("cannot replace steps on protected workflow")
		}
		if instanceCount > 0 {
			return nil, errors.New("cannot replace steps while instances exist")
		}
		newSteps, err = s.validateAndBuildSteps(*req.Steps)
		if err != nil {
			return nil, err
		}
	}
	if err := s.repo.UpdateWorkflowFields(workflowID, fields); err != nil {
		return nil, err
	}
	if req.Steps != nil {
		if err := s.repo.ReplaceWorkflowSteps(workflowID, newSteps); err != nil {
			return nil, err
		}
	}
	return s.repo.GetWorkflow(workflowID)
}

func (s *WorkflowService) AdminDeleteWorkflow(workflowID uint) error {
	wf, err := s.repo.GetWorkflow(workflowID)
	if err != nil {
		return err
	}
	if models.WorkflowNameIsProtected(wf.Name) {
		return errors.New("cannot delete protected workflow")
	}
	n, err := s.repo.CountInstancesForWorkflow(workflowID)
	if err != nil {
		return err
	}
	if n > 0 {
		return errors.New("cannot delete workflow with instances")
	}
	return s.repo.DeleteWorkflow(workflowID)
}
