package services

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/workflowrules"
)

// DecisionInput : ce que l'approbateur soumet. L'attestation est obligatoire quelle que soit la décision.
type DecisionInput struct {
	Decision  string // APPROUVE, REJETE ou RENVOYE
	Comment   string
	Attested  bool
	ActorID   uint
	ActorRole string
}

func (s *WorkflowService) Approve(instanceID, userID uint, role, comment string, attested bool) error {
	return s.Decide(instanceID, DecisionInput{Decision: models.ApprovalDecisionApprove, Comment: comment, Attested: attested, ActorID: userID, ActorRole: role})
}

func (s *WorkflowService) Reject(instanceID, userID uint, role, comment string, attested bool) error {
	return s.Decide(instanceID, DecisionInput{Decision: models.ApprovalDecisionReject, Comment: comment, Attested: attested, ActorID: userID, ActorRole: role})
}

// ReturnForCorrection renvoie le document à son auteur sans clore le circuit.
func (s *WorkflowService) ReturnForCorrection(instanceID, userID uint, role, comment string, attested bool) error {
	return s.Decide(instanceID, DecisionInput{Decision: models.ApprovalDecisionReturn, Comment: comment, Attested: attested, ActorID: userID, ActorRole: role})
}

// Decide enregistre une décision dans une transaction verrouillée sur l'instance : habilitation
// (directe, déléguée ou par escalade), séparation des tâches, attestation, consultation prouvée côté
// serveur, quorum, puis enchaînement automatique des étapes.
func (s *WorkflowService) Decide(instanceID uint, in DecisionInput) error {
	switch in.Decision {
	case models.ApprovalDecisionApprove, models.ApprovalDecisionReject, models.ApprovalDecisionReturn:
	default:
		return workflowrules.ErrInvalidDecision
	}
	if !in.Attested {
		return workflowrules.ErrAttestationRequired
	}
	if in.Decision != models.ApprovalDecisionApprove && strings.TrimSpace(in.Comment) == "" {
		return workflowrules.ErrCommentRequired
	}
	actx, err := s.approverContext(in.ActorID, in.ActorRole)
	if err != nil {
		return err
	}

	var fx effects
	err = s.repo.Transaction(func(tr *repository.WorkflowRepository) error {
		inst, err := tr.LockInstance(instanceID)
		if err != nil {
			return err
		}
		if inst.Status != models.WorkflowInstanceInProgress {
			return workflowrules.ErrNotInProgress
		}
		step := inst.CurrentStep
		if step == nil {
			return errors.New("no current step")
		}
		ok, onBehalf := actx.CanApprove(step, inst.EscalatedAt != nil)
		if !ok {
			return workflowrules.ErrNotApprover
		}

		enforce := inst.Workflow != nil && inst.Workflow.EnforceSeparation
		actors := []uint{in.ActorID}
		if onBehalf != nil {
			actors = append(actors, *onBehalf)
		}
		prior, err := tr.ListDecisionActors(inst.ID, inst.Round)
		if err != nil {
			return err
		}
		if err := workflowrules.CheckSeparation(enforce, inst.InitiatorID, step.ID, actors, prior); err != nil {
			return err
		}
		for _, id := range actors {
			if done, _ := tr.HasUserDecided(inst.ID, step.ID, inst.Round, id); done {
				return workflowrules.ErrAlreadyDecided
			}
		}

		kind, err := tr.ConsultationKind(inst.ID, in.ActorID, inst.Round)
		if err != nil {
			return err
		}
		if kind == "" {
			return workflowrules.ErrConsultationRequired
		}

		now := time.Now()
		doc := inst.Document
		version := s.resolveCurrentVersionNumber(inst.DocumentID)
		approval := &models.WorkflowApproval{
			InstanceID:      inst.ID,
			StepID:          step.ID,
			ApproverID:      in.ActorID,
			Decision:        in.Decision,
			Comment:         strings.TrimSpace(in.Comment),
			DecidedAt:       now,
			Round:           inst.Round,
			OnBehalfOfID:    onBehalf,
			Attested:        true,
			AttestedAt:      &now,
			ConsultedKind:   kind,
			DocumentVersion: version,
		}
		if doc != nil {
			approval.ContentSHA256 = doc.ContentSHA256
		}
		if err := tr.CreateApproval(approval); err != nil {
			return err
		}
		evType := models.WorkflowEventDecision
		detail := fmt.Sprintf("%s sur l'étape « %s »", decisionLabel(in.Decision), step.Name)
		if onBehalf != nil {
			evType = models.WorkflowEventDelegated
			detail += " (par délégation)"
		}
		if err := s.record(tr, inst, evType, &in.ActorID, &step.ID, detail); err != nil {
			return err
		}

		// La décision commentée apparaît aussi dans la discussion du document : le demandeur retrouve
		// au même endroit ce qu'on lui reproche ou ce qu'on lui demande de corriger.
		if text := approval.Comment; text != "" && s.collabRepo != nil {
			kind := map[string]string{
				models.ApprovalDecisionApprove: "approve",
				models.ApprovalDecisionReject:  "reject",
				models.ApprovalDecisionReturn:  "return",
			}[in.Decision]
			docID, author := inst.DocumentID, in.ActorID
			fx.add(func() {
				_ = s.collabRepo.CreateComment(&models.DocumentComment{
					DocumentID: docID, AuthorID: author, Content: text, Kind: kind,
				})
			})
		}

		switch in.Decision {
		case models.ApprovalDecisionReject:
			return s.finishRejected(tr, inst, in.ActorID, approval.Comment, &fx)
		case models.ApprovalDecisionReturn:
			return s.returnForCorrection(tr, inst, step, in.ActorID, approval.Comment, version, &fx)
		}

		approved, err := tr.CountDistinctDeciders(inst.ID, step.ID, inst.Round, models.ApprovalDecisionApprove)
		if err != nil {
			return err
		}
		if !workflowrules.StepSatisfied(step, int(approved)) {
			ids := append(s.eligibleUserIDs(step, inst), inst.InitiatorID)
			fx.add(func() { s.pushWorkflowStats(ids...) })
			return nil
		}
		return s.advance(tr, inst, &fx)
	})
	if err != nil {
		return err
	}
	fx.run()
	return nil
}

func decisionLabel(d string) string {
	switch d {
	case models.ApprovalDecisionApprove:
		return "Approuvé"
	case models.ApprovalDecisionReject:
		return "Rejeté"
	case models.ApprovalDecisionReturn:
		return "Renvoyé pour correction"
	default:
		return d
	}
}

// ---------------------------------------------------------------- déroulement automatique

// record ajoute un événement à la chronologie de l'instance.
func (s *WorkflowService) record(tr *repository.WorkflowRepository, inst *models.WorkflowInstance, typ string, actor, step *uint, detail string) error {
	return tr.CreateEvent(&models.WorkflowEvent{
		InstanceID: inst.ID, Round: inst.Round, Type: typ, ActorID: actor, StepID: step, Detail: detail, CreatedAt: time.Now(),
	})
}

func (s *WorkflowService) recordSkipped(tr *repository.WorkflowRepository, inst *models.WorkflowInstance, step models.WorkflowStep) error {
	return s.record(tr, inst, models.WorkflowEventStepSkipped, nil, &step.ID,
		fmt.Sprintf("Étape « %s » ignorée : condition non remplie (%s)", step.Name, conditionLabel(&step)))
}

func conditionLabel(step *models.WorkflowStep) string {
	var parts []string
	if strings.TrimSpace(step.ConditionClassifications) != "" {
		parts = append(parts, "classification "+step.ConditionClassifications)
	}
	if strings.TrimSpace(step.ConditionDepartments) != "" {
		parts = append(parts, "département "+step.ConditionDepartments)
	}
	return strings.Join(parts, ", ")
}

// advance passe à la prochaine étape applicable, ou termine le circuit.
func (s *WorkflowService) advance(tr *repository.WorkflowRepository, inst *models.WorkflowInstance, fx *effects) error {
	cur := inst.CurrentStep
	if cur == nil {
		return errors.New("no current step")
	}
	steps, err := tr.ListWorkflowSteps(inst.WorkflowID)
	if err != nil {
		return err
	}
	next, skipped := workflowrules.NextApplicableStep(steps, cur.StepOrder, inst.Document)
	for _, sk := range skipped {
		if err := s.recordSkipped(tr, inst, sk); err != nil {
			return err
		}
	}
	if next == nil {
		return s.finishApproved(tr, inst, fx)
	}
	return s.activateStep(tr, inst, next, fx)
}

func (s *WorkflowService) activateStep(tr *repository.WorkflowRepository, inst *models.WorkflowInstance, next *models.WorkflowStep, fx *effects) error {
	now := time.Now()
	if err := tr.UpdateInstanceFields(inst.ID, map[string]any{
		"current_step_id":  next.ID,
		"step_started_at":  now,
		"escalated_at":     nil,
		"last_reminder_at": nil,
	}); err != nil {
		return err
	}
	inst.CurrentStepID = &next.ID
	inst.StepStartedAt = &now
	inst.EscalatedAt = nil
	if err := s.record(tr, inst, models.WorkflowEventStepStarted, nil, &next.ID, fmt.Sprintf("Étape « %s »", next.Name)); err != nil {
		return err
	}
	snapshot := *inst
	fx.add(func() {
		title := s.docTitle(snapshot.DocumentID)
		if s.notify != nil {
			_ = s.notify.Send(snapshot.InitiatorID, NotifTypeWorkflowAdvanced, "Étape suivante",
				fmt.Sprintf("« %s » : étape « %s » en cours de validation.", title, next.Name), "/workflows/en-cours")
		}
		s.notifyApproversForStep(&snapshot, next, snapshot.InitiatorID)
		s.pushWorkflowStats(append(s.eligibleUserIDs(next, &snapshot), snapshot.InitiatorID)...)
	})
	return nil
}

func (s *WorkflowService) finishApproved(tr *repository.WorkflowRepository, inst *models.WorkflowInstance, fx *effects) error {
	now := time.Now()
	if err := tr.UpdateInstanceFinished(inst.ID, models.WorkflowInstanceApproved, now); err != nil {
		return err
	}
	if err := tr.UpdateDocumentStatus(inst.DocumentID, models.DocumentStatusApproved); err != nil {
		return err
	}
	wfName := ""
	if inst.Workflow != nil {
		wfName = inst.Workflow.Name
		if inst.Workflow.OnApproved == models.WorkflowActionArchive {
			if err := tr.ArchiveDocument(inst.DocumentID); err != nil {
				return err
			}
			if err := s.record(tr, inst, models.WorkflowEventAutoAction, nil, nil, "Document archivé automatiquement"); err != nil {
				return err
			}
			if s.sealArchive != nil {
				docID := inst.DocumentID
				fx.add(func() { s.sealArchive(docID) })
			}
		}
	}
	if err := s.record(tr, inst, models.WorkflowEventFinished, nil, nil, "Document approuvé"); err != nil {
		return err
	}
	snapshot := *inst
	fx.add(func() {
		title := s.docTitle(snapshot.DocumentID)
		msg := fmt.Sprintf("Le document « %s » a été approuvé", title)
		if wfName != "" {
			msg = fmt.Sprintf("%s (%s).", msg, wfName)
		} else {
			msg += "."
		}
		if s.notify != nil {
			_ = s.notify.Send(snapshot.InitiatorID, NotifTypeWorkflowApproved, "Validation approuvée", msg,
				fmt.Sprintf("/documents/%d", snapshot.DocumentID))
		}
		s.pushWorkflowStats(snapshot.InitiatorID)
	})
	return nil
}

func (s *WorkflowService) finishRejected(tr *repository.WorkflowRepository, inst *models.WorkflowInstance, rejectorID uint, comment string, fx *effects) error {
	now := time.Now()
	if err := tr.UpdateInstanceFinished(inst.ID, models.WorkflowInstanceRejected, now); err != nil {
		return err
	}
	rejectedVer := s.resolveCurrentVersionNumber(inst.DocumentID)
	if err := tr.UpdateDocumentVersionMeta(inst.DocumentID, rejectedVer, &rejectedVer, models.DocumentStatusRejected); err != nil {
		return err
	}
	if err := s.record(tr, inst, models.WorkflowEventFinished, &rejectorID, nil, "Document rejeté"); err != nil {
		return err
	}
	snapshot := *inst
	fx.add(func() {
		title := s.docTitle(snapshot.DocumentID)
		msg := fmt.Sprintf("Le document « %s » a été rejeté.", title)
		if comment != "" {
			msg += " Motif : " + comment
		}
		if s.notify != nil {
			_ = s.notify.Send(snapshot.InitiatorID, NotifTypeWorkflowRejected, "Validation rejetée", msg,
				fmt.Sprintf("/documents/%d", snapshot.DocumentID))
		}
		s.pushWorkflowStats(snapshot.InitiatorID, rejectorID)
	})
	return nil
}

// returnForCorrection suspend le circuit : le document repasse en brouillon pour que son auteur le
// corrige ; l'instance reste ouverte et reprendra après le dépôt d'une nouvelle version.
func (s *WorkflowService) returnForCorrection(tr *repository.WorkflowRepository, inst *models.WorkflowInstance, step *models.WorkflowStep, actorID uint, comment string, version int, fx *effects) error {
	if err := tr.UpdateInstanceFields(inst.ID, map[string]any{
		"status":              models.WorkflowInstanceReturned,
		"current_step_id":     nil,
		"returned_step_id":    step.ID,
		"returned_at_version": version,
	}); err != nil {
		return err
	}
	if err := tr.UpdateDocumentStatus(inst.DocumentID, models.DocumentStatusDraft); err != nil {
		return err
	}
	if err := s.record(tr, inst, models.WorkflowEventReturned, &actorID, &step.ID,
		fmt.Sprintf("Correction demandée à l'étape « %s »", step.Name)); err != nil {
		return err
	}
	snapshot := *inst
	fx.add(func() {
		title := s.docTitle(snapshot.DocumentID)
		if s.notify != nil {
			_ = s.notify.Send(snapshot.InitiatorID, NotifTypeWorkflowReturned, "Correction demandée",
				fmt.Sprintf("« %s » doit être corrigé avant de reprendre la validation. Motif : %s", title, comment),
				fmt.Sprintf("/documents/%d", snapshot.DocumentID))
		}
		s.pushWorkflowStats(snapshot.InitiatorID, actorID)
	})
	return nil
}

// Resubmit reprend un circuit renvoyé pour correction : une nouvelle version est exigée, un nouveau
// tour commence à la première étape applicable (les approbations du tour précédent portaient sur
// l'ancienne version et sont conservées à titre d'historique).
func (s *WorkflowService) Resubmit(instanceID, userID uint, comment string) error {
	var fx effects
	err := s.repo.Transaction(func(tr *repository.WorkflowRepository) error {
		inst, err := tr.LockInstance(instanceID)
		if err != nil {
			return err
		}
		if inst.InitiatorID != userID {
			return errors.New("forbidden")
		}
		if inst.Status != models.WorkflowInstanceReturned {
			return errors.New("cette validation n'attend pas de correction")
		}
		cur := s.resolveCurrentVersionNumber(inst.DocumentID)
		if inst.ReturnedAtVersion != nil && cur <= *inst.ReturnedAtVersion {
			return errors.New("importez une nouvelle version avant de reprendre la validation")
		}
		wf, err := s.repo.GetWorkflow(inst.WorkflowID)
		if err != nil {
			return err
		}
		if !wf.IsActive {
			return errors.New("workflow is inactive")
		}
		first, skipped := workflowrules.NextApplicableStep(wf.Steps, 0, inst.Document)
		if first == nil {
			return errors.New("aucune étape de ce circuit ne s'applique à ce document")
		}
		if err := s.checkRunnable(wf, inst.Document, inst.InitiatorID); err != nil {
			return err
		}
		now := time.Now()
		fields := map[string]any{
			"status":              models.WorkflowInstanceInProgress,
			"round":               inst.Round + 1,
			"current_step_id":     first.ID,
			"step_started_at":     now,
			"escalated_at":        nil,
			"last_reminder_at":    nil,
			"returned_step_id":    nil,
			"returned_at_version": nil,
		}
		if strings.TrimSpace(comment) != "" {
			fields["comment"] = strings.TrimSpace(comment)
		}
		if err := tr.UpdateInstanceFields(inst.ID, fields); err != nil {
			return err
		}
		if err := tr.UpdateDocumentStatus(inst.DocumentID, models.DocumentStatusValidation); err != nil {
			return err
		}
		inst.Round++
		inst.Status = models.WorkflowInstanceInProgress
		inst.CurrentStepID = &first.ID
		inst.StepStartedAt = &now
		inst.EscalatedAt = nil
		if err := s.record(tr, inst, models.WorkflowEventResubmitted, &userID, nil,
			fmt.Sprintf("Nouvelle version (v%d) soumise, nouveau tour %d", cur, inst.Round)); err != nil {
			return err
		}
		for _, sk := range skipped {
			if err := s.recordSkipped(tr, inst, sk); err != nil {
				return err
			}
		}
		if err := s.record(tr, inst, models.WorkflowEventStepStarted, nil, &first.ID, fmt.Sprintf("Étape « %s »", first.Name)); err != nil {
			return err
		}
		snapshot := *inst
		fx.add(func() {
			s.notifyApproversForStep(&snapshot, first, snapshot.InitiatorID)
			s.pushWorkflowStats(append(s.eligibleUserIDs(first, &snapshot), snapshot.InitiatorID)...)
		})
		return nil
	})
	if err != nil {
		return err
	}
	fx.run()
	return nil
}

// Cancel annule une validation ouverte (en cours ou à corriger).
func (s *WorkflowService) Cancel(instanceID, userID uint, isAdmin bool) error {
	var fx effects
	err := s.repo.Transaction(func(tr *repository.WorkflowRepository) error {
		inst, err := tr.LockInstance(instanceID)
		if err != nil {
			return err
		}
		if inst.InitiatorID != userID && !isAdmin {
			return errors.New("forbidden")
		}
		if inst.Status != models.WorkflowInstanceInProgress && inst.Status != models.WorkflowInstanceReturned {
			return errors.New("cannot cancel")
		}
		now := time.Now()
		if err := tr.UpdateInstanceCancelled(inst.ID, now); err != nil {
			return err
		}
		if err := tr.UpdateDocumentStatus(inst.DocumentID, models.DocumentStatusDraft); err != nil {
			return err
		}
		if err := s.record(tr, inst, models.WorkflowEventCancelled, &userID, nil, "Validation annulée"); err != nil {
			return err
		}
		snapshot := *inst
		step := inst.CurrentStep
		fx.add(func() {
			if step != nil {
				s.notifyApproversCancelled(&snapshot, step, userID)
			}
			title := s.docTitle(snapshot.DocumentID)
			if snapshot.InitiatorID != userID && s.notify != nil {
				_ = s.notify.Send(snapshot.InitiatorID, NotifTypeWorkflowCancelled, "Workflow annulé",
					fmt.Sprintf("La validation de « %s » a été annulée par un administrateur.", title), "/workflows/en-cours")
			}
			s.pushWorkflowStats(snapshot.InitiatorID, userID)
		})
		return nil
	})
	if err != nil {
		return err
	}
	fx.run()
	return nil
}

// ---------------------------------------------------------------- consultation prouvée côté serveur

// RecordConsultation enregistre qu'un approbateur a ouvert (aperçu) ou téléchargé le document d'une
// validation en cours. Appelé par les routes d'aperçu et de téléchargement ; sans effet pour les
// autres utilisateurs.
func (s *WorkflowService) RecordConsultation(docID, userID uint, role, kind string) {
	if kind != models.ConsultationPreview && kind != models.ConsultationDownload {
		return
	}
	inst, err := s.repo.ActiveInstanceForDocument(docID)
	if err != nil || inst.ID == 0 || inst.Status != models.WorkflowInstanceInProgress || inst.CurrentStep == nil {
		return
	}
	actx, err := s.approverContext(userID, role)
	if err != nil {
		return
	}
	if ok, _ := actx.CanApprove(inst.CurrentStep, inst.EscalatedAt != nil); !ok {
		return
	}
	_ = s.repo.UpsertConsultation(&models.WorkflowConsultation{
		InstanceID: inst.ID, UserID: userID, Round: inst.Round, Kind: kind, ConsultedAt: time.Now(),
	})
}

// ---------------------------------------------------------------- notifications

func (s *WorkflowService) notifyApproversForStep(inst *models.WorkflowInstance, step *models.WorkflowStep, skipUserID uint) {
	if s.notify == nil || step == nil {
		return
	}
	full, err := s.repo.GetStep(step.ID)
	if err == nil {
		step = full
	}
	filtered := make([]uint, 0)
	for _, id := range s.eligibleUserIDs(step, inst) {
		if id != skipUserID {
			filtered = append(filtered, id)
		}
	}
	if len(filtered) == 0 {
		return
	}
	title := s.docTitle(inst.DocumentID)
	msg := fmt.Sprintf("« %s » attend votre validation", title)
	if step.Name != "" {
		msg = fmt.Sprintf("« %s » — étape « %s »", title, step.Name)
	}
	if inst.Workflow != nil && inst.Workflow.Name != "" {
		msg += fmt.Sprintf(" (%s)", inst.Workflow.Name)
	} else if wf, err := s.repo.GetWorkflow(inst.WorkflowID); err == nil && wf.Name != "" {
		msg += fmt.Sprintf(" (%s)", wf.Name)
	}
	s.notify.SendMany(filtered, NotifTypeWorkflowPending, "Approbation requise", msg, "/workflows/approbations")
}

func (s *WorkflowService) notifyApproversCancelled(inst *models.WorkflowInstance, step *models.WorkflowStep, cancelledBy uint) {
	if s.notify == nil || step == nil {
		return
	}
	filtered := make([]uint, 0)
	for _, id := range s.eligibleUserIDs(step, inst) {
		if id != cancelledBy && id != inst.InitiatorID {
			filtered = append(filtered, id)
		}
	}
	if len(filtered) == 0 {
		return
	}
	s.notify.SendMany(filtered, NotifTypeWorkflowCancelled, "Workflow annulé",
		fmt.Sprintf("La demande de validation pour « %s » a été annulée.", s.docTitle(inst.DocumentID)),
		"/workflows/approbations")
}
