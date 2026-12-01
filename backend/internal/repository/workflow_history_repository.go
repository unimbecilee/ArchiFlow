package repository

import (
	"time"

	"archiflow/backend/internal/models"
)

// HistoryQuery sélectionne les instances (et donc les événements) à reconstituer.
type HistoryQuery struct {
	// All : voit toute l'organisation (administrateur, archiviste). Sinon, seules les instances
	// où UserID est demandeur, propriétaire du document, approbateur ou acteur.
	All    bool
	UserID uint

	DocumentID uint
	InstanceID uint
	WorkflowID uint
	ActorID    uint
	Status     string // statut de l'instance
	From, To   *time.Time

	MaxInstances int
}

// HistoryRaw données brutes d'un historique, avant mise en forme.
type HistoryRaw struct {
	Instances     []models.WorkflowInstance
	Events        []models.WorkflowEvent
	Approvals     []models.WorkflowApproval
	Consultations []models.WorkflowConsultation
	StepNames     map[uint]string
	Users         map[uint]models.User
}

func (r *WorkflowRepository) HistoryData(q HistoryQuery) (*HistoryRaw, error) {
	if q.MaxInstances <= 0 || q.MaxInstances > 2000 {
		q.MaxInstances = 500
	}
	iq := r.db.Model(&models.WorkflowInstance{}).
		Preload("Workflow").Preload("Document")
	if q.InstanceID != 0 {
		iq = iq.Where("workflow_instances.id = ?", q.InstanceID)
	}
	if q.DocumentID != 0 {
		iq = iq.Where("workflow_instances.document_id = ?", q.DocumentID)
	}
	if q.WorkflowID != 0 {
		iq = iq.Where("workflow_instances.workflow_id = ?", q.WorkflowID)
	}
	if q.Status != "" {
		iq = iq.Where("workflow_instances.status = ?", q.Status)
	}
	if q.To != nil {
		iq = iq.Where("workflow_instances.started_at <= ?", *q.To)
	}
	if q.From != nil {
		iq = iq.Where("COALESCE(workflow_instances.finished_at, now()) >= ?", *q.From)
	}
	if !q.All {
		iq = iq.Where(`workflow_instances.initiator_id = ?
			OR workflow_instances.document_id IN (SELECT id FROM documents WHERE owner_id = ?)
			OR EXISTS (SELECT 1 FROM workflow_approvals wa WHERE wa.instance_id = workflow_instances.id AND (wa.approver_id = ? OR wa.on_behalf_of_id = ?))
			OR EXISTS (SELECT 1 FROM workflow_events we WHERE we.instance_id = workflow_instances.id AND we.actor_id = ?)`,
			q.UserID, q.UserID, q.UserID, q.UserID, q.UserID)
	}
	var insts []models.WorkflowInstance
	if err := iq.Order("workflow_instances.started_at DESC").Limit(q.MaxInstances).Find(&insts).Error; err != nil {
		return nil, err
	}
	out := &HistoryRaw{Instances: insts, StepNames: map[uint]string{}, Users: map[uint]models.User{}}
	if len(insts) == 0 {
		return out, nil
	}
	ids := make([]uint, 0, len(insts))
	wfIDs := make([]uint, 0, len(insts))
	for _, i := range insts {
		ids = append(ids, i.ID)
		wfIDs = append(wfIDs, i.WorkflowID)
	}

	eq := r.db.Where("instance_id IN ?", ids)
	aq := r.db.Where("instance_id IN ?", ids)
	cq := r.db.Where("instance_id IN ?", ids)
	if q.ActorID != 0 {
		eq = eq.Where("actor_id = ?", q.ActorID)
		aq = aq.Where("approver_id = ? OR on_behalf_of_id = ?", q.ActorID, q.ActorID)
		cq = cq.Where("user_id = ?", q.ActorID)
	}
	if q.From != nil {
		eq = eq.Where("created_at >= ?", *q.From)
		aq = aq.Where("decided_at >= ?", *q.From)
		cq = cq.Where("consulted_at >= ?", *q.From)
	}
	if q.To != nil {
		eq = eq.Where("created_at <= ?", *q.To)
		aq = aq.Where("decided_at <= ?", *q.To)
		cq = cq.Where("consulted_at <= ?", *q.To)
	}
	if err := eq.Order("created_at ASC, id ASC").Find(&out.Events).Error; err != nil {
		return nil, err
	}
	if err := aq.Order("decided_at ASC, id ASC").Find(&out.Approvals).Error; err != nil {
		return nil, err
	}
	if err := cq.Order("consulted_at ASC, id ASC").Find(&out.Consultations).Error; err != nil {
		return nil, err
	}

	// Noms d'étapes (de tous les circuits concernés) et personnes citées.
	var steps []models.WorkflowStep
	if err := r.db.Select("id", "name").Where("workflow_id IN ?", wfIDs).Find(&steps).Error; err == nil {
		for _, s := range steps {
			out.StepNames[s.ID] = s.Name
		}
	}
	uidSet := map[uint]struct{}{}
	for _, i := range insts {
		uidSet[i.InitiatorID] = struct{}{}
	}
	for _, e := range out.Events {
		if e.ActorID != nil {
			uidSet[*e.ActorID] = struct{}{}
		}
	}
	for _, a := range out.Approvals {
		uidSet[a.ApproverID] = struct{}{}
		if a.OnBehalfOfID != nil {
			uidSet[*a.OnBehalfOfID] = struct{}{}
		}
	}
	for _, c := range out.Consultations {
		uidSet[c.UserID] = struct{}{}
	}
	if len(uidSet) > 0 {
		uids := make([]uint, 0, len(uidSet))
		for id := range uidSet {
			uids = append(uids, id)
		}
		var users []models.User
		if err := r.db.Select("id", "email", "first_name", "last_name", "role").Where("id IN ?", uids).Find(&users).Error; err == nil {
			for _, u := range users {
				out.Users[u.ID] = u
			}
		}
	}
	return out, nil
}
