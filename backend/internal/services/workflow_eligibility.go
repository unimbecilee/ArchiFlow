package services

import (
	"fmt"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/workflowrules"
)

// approverContext charge les délégations actives qui visent l'utilisateur.
func (s *WorkflowService) approverContext(userID uint, role string) (workflowrules.ApproverContext, error) {
	delegators, err := s.repo.ActiveDelegators(userID, time.Now())
	if err != nil {
		return workflowrules.ApproverContext{}, err
	}
	return workflowrules.ApproverContext{UserID: userID, Role: role, Delegators: delegators}, nil
}

// roleUserIDs renvoie les utilisateurs actifs d'un rôle.
func (s *WorkflowService) roleUserIDs(role string) []uint {
	users, err := s.userRepo.ListByRole(role)
	if err != nil {
		return nil
	}
	ids := make([]uint, 0, len(users))
	for _, u := range users {
		if u.IsActive {
			ids = append(ids, u.ID)
		}
	}
	return ids
}

func (s *WorkflowService) activeUserID(id uint) bool {
	u, err := s.userRepo.GetByID(id)
	return err == nil && u != nil && u.IsActive
}

// resolveApproverUserIDs renvoie les personnes désignées par une liste d'approbateurs (nominatifs et rôles).
func (s *WorkflowService) resolveApproverUserIDs(approvers []models.WorkflowApprover) []uint {
	seen := make(map[uint]struct{})
	var ids []uint
	add := func(id uint) {
		if id == 0 {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, a := range approvers {
		if a.UserID != nil && s.activeUserID(*a.UserID) {
			add(*a.UserID)
		}
		if a.RoleName != "" {
			for _, id := range s.roleUserIDs(a.RoleName) {
				add(id)
			}
		}
	}
	return ids
}

// eligibleUserIDs : toutes les personnes habilitées à décider sur l'étape — approbateurs désignés,
// administrateurs (habilités sur tout rôle), cible d'escalade si le délai est dépassé et délégués actifs.
func (s *WorkflowService) eligibleUserIDs(step *models.WorkflowStep, inst *models.WorkflowInstance) []uint {
	if step == nil {
		return nil
	}
	ids := s.resolveApproverUserIDs(step.Approvers)
	ids = append(ids, s.roleUserIDs(models.RoleAdmin)...)
	if inst != nil && inst.EscalatedAt != nil {
		ids = append(ids, s.escalationTargetIDs(step)...)
	}
	if delegates, err := s.repo.ActiveDelegateIDs(ids, time.Now()); err == nil {
		for _, d := range delegates {
			if s.activeUserID(d) {
				ids = append(ids, d)
			}
		}
	}
	return dedupIDs(ids)
}

// escalationTargetIDs : personne ou rôle d'escalade de l'étape.
func (s *WorkflowService) escalationTargetIDs(step *models.WorkflowStep) []uint {
	var ids []uint
	if step.EscalateUserID != nil && s.activeUserID(*step.EscalateUserID) {
		ids = append(ids, *step.EscalateUserID)
	}
	if step.EscalateRole != "" {
		ids = append(ids, s.roleUserIDs(step.EscalateRole)...)
	}
	return dedupIDs(ids)
}

func dedupIDs(in []uint) []uint {
	seen := make(map[uint]struct{}, len(in))
	out := make([]uint, 0, len(in))
	for _, id := range in {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// checkRunnable vérifie, avant le démarrage, que chaque étape applicable peut réellement être
// close : assez d'approbateurs disponibles, demandeur exclu si la séparation des tâches est active.
func (s *WorkflowService) checkRunnable(wf *models.Workflow, doc *models.Document, initiatorID uint) error {
	for i := range wf.Steps {
		step := &wf.Steps[i]
		if !workflowrules.StepApplies(step, doc) {
			continue
		}
		available := 0
		for _, id := range s.eligibleUserIDs(step, nil) {
			if wf.EnforceSeparation && id == initiatorID {
				continue
			}
			available++
		}
		need := workflowrules.RequiredApprovals(step)
		if available < need {
			hint := ""
			if wf.EnforceSeparation {
				hint = " (le demandeur ne peut pas valider sa propre demande)"
			}
			return fmt.Errorf("étape « %s » : %d approbateur(s) requis, %d disponible(s)%s", step.Name, need, available, hint)
		}
	}
	return nil
}
