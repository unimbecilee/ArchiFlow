package services

import (
	"fmt"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/workflowrules"
)

// AutomationReport résume un passage de l'automatisation.
type AutomationReport struct {
	Repaired    int
	Reminders   int
	Escalations int
}

// RunAutomation applique les règles temporelles du moteur : rattrape les étapes déjà satisfaites mais
// non enchaînées, envoie les rappels, escalade les validations en retard. Idempotent et sûr à
// exécuter depuis plusieurs processus : chaque rappel et chaque escalade est « revendiqué » par une
// mise à jour atomique en base.
func (s *WorkflowService) RunAutomation() AutomationReport {
	var rep AutomationReport
	rep.Repaired = s.RepairStuckInstances()
	rows, err := s.repo.ListInstancesByStatus(models.WorkflowInstanceInProgress, nil, 500)
	if err != nil {
		return rep
	}
	now := time.Now()
	for i := range rows {
		inst := &rows[i]
		step := inst.CurrentStep
		if step == nil {
			continue
		}
		if workflowrules.EscalationDue(step, inst, now) && s.escalate(inst, step, now) {
			rep.Escalations++
		}
		if workflowrules.ReminderDue(step, inst, now) && s.remind(inst, step, now) {
			rep.Reminders++
		}
	}
	return rep
}

func (s *WorkflowService) escalate(inst *models.WorkflowInstance, step *models.WorkflowStep, now time.Time) bool {
	claimed, err := s.repo.ClaimEscalation(inst.ID, now)
	if err != nil || !claimed {
		return false
	}
	inst.EscalatedAt = &now
	targets := s.escalationTargetIDs(step)
	label := "Délai dépassé"
	if len(targets) > 0 {
		label = fmt.Sprintf("Délai de %d h dépassé : escalade", step.SLAHours)
	}
	_ = s.repo.CreateEvent(&models.WorkflowEvent{
		InstanceID: inst.ID, Round: inst.Round, Type: models.WorkflowEventEscalated, StepID: &step.ID,
		Detail: fmt.Sprintf("%s (étape « %s »)", label, step.Name), CreatedAt: now,
	})
	if s.notify == nil {
		return true
	}
	title := s.docTitle(inst.DocumentID)
	msg := fmt.Sprintf("« %s » attend une validation à l'étape « %s » depuis plus de %d h.", title, step.Name, step.SLAHours)
	notified := append([]uint{inst.InitiatorID}, targets...)
	s.notify.SendMany(notified, NotifTypeWorkflowEscalated, "Validation en retard", msg, "/workflows/approbations")
	s.pushWorkflowStats(append(targets, inst.InitiatorID)...)
	return true
}

func (s *WorkflowService) remind(inst *models.WorkflowInstance, step *models.WorkflowStep, now time.Time) bool {
	cutoff := now.Add(-workflowrules.ReminderInterval(step))
	claimed, err := s.repo.ClaimReminder(inst.ID, now, cutoff)
	if err != nil || !claimed {
		return false
	}
	enforce := inst.Workflow != nil && inst.Workflow.EnforceSeparation
	var pending []uint
	for _, id := range s.eligibleUserIDs(step, inst) {
		if enforce && id == inst.InitiatorID {
			continue
		}
		if done, _ := s.repo.HasUserDecided(inst.ID, step.ID, inst.Round, id); done {
			continue
		}
		pending = append(pending, id)
	}
	if len(pending) == 0 {
		return false
	}
	_ = s.repo.CreateEvent(&models.WorkflowEvent{
		InstanceID: inst.ID, Round: inst.Round, Type: models.WorkflowEventReminder, StepID: &step.ID,
		Detail: fmt.Sprintf("Rappel envoyé à %d personne(s)", len(pending)), CreatedAt: now,
	})
	if s.notify != nil {
		title := s.docTitle(inst.DocumentID)
		s.notify.SendMany(pending, NotifTypeWorkflowPending, "Rappel — validation en attente",
			fmt.Sprintf("« %s » attend votre décision à l'étape « %s ».", title, step.Name), "/workflows/approbations")
	}
	return true
}

// RepairStuckInstances enchaîne les instances dont l'étape courante est déjà satisfaite (décisions
// enregistrées sans passage à l'étape suivante, par exemple après un arrêt brutal).
func (s *WorkflowService) RepairStuckInstances() int {
	rows, err := s.repo.ListInstancesByStatus(models.WorkflowInstanceInProgress, nil, 500)
	if err != nil {
		return 0
	}
	fixed := 0
	for i := range rows {
		inst := &rows[i]
		if inst.CurrentStepID == nil || inst.CurrentStep == nil {
			continue
		}
		approved, _ := s.repo.CountDistinctDeciders(inst.ID, *inst.CurrentStepID, inst.Round, models.ApprovalDecisionApprove)
		if approved == 0 || !workflowrules.StepSatisfied(inst.CurrentStep, int(approved)) {
			continue
		}
		var fx effects
		err := s.repo.Transaction(func(tr *repository.WorkflowRepository) error {
			locked, err := tr.LockInstance(inst.ID)
			if err != nil {
				return err
			}
			if locked.Status != models.WorkflowInstanceInProgress || locked.CurrentStepID == nil || *locked.CurrentStepID != *inst.CurrentStepID {
				return nil
			}
			return s.advance(tr, locked, &fx)
		})
		if err == nil {
			fx.run()
			fixed++
		}
	}
	return fixed
}
