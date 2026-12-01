package repository

import (
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/workflowrules"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type WorkflowRepository struct {
	db *gorm.DB
}

func NewWorkflowRepository(db *gorm.DB) *WorkflowRepository {
	return &WorkflowRepository{db: db}
}

func (r *WorkflowRepository) FindWorkflowByName(name string) (*models.Workflow, error) {
	var w models.Workflow
	err := r.db.Preload("Steps", func(db *gorm.DB) *gorm.DB {
		return db.Order("step_order ASC")
	}).Preload("Steps.Approvers").Where("name = ?", name).First(&w).Error
	return &w, err
}

func (r *WorkflowRepository) ListWorkflows() ([]models.Workflow, error) {
	var rows []models.Workflow
	err := r.db.Preload("Steps", func(db *gorm.DB) *gorm.DB {
		return db.Order("step_order ASC")
	}).Where("is_active = ?", true).Find(&rows).Error
	return rows, err
}

// ListAllWorkflows inclut inactifs (admin).
func (r *WorkflowRepository) ListAllWorkflows() ([]models.Workflow, error) {
	var rows []models.Workflow
	err := r.db.Preload("Steps", func(db *gorm.DB) *gorm.DB {
		return db.Order("step_order ASC")
	}).Preload("Steps.Approvers").Order("name ASC").Find(&rows).Error
	return rows, err
}

func (r *WorkflowRepository) CountInstancesForWorkflow(workflowID uint) (int64, error) {
	var n int64
	err := r.db.Model(&models.WorkflowInstance{}).Where("workflow_id = ?", workflowID).Count(&n).Error
	return n, err
}

func (r *WorkflowRepository) WorkflowNameTaken(name string, excludeID uint) (bool, error) {
	q := r.db.Model(&models.Workflow{}).Where("name = ?", name)
	if excludeID > 0 {
		q = q.Where("id <> ?", excludeID)
	}
	var n int64
	err := q.Count(&n).Error
	return n > 0, err
}

func (r *WorkflowRepository) UpdateWorkflowFields(id uint, fields map[string]any) error {
	return r.db.Model(&models.Workflow{}).Where("id = ?", id).Updates(fields).Error
}

func (r *WorkflowRepository) ReplaceWorkflowSteps(workflowID uint, steps []models.WorkflowStep) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var stepIDs []uint
		if err := tx.Model(&models.WorkflowStep{}).Where("workflow_id = ?", workflowID).Pluck("id", &stepIDs).Error; err != nil {
			return err
		}
		if len(stepIDs) > 0 {
			if err := tx.Where("step_id IN ?", stepIDs).Delete(&models.WorkflowApprover{}).Error; err != nil {
				return err
			}
			if err := tx.Where("workflow_id = ?", workflowID).Delete(&models.WorkflowStep{}).Error; err != nil {
				return err
			}
		}
		for i := range steps {
			st := &steps[i]
			st.ID = 0
			st.WorkflowID = workflowID
			for j := range st.Approvers {
				st.Approvers[j].ID = 0
				st.Approvers[j].StepID = 0
			}
			if err := tx.Create(st).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *WorkflowRepository) DeleteWorkflow(workflowID uint) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var stepIDs []uint
		if err := tx.Model(&models.WorkflowStep{}).Where("workflow_id = ?", workflowID).Pluck("id", &stepIDs).Error; err != nil {
			return err
		}
		if len(stepIDs) > 0 {
			if err := tx.Where("step_id IN ?", stepIDs).Delete(&models.WorkflowApprover{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("workflow_id = ?", workflowID).Delete(&models.WorkflowStep{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Workflow{}, workflowID).Error
	})
}

func (r *WorkflowRepository) GetWorkflow(id uint) (*models.Workflow, error) {
	var w models.Workflow
	err := r.db.Preload("Steps", func(db *gorm.DB) *gorm.DB {
		return db.Order("step_order ASC")
	}).Preload("Steps.Approvers").First(&w, id).Error
	return &w, err
}

// CreateWorkflow insère le workflow. Les booléens à valeur par défaut « true » sont réécrits après
// l'insertion : GORM ignore sinon un false explicite.
func (r *WorkflowRepository) CreateWorkflow(w *models.Workflow) error {
	active, enforce := w.IsActive, w.EnforceSeparation
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(w).Error; err != nil {
			return err
		}
		w.IsActive, w.EnforceSeparation = active, enforce
		return tx.Model(&models.Workflow{}).Where("id = ?", w.ID).
			Updates(map[string]any{"is_active": active, "enforce_separation": enforce}).Error
	})
}

func (r *WorkflowRepository) CreateInstance(inst *models.WorkflowInstance) error {
	return r.db.Create(inst).Error
}

func (r *WorkflowRepository) SaveInstance(inst *models.WorkflowInstance) error {
	return r.db.Save(inst).Error
}

// UpdateInstanceCurrentStep évite GORM Save qui réécrit current_step_id depuis CurrentStep preload.
func (r *WorkflowRepository) UpdateInstanceCurrentStep(instanceID uint, stepID *uint) error {
	return r.db.Model(&models.WorkflowInstance{}).Where("id = ?", instanceID).
		Update("current_step_id", stepID).Error
}

func (r *WorkflowRepository) UpdateInstanceFinished(instanceID uint, status string, finishedAt time.Time) error {
	return r.db.Model(&models.WorkflowInstance{}).Where("id = ?", instanceID).Updates(map[string]any{
		"status":          status,
		"finished_at":     finishedAt,
		"current_step_id": nil,
	}).Error
}

func (r *WorkflowRepository) UpdateInstanceCancelled(instanceID uint, finishedAt time.Time) error {
	return r.db.Model(&models.WorkflowInstance{}).Where("id = ?", instanceID).Updates(map[string]any{
		"status":          models.WorkflowInstanceCancelled,
		"finished_at":     finishedAt,
		"current_step_id": nil,
	}).Error
}

func (r *WorkflowRepository) GetInstance(id uint) (*models.WorkflowInstance, error) {
	var inst models.WorkflowInstance
	err := r.db.Preload("Workflow").Preload("Document").Preload("CurrentStep.Approvers").
		First(&inst, id).Error
	return &inst, err
}

func (r *WorkflowRepository) GetStep(id uint) (*models.WorkflowStep, error) {
	var s models.WorkflowStep
	err := r.db.Preload("Approvers").First(&s, id).Error
	return &s, err
}

func (r *WorkflowRepository) CreateApproval(a *models.WorkflowApproval) error {
	return r.db.Create(a).Error
}

// CountDistinctDeciders compte les personnes distinctes ayant pris la décision donnée sur l'étape, dans le tour.
func (r *WorkflowRepository) CountDistinctDeciders(instanceID, stepID uint, round int, decision string) (int64, error) {
	var n int64
	err := r.db.Model(&models.WorkflowApproval{}).
		Where("instance_id = ? AND step_id = ? AND round = ? AND decision = ?", instanceID, stepID, round, decision).
		Distinct("approver_id").Count(&n).Error
	return n, err
}

func (r *WorkflowRepository) HasUserDecided(instanceID, stepID uint, round int, userID uint) (bool, error) {
	var n int64
	err := r.db.Model(&models.WorkflowApproval{}).
		Where("instance_id = ? AND step_id = ? AND round = ? AND (approver_id = ? OR on_behalf_of_id = ?)", instanceID, stepID, round, userID, userID).
		Count(&n).Error
	return n > 0, err
}

// ListDecisionActors associe chaque personne ayant décidé dans le tour (décideur ou délégant) à l'étape concernée.
func (r *WorkflowRepository) ListDecisionActors(instanceID uint, round int) (map[uint]uint, error) {
	var rows []models.WorkflowApproval
	if err := r.db.Where("instance_id = ? AND round = ?", instanceID, round).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]uint, len(rows))
	for _, a := range rows {
		out[a.ApproverID] = a.StepID
		if a.OnBehalfOfID != nil {
			out[*a.OnBehalfOfID] = a.StepID
		}
	}
	return out, nil
}

func (r *WorkflowRepository) ListInstancesByStatus(status string, initiatorID *uint, limit int) ([]models.WorkflowInstance, error) {
	return r.ListInstancesByStatuses(statusList(status), initiatorID, limit)
}

// ListInstancesByStatuses liste les instances dont le statut figure dans statuses (toutes si vide).
func (r *WorkflowRepository) ListInstancesByStatuses(statuses []string, initiatorID *uint, limit int) ([]models.WorkflowInstance, error) {
	var rows []models.WorkflowInstance
	q := r.db.Preload("Workflow").Preload("Document").Preload("CurrentStep.Approvers")
	if len(statuses) > 0 {
		q = q.Where("status IN ?", statuses)
	}
	if initiatorID != nil {
		q = q.Where("initiator_id = ?", *initiatorID)
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	order := "started_at DESC"
	if len(statuses) == 1 && statuses[0] != models.WorkflowInstanceInProgress {
		order = "COALESCE(finished_at, started_at) DESC"
	}
	return rows, q.Order(order).Find(&rows).Error
}

func (r *WorkflowRepository) ListCompletedInstances(initiatorID *uint, statuses []string, limit int) ([]models.WorkflowInstance, error) {
	var rows []models.WorkflowInstance
	if len(statuses) == 0 {
		statuses = completedInstanceStatuses()
	}
	q := r.db.Preload("Workflow").Preload("Document").Preload("CurrentStep").
		Where("status IN ?", statuses)
	if initiatorID != nil {
		q = q.Where("initiator_id = ?", *initiatorID)
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	return rows, q.Order("COALESCE(finished_at, started_at) DESC").Find(&rows).Error
}

// ListCompletedInstancesForParticipant instances terminees initiees ou validees par l'utilisateur.
func (r *WorkflowRepository) ListCompletedInstancesForParticipant(userID uint, statuses []string, limit int) ([]models.WorkflowInstance, error) {
	var rows []models.WorkflowInstance
	if len(statuses) == 0 {
		statuses = completedInstanceStatuses()
	}
	q := r.db.Preload("Workflow").Preload("Document").Preload("CurrentStep").
		Where("status IN ?", statuses).
		Where(
			`initiator_id = ? OR EXISTS (
				SELECT 1 FROM workflow_approvals wa
				WHERE wa.instance_id = workflow_instances.id AND wa.approver_id = ?
			)`,
			userID, userID,
		)
	if limit > 0 {
		q = q.Limit(limit)
	}
	return rows, q.Order("COALESCE(finished_at, started_at) DESC").Find(&rows).Error
}

func completedInstanceStatuses() []string {
	return []string{
		models.WorkflowInstanceApproved,
		models.WorkflowInstanceRejected,
		models.WorkflowInstanceCancelled,
	}
}

func (r *WorkflowRepository) ListApprovals(instanceID uint) ([]models.WorkflowApproval, error) {
	var rows []models.WorkflowApproval
	err := r.db.Preload("Step").Preload("Approver").
		Where("instance_id = ?", instanceID).
		Order("decided_at ASC").
		Find(&rows).Error
	return rows, err
}

func (r *WorkflowRepository) ListInstancesByApprover(approverID uint, limit int) ([]models.WorkflowInstance, error) {
	var rows []models.WorkflowInstance
	idsSub := r.db.Model(&models.WorkflowInstance{}).
		Select("workflow_instances.id").
		Joins("JOIN workflow_approvals ON workflow_approvals.instance_id = workflow_instances.id").
		Where("workflow_approvals.approver_id = ?", approverID).
		Where("workflow_instances.status IN ?", completedInstanceStatuses()).
		Group("workflow_instances.id")

	q := r.db.Preload("Workflow").Preload("Document").
		Where("workflow_instances.id IN (?)", idsSub).
		Order("COALESCE(workflow_instances.finished_at, workflow_instances.started_at) DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	return rows, q.Find(&rows).Error
}

// ListPendingCandidates instances EN_COURS où l'utilisateur n'a pas encore validé l'étape courante.
func (r *WorkflowRepository) ListPendingCandidates(userID uint) ([]models.WorkflowInstance, error) {
	var rows []models.WorkflowInstance
	err := r.db.Preload("Workflow").Preload("Document").Preload("CurrentStep.Approvers").
		Where("workflow_instances.status = ?", models.WorkflowInstanceInProgress).
		Where("workflow_instances.current_step_id IS NOT NULL").
		Where(`NOT EXISTS (
			SELECT 1 FROM workflow_approvals wa
			WHERE wa.instance_id = workflow_instances.id
			AND wa.step_id = workflow_instances.current_step_id
			AND wa.round = workflow_instances.round
			AND (wa.approver_id = ? OR wa.on_behalf_of_id = ?)
		)`, userID, userID).
		Order("workflow_instances.started_at ASC").
		Find(&rows).Error
	return rows, err
}

func (r *WorkflowRepository) CountInstancesByStatus(status string, initiatorID *uint) (int64, error) {
	return r.CountInstancesByStatuses(statusList(status), initiatorID)
}

func (r *WorkflowRepository) CountInstancesByStatuses(statuses []string, initiatorID *uint) (int64, error) {
	var n int64
	q := r.db.Model(&models.WorkflowInstance{})
	if len(statuses) > 0 {
		q = q.Where("status IN ?", statuses)
	}
	if initiatorID != nil {
		q = q.Where("initiator_id = ?", *initiatorID)
	}
	return n, q.Count(&n).Error
}

func statusList(status string) []string {
	if status == "" {
		return nil
	}
	return []string{status}
}

func (r *WorkflowRepository) CountApprovers(stepID uint) (int64, error) {
	var n int64
	err := r.db.Model(&models.WorkflowApprover{}).Where("step_id = ?", stepID).Count(&n).Error
	return n, err
}

func (r *WorkflowRepository) UpdateDocumentStatus(docID uint, status string) error {
	return r.db.Model(&models.Document{}).Where("id = ?", docID).Update("status", status).Error
}

func (r *WorkflowRepository) UpdateDocumentVersionMeta(docID uint, current int, rejected *int, status string) error {
	updates := map[string]any{
		"current_version_number": current,
	}
	if status != "" {
		updates["status"] = status
	}
	if rejected != nil {
		updates["rejected_at_version"] = *rejected
	}
	return r.db.Model(&models.Document{}).Where("id = ?", docID).Updates(updates).Error
}

func (r *WorkflowRepository) LastRejectedInstance(docID uint) (*models.WorkflowInstance, error) {
	var inst models.WorkflowInstance
	err := r.db.Where("document_id = ? AND status = ?", docID, models.WorkflowInstanceRejected).
		Order("finished_at DESC").First(&inst).Error
	return &inst, err
}

func (r *WorkflowRepository) LastRejectApproval(instanceID uint) (*models.WorkflowApproval, error) {
	var a models.WorkflowApproval
	err := r.db.Where("instance_id = ? AND decision = ?", instanceID, models.ApprovalDecisionReject).
		Order("decided_at DESC").First(&a).Error
	return &a, err
}

func (r *WorkflowRepository) LastApprovalWithDecision(instanceID uint, decision string) (*models.WorkflowApproval, error) {
	var a models.WorkflowApproval
	err := r.db.Where("instance_id = ? AND decision = ?", instanceID, decision).
		Order("decided_at DESC").First(&a).Error
	return &a, err
}

func (r *WorkflowRepository) ArchiveDocument(docID uint) error {
	now := time.Now()
	return r.db.Model(&models.Document{}).Where("id = ?", docID).Updates(map[string]any{
		"status":      "ARCHIVE",
		"is_archived": true,
		"archived_at": &now,
	}).Error
}

// UserMayAccessDocumentForWorkflow true si l'utilisateur peut décider sur l'étape courante d'une
// instance en cours du document (approbateur direct, délégué ou cible d'escalade).
func (r *WorkflowRepository) UserMayAccessDocumentForWorkflow(docID, userID uint, role string) (bool, error) {
	var inst models.WorkflowInstance
	err := r.db.Preload("CurrentStep.Approvers").
		Where("document_id = ? AND status = ?", docID, models.WorkflowInstanceInProgress).
		First(&inst).Error
	if err == gorm.ErrRecordNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if inst.CurrentStep == nil {
		return false, nil
	}
	delegators, err := r.ActiveDelegators(userID, time.Now())
	if err != nil {
		return false, err
	}
	ctx := workflowrules.ApproverContext{UserID: userID, Role: role, Delegators: delegators}
	ok, _ := ctx.CanApprove(inst.CurrentStep, inst.EscalatedAt != nil)
	return ok, nil
}

// ---------------------------------------------------------------- transaction et verrou

// Transaction exécute fn dans une transaction ; le dépôt reçu est lié à cette transaction.
func (r *WorkflowRepository) Transaction(fn func(tx *WorkflowRepository) error) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		return fn(&WorkflowRepository{db: tx})
	})
}

// LockInstance verrouille la ligne de l'instance (SELECT … FOR UPDATE) puis charge ses relations :
// deux décisions simultanées sont ainsi sérialisées.
func (r *WorkflowRepository) LockInstance(id uint) (*models.WorkflowInstance, error) {
	var inst models.WorkflowInstance
	if err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&inst, id).Error; err != nil {
		return nil, err
	}
	if err := r.db.Preload("Workflow").Preload("Document").Preload("CurrentStep.Approvers").
		First(&inst, id).Error; err != nil {
		return nil, err
	}
	return &inst, nil
}

// UpdateInstanceFields met à jour des colonnes précises (évite Save qui réécrit les relations chargées).
func (r *WorkflowRepository) UpdateInstanceFields(id uint, fields map[string]any) error {
	return r.db.Model(&models.WorkflowInstance{}).Where("id = ?", id).Updates(fields).Error
}

// ListWorkflowSteps renvoie les étapes d'un workflow, triées, avec leurs approbateurs.
func (r *WorkflowRepository) ListWorkflowSteps(workflowID uint) ([]models.WorkflowStep, error) {
	var rows []models.WorkflowStep
	err := r.db.Preload("Approvers").Where("workflow_id = ?", workflowID).Order("step_order ASC").Find(&rows).Error
	return rows, err
}

// ListActiveWorkflowsFull liste les workflows actifs avec étapes et approbateurs (routage automatique).
func (r *WorkflowRepository) ListActiveWorkflowsFull() ([]models.Workflow, error) {
	var rows []models.Workflow
	err := r.db.Preload("Steps", func(db *gorm.DB) *gorm.DB { return db.Order("step_order ASC") }).
		Preload("Steps.Approvers").Where("is_active = ?", true).Find(&rows).Error
	return rows, err
}

func (r *WorkflowRepository) ActiveInstanceForDocument(docID uint) (*models.WorkflowInstance, error) {
	var inst models.WorkflowInstance
	err := r.db.Preload("CurrentStep.Approvers").
		Where("document_id = ? AND status IN ?", docID, []string{models.WorkflowInstanceInProgress, models.WorkflowInstanceReturned}).
		Order("started_at DESC").First(&inst).Error
	return &inst, err
}

// ---------------------------------------------------------------- événements et consultations

func (r *WorkflowRepository) CreateEvent(e *models.WorkflowEvent) error {
	return r.db.Create(e).Error
}

func (r *WorkflowRepository) ListEvents(instanceID uint) ([]models.WorkflowEvent, error) {
	var rows []models.WorkflowEvent
	err := r.db.Preload("Actor").Where("instance_id = ?", instanceID).Order("created_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

// UpsertConsultation enregistre (ou rafraîchit) la consultation d'un document par un approbateur.
func (r *WorkflowRepository) UpsertConsultation(c *models.WorkflowConsultation) error {
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "instance_id"}, {Name: "user_id"}, {Name: "round"}, {Name: "kind"}},
		DoUpdates: clause.AssignmentColumns([]string{"consulted_at"}),
	}).Create(c).Error
}

// ConsultationKind renvoie le mode de consultation enregistré (aperçu de préférence), "" si aucun.
func (r *WorkflowRepository) ConsultationKind(instanceID, userID uint, round int) (string, error) {
	var rows []models.WorkflowConsultation
	if err := r.db.Where("instance_id = ? AND user_id = ? AND round = ?", instanceID, userID, round).Find(&rows).Error; err != nil {
		return "", err
	}
	kind := ""
	for _, c := range rows {
		if c.Kind == models.ConsultationPreview {
			return c.Kind, nil
		}
		kind = c.Kind
	}
	return kind, nil
}

// ---------------------------------------------------------------- automatisation (revendications atomiques)

// ClaimEscalation marque l'escalade de l'instance ; vrai si ce processus l'a obtenue (sûr en multi-instances).
func (r *WorkflowRepository) ClaimEscalation(id uint, now time.Time) (bool, error) {
	res := r.db.Model(&models.WorkflowInstance{}).
		Where("id = ? AND status = ? AND escalated_at IS NULL", id, models.WorkflowInstanceInProgress).
		Update("escalated_at", now)
	return res.RowsAffected == 1, res.Error
}

// ClaimReminder marque l'envoi d'un rappel si le précédent est antérieur à cutoff.
func (r *WorkflowRepository) ClaimReminder(id uint, now, cutoff time.Time) (bool, error) {
	res := r.db.Model(&models.WorkflowInstance{}).
		Where("id = ? AND status = ? AND (last_reminder_at IS NULL OR last_reminder_at <= ?)", id, models.WorkflowInstanceInProgress, cutoff).
		Update("last_reminder_at", now)
	return res.RowsAffected == 1, res.Error
}

// ---------------------------------------------------------------- délégations

func (r *WorkflowRepository) CreateDelegation(d *models.WorkflowDelegation) error {
	return r.db.Create(d).Error
}

func (r *WorkflowRepository) GetDelegation(id uint) (*models.WorkflowDelegation, error) {
	var d models.WorkflowDelegation
	err := r.db.First(&d, id).Error
	return &d, err
}

func (r *WorkflowRepository) RevokeDelegation(id uint, at time.Time) error {
	return r.db.Model(&models.WorkflowDelegation{}).Where("id = ? AND revoked_at IS NULL", id).Update("revoked_at", at).Error
}

// ListDelegations liste les délégations (données ou reçues) d'un utilisateur, les plus récentes d'abord.
func (r *WorkflowRepository) ListDelegations(userID uint) ([]models.WorkflowDelegation, error) {
	var rows []models.WorkflowDelegation
	err := r.db.Preload("Delegator").Preload("Delegate").
		Where("delegator_id = ? OR delegate_id = ?", userID, userID).
		Order("start_at DESC").Find(&rows).Error
	return rows, err
}

// ActiveDelegators renvoie les personnes qui ont délégué leurs décisions à delegateID à l'instant now.
func (r *WorkflowRepository) ActiveDelegators(delegateID uint, now time.Time) ([]workflowrules.DelegatorRef, error) {
	var rows []models.WorkflowDelegation
	if err := r.db.Preload("Delegator").
		Where("delegate_id = ? AND revoked_at IS NULL AND start_at <= ? AND end_at >= ?", delegateID, now, now).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]workflowrules.DelegatorRef, 0, len(rows))
	for _, d := range rows {
		role := ""
		if d.Delegator != nil {
			role = d.Delegator.Role
		}
		out = append(out, workflowrules.DelegatorRef{UserID: d.DelegatorID, Role: role})
	}
	return out, nil
}

// ActiveDelegateIDs renvoie les personnes à qui l'une des personnes de delegatorIDs a délégué ses décisions.
func (r *WorkflowRepository) ActiveDelegateIDs(delegatorIDs []uint, now time.Time) ([]uint, error) {
	if len(delegatorIDs) == 0 {
		return nil, nil
	}
	var ids []uint
	err := r.db.Model(&models.WorkflowDelegation{}).
		Where("delegator_id IN ? AND revoked_at IS NULL AND start_at <= ? AND end_at >= ?", delegatorIDs, now, now).
		Distinct().Pluck("delegate_id", &ids).Error
	return ids, err
}

// HasActiveDelegation indique si delegatorID a déjà une délégation active vers delegateID.
func (r *WorkflowRepository) HasActiveDelegation(delegatorID, delegateID uint, now time.Time) (bool, error) {
	var n int64
	err := r.db.Model(&models.WorkflowDelegation{}).
		Where("delegator_id = ? AND delegate_id = ? AND revoked_at IS NULL AND end_at >= ?", delegatorID, delegateID, now).
		Count(&n).Error
	return n > 0, err
}
