package services

import (
	"errors"
	"fmt"
	"log"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/workflowrules"

	"gorm.io/gorm"
)

// WorkflowNotifier : ce dont le moteur a besoin pour prévenir les personnes (interface pour les tests).
type WorkflowNotifier interface {
	Send(userID uint, typ, title, message, link string) error
	SendMany(userIDs []uint, typ, title, message, link string)
}

// WorkflowService : cycle de vie d'un circuit de validation. Les règles pures vivent dans le
// paquet workflowrules ; ce service orchestre base de données, notifications et temps réel.
type WorkflowService struct {
	repo       *repository.WorkflowRepository
	docRepo    *repository.DocumentRepository
	collabRepo *repository.CollaborationRepository
	userRepo   repository.UserRepository
	notify     WorkflowNotifier
	workflowRT *WorkflowRealtime
	sealArchive func(docID uint)
	editGuard   func(docID, userID uint) error
}

// SetEditGuard branche le verrou d'édition collaborative (lancement d'un circuit refusé pendant l'édition).
func (s *WorkflowService) SetEditGuard(fn func(docID, userID uint) error) { s.editGuard = fn }

// SetArchiveSealer branche le scellement exécuté après l'archivage automatique d'un document.
func (s *WorkflowService) SetArchiveSealer(fn func(docID uint)) { s.sealArchive = fn }

func NewWorkflowService(
	repo *repository.WorkflowRepository,
	docRepo *repository.DocumentRepository,
	collabRepo *repository.CollaborationRepository,
	userRepo repository.UserRepository,
	notify *NotificationService,
	workflowRT *WorkflowRealtime,
) *WorkflowService {
	var n WorkflowNotifier
	if notify != nil {
		n = notify
	}
	return NewWorkflowServiceWithNotifier(repo, docRepo, collabRepo, userRepo, n, workflowRT)
}

// NewWorkflowServiceWithNotifier permet d'injecter un autre mécanisme de notification (tests).
func NewWorkflowServiceWithNotifier(
	repo *repository.WorkflowRepository,
	docRepo *repository.DocumentRepository,
	collabRepo *repository.CollaborationRepository,
	userRepo repository.UserRepository,
	notify WorkflowNotifier,
	workflowRT *WorkflowRealtime,
) *WorkflowService {
	return &WorkflowService{
		repo: repo, docRepo: docRepo, collabRepo: collabRepo, userRepo: userRepo, notify: notify, workflowRT: workflowRT,
	}
}

// effects : actions secondaires (notifications, temps réel) exécutées après validation de la transaction.
type effects []func()

func (e *effects) add(f func()) { *e = append(*e, f) }
func (e effects) run() {
	for _, f := range e {
		f()
	}
}

func (s *WorkflowService) pushWorkflowStats(userIDs ...uint) {
	if s.workflowRT != nil {
		s.workflowRT.PublishUsers(userIDs...)
	}
}

func (s *WorkflowService) ListWorkflows() ([]models.Workflow, error) {
	return s.repo.ListWorkflows()
}

func (s *WorkflowService) GetWorkflow(id uint) (*models.Workflow, error) {
	return s.repo.GetWorkflow(id)
}

// ---------------------------------------------------------------- démarrage et routage

// RouteForDocument détermine le circuit qui s'appliquera au document : règles automatiques selon la
// classification, sinon le circuit « Validation Document ».
func (s *WorkflowService) RouteForDocument(doc *models.Document) (*models.Workflow, error) {
	all, err := s.repo.ListActiveWorkflowsFull()
	if err != nil {
		return nil, err
	}
	if wf := workflowrules.ResolveWorkflow(all, doc); wf != nil {
		return wf, nil
	}
	return s.repo.FindWorkflowByName(models.WorkflowNameValidation)
}

// RoutePreview : circuit prévu pour un document du demandeur, avec les étapes qui s'appliqueront.
func (s *WorkflowService) RoutePreview(documentID, userID uint) (*models.Workflow, []uint, error) {
	doc, err := s.docRepo.FindByID(documentID)
	if err != nil {
		return nil, nil, errors.New("document not found")
	}
	if doc.OwnerID != userID {
		return nil, nil, errors.New("forbidden")
	}
	wf, err := s.RouteForDocument(doc)
	if err != nil {
		return nil, nil, err
	}
	var applicable []uint
	for i := range wf.Steps {
		if workflowrules.StepApplies(&wf.Steps[i], doc) {
			applicable = append(applicable, wf.Steps[i].ID)
		}
	}
	return wf, applicable, nil
}

// StartValidation lance la validation d'un document dans le circuit choisi automatiquement.
func (s *WorkflowService) StartValidation(documentID, initiatorID uint, comment string) (*models.WorkflowInstance, error) {
	doc, err := s.docRepo.FindByID(documentID)
	if err != nil {
		return nil, fmt.Errorf("document not found")
	}
	wf, err := s.RouteForDocument(doc)
	if err != nil {
		return nil, fmt.Errorf("validation workflow not seeded")
	}
	return s.StartInstance(wf.ID, documentID, initiatorID, comment)
}

func (s *WorkflowService) StartInstance(workflowID, documentID, initiatorID uint, comment string) (*models.WorkflowInstance, error) {
	doc, err := s.docRepo.FindByID(documentID)
	if err != nil {
		return nil, fmt.Errorf("document not found")
	}
	if doc.OwnerID != initiatorID {
		return nil, errors.New("only document owner can start workflow")
	}
	if s.editGuard != nil {
		if err := s.editGuard(documentID, initiatorID); err != nil {
			return nil, err
		}
	}
	if doc.Status == models.DocumentStatusValidation {
		return nil, errors.New("document already in validation")
	}
	if doc.Status == models.DocumentStatusRejected && !s.canRestartValidation(doc) {
		return nil, errors.New("importez une nouvelle version avant de relancer la validation")
	}
	if active, err := s.repo.ActiveInstanceForDocument(documentID); err == nil && active.ID != 0 {
		return nil, errors.New("une validation est déjà ouverte pour ce document")
	}

	wf, err := s.repo.GetWorkflow(workflowID)
	if err != nil {
		return nil, err
	}
	if !wf.IsActive {
		return nil, errors.New("workflow is inactive")
	}
	first, skipped := workflowrules.NextApplicableStep(wf.Steps, 0, doc)
	if first == nil {
		return nil, errors.New("aucune étape de ce circuit ne s'applique à ce document")
	}
	if err := s.checkRunnable(wf, doc, initiatorID); err != nil {
		return nil, err
	}

	now := time.Now()
	inst := &models.WorkflowInstance{
		WorkflowID:    wf.ID,
		DocumentID:    documentID,
		InitiatorID:   initiatorID,
		CurrentStepID: &first.ID,
		Status:        models.WorkflowInstanceInProgress,
		Comment:       comment,
		StartedAt:     now,
		StepStartedAt: &now,
		Round:         1,
	}
	var fx effects
	err = s.repo.Transaction(func(tr *repository.WorkflowRepository) error {
		if err := tr.CreateInstance(inst); err != nil {
			return err
		}
		if err := tr.UpdateDocumentStatus(documentID, models.DocumentStatusValidation); err != nil {
			return err
		}
		if err := s.record(tr, inst, models.WorkflowEventStarted, &initiatorID, nil,
			fmt.Sprintf("Circuit « %s » lancé", wf.Name)); err != nil {
			return err
		}
		for _, sk := range skipped {
			if err := s.recordSkipped(tr, inst, sk); err != nil {
				return err
			}
		}
		if err := s.record(tr, inst, models.WorkflowEventStepStarted, nil, &first.ID,
			fmt.Sprintf("Étape « %s »", first.Name)); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	full, err := s.repo.GetInstance(inst.ID)
	if err != nil {
		return nil, err
	}
	fx.add(func() {
		s.notifyApproversForStep(full, first, initiatorID)
		s.pushWorkflowStats(append(s.eligibleUserIDs(first, full), initiatorID)...)
	})
	fx.run()
	return full, nil
}

// RestartValidation relance validation apres correction (nouvelle version > version rejetee).
func (s *WorkflowService) RestartValidation(documentID, initiatorID uint, comment string) (*models.WorkflowInstance, error) {
	doc, err := s.docRepo.FindByID(documentID)
	if err != nil {
		return nil, fmt.Errorf("document not found")
	}
	if doc.OwnerID != initiatorID {
		return nil, errors.New("only document owner can restart validation")
	}
	if doc.Status != models.DocumentStatusDraft && doc.Status != models.DocumentStatusRejected {
		return nil, errors.New("document cannot restart validation in current status")
	}
	if !s.canRestartValidation(doc) {
		return nil, errors.New("importez une nouvelle version avant de relancer la validation")
	}
	if doc.Status == models.DocumentStatusRejected {
		if err := s.repo.UpdateDocumentStatus(documentID, models.DocumentStatusDraft); err != nil {
			log.Printf("workflow: reset document status draft: %v", err)
		}
	}
	return s.StartValidation(documentID, initiatorID, comment)
}

func (s *WorkflowService) canRestartValidation(doc *models.Document) bool {
	cur := doc.CurrentVersionNumber
	if cur <= 0 {
		cur = s.resolveCurrentVersionNumber(doc.ID)
	}
	if doc.RejectedAtVersion == nil {
		return doc.Status == models.DocumentStatusDraft
	}
	return cur > *doc.RejectedAtVersion
}

func (s *WorkflowService) resolveCurrentVersionNumber(docID uint) int {
	if s.collabRepo == nil {
		return 1
	}
	max, err := s.collabRepo.MaxVersionNumber(docID)
	if err != nil || max <= 0 {
		return 1
	}
	return max
}

// ValidationContext infos rejet / renvoi + possibilite de relancer.
type ValidationContext struct {
	Status               string     `json:"status"`
	CurrentVersionNumber int        `json:"current_version_number"`
	RejectedAtVersion    *int       `json:"rejected_at_version,omitempty"`
	CanRestartValidation bool       `json:"can_restart_validation"`
	RejectionComment     string     `json:"rejection_comment,omitempty"`
	RejectionDate        *time.Time `json:"rejection_date,omitempty"`
	RejectedByEmail      string     `json:"rejected_by_email,omitempty"`

	// Renvoi pour correction en cours : l'instance existe et attend une nouvelle version.
	ReturnedInstanceID *uint      `json:"returned_instance_id,omitempty"`
	ReturnComment      string     `json:"return_comment,omitempty"`
	ReturnedByEmail    string     `json:"returned_by_email,omitempty"`
	ReturnDate         *time.Time `json:"return_date,omitempty"`
	CanResubmit        bool       `json:"can_resubmit"`

	// Circuit ouvert sur le document, le cas échéant.
	ActiveInstanceID        *uint  `json:"active_instance_id,omitempty"`
	ActiveInstanceStatus    string `json:"active_instance_status,omitempty"`
	ActiveWorkflowName      string `json:"active_workflow_name,omitempty"`
	ActiveInstanceInitiator uint   `json:"active_instance_initiator_id,omitempty"`
}

func (s *WorkflowService) GetValidationContext(docID uint) (*ValidationContext, error) {
	doc, err := s.docRepo.FindByID(docID)
	if err != nil {
		return nil, err
	}
	cur := doc.CurrentVersionNumber
	if cur <= 0 {
		cur = s.resolveCurrentVersionNumber(docID)
	}
	ctx := &ValidationContext{
		Status:               doc.Status,
		CurrentVersionNumber: cur,
		RejectedAtVersion:    doc.RejectedAtVersion,
		CanRestartValidation: s.canRestartValidation(doc),
	}
	active, activeErr := s.repo.ActiveInstanceForDocument(docID)
	if activeErr == nil && active.ID != 0 {
		ctx.ActiveInstanceID = &active.ID
		ctx.ActiveInstanceStatus = active.Status
		ctx.ActiveInstanceInitiator = active.InitiatorID
		if wf, err := s.repo.GetWorkflow(active.WorkflowID); err == nil {
			ctx.ActiveWorkflowName = wf.Name
		}
	}
	if activeErr == nil && active.Status == models.WorkflowInstanceReturned {
		ctx.ReturnedInstanceID = &active.ID
		ctx.CanResubmit = active.ReturnedAtVersion != nil && cur > *active.ReturnedAtVersion
		if appr, err := s.repo.LastApprovalWithDecision(active.ID, models.ApprovalDecisionReturn); err == nil {
			ctx.ReturnComment = appr.Comment
			ctx.ReturnDate = &appr.DecidedAt
			if u, err := s.userRepo.GetByID(appr.ApproverID); err == nil {
				ctx.ReturnedByEmail = u.Email
			}
		}
	}
	if doc.Status != models.DocumentStatusRejected && doc.RejectedAtVersion == nil {
		return ctx, nil
	}
	inst, err := s.repo.LastRejectedInstance(docID)
	if err != nil {
		return ctx, nil
	}
	if appr, err := s.repo.LastRejectApproval(inst.ID); err == nil {
		ctx.RejectionComment = appr.Comment
		ctx.RejectionDate = &appr.DecidedAt
		if u, err := s.userRepo.GetByID(appr.ApproverID); err == nil {
			ctx.RejectedByEmail = u.Email
		}
	}
	return ctx, nil
}

// ---------------------------------------------------------------- listes

// PendingItem : une validation en attente de l'utilisateur, avec son contexte d'action.
type PendingItem struct {
	Instance   models.WorkflowInstance
	OnBehalfOf *uint  // renseigné si l'utilisateur agit comme délégué
	Consulted  string // mode de consultation déjà enregistré (« preview », « download » ou vide)
	DueAt      *time.Time
	Overdue    bool
}

func (s *WorkflowService) PendingApprovalItems(userID uint, role string) ([]PendingItem, error) {
	rows, err := s.repo.ListPendingCandidates(userID)
	if err != nil {
		return nil, err
	}
	actx, err := s.approverContext(userID, role)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]PendingItem, 0, len(rows))
	for i := range rows {
		inst := rows[i]
		if inst.CurrentStepID == nil || inst.CurrentStep == nil {
			continue
		}
		ok, onBehalf := actx.CanApprove(inst.CurrentStep, inst.EscalatedAt != nil)
		if !ok {
			continue
		}
		if inst.Workflow != nil && inst.Workflow.EnforceSeparation {
			prior, _ := s.repo.ListDecisionActors(inst.ID, inst.Round)
			actors := []uint{userID}
			if onBehalf != nil {
				actors = append(actors, *onBehalf)
			}
			if workflowrules.CheckSeparation(true, inst.InitiatorID, *inst.CurrentStepID, actors, prior) != nil {
				continue
			}
		}
		kind, _ := s.repo.ConsultationKind(inst.ID, userID, inst.Round)
		out = append(out, PendingItem{
			Instance:   inst,
			OnBehalfOf: onBehalf,
			Consulted:  kind,
			DueAt:      workflowrules.StepDueAt(inst.CurrentStep, &inst),
			Overdue:    workflowrules.IsOverdue(inst.CurrentStep, &inst, now),
		})
	}
	return out, nil
}

func (s *WorkflowService) PendingApprovals(userID uint, role string) ([]models.WorkflowInstance, error) {
	items, err := s.PendingApprovalItems(userID, role)
	if err != nil {
		return nil, err
	}
	out := make([]models.WorkflowInstance, 0, len(items))
	for _, it := range items {
		out = append(out, it.Instance)
	}
	return out, nil
}

func (s *WorkflowService) PendingApprovalsCount(userID uint, role string) (int64, error) {
	rows, err := s.PendingApprovals(userID, role)
	if err != nil {
		return 0, err
	}
	return int64(len(rows)), nil
}

// openStatuses : une validation « en cours » du point de vue du demandeur inclut les renvois à corriger.
var openStatuses = []string{models.WorkflowInstanceInProgress, models.WorkflowInstanceReturned}

func (s *WorkflowService) MyInProgress(initiatorID uint) ([]models.WorkflowInstance, error) {
	return s.repo.ListInstancesByStatuses(openStatuses, &initiatorID, 100)
}

func (s *WorkflowService) MyInProgressCount(initiatorID uint) (int64, error) {
	return s.repo.CountInstancesByStatuses(openStatuses, &initiatorID)
}

func (s *WorkflowService) Completed(userID uint, orgWide bool, statusFilter string) ([]models.WorkflowInstance, error) {
	statuses := []string{
		models.WorkflowInstanceApproved,
		models.WorkflowInstanceRejected,
		models.WorkflowInstanceCancelled,
	}
	if statusFilter != "" {
		statuses = []string{statusFilter}
	}
	if orgWide {
		return s.repo.ListCompletedInstances(nil, statuses, 100)
	}
	return s.repo.ListCompletedInstancesForParticipant(userID, statuses, 100)
}

func (s *WorkflowService) MyDecisions(approverID uint) ([]models.WorkflowInstance, error) {
	return s.repo.ListInstancesByApprover(approverID, 100)
}

func (s *WorkflowService) InitiatorEmail(userID uint) (string, error) {
	if s.userRepo == nil || userID == 0 {
		return "", errors.New("no user")
	}
	u, err := s.userRepo.GetByID(userID)
	if err != nil || u == nil {
		return "", err
	}
	return u.Email, nil
}

func (s *WorkflowService) GetInstance(id uint) (*models.WorkflowInstance, error) {
	return s.repo.GetInstance(id)
}

func (s *WorkflowService) docTitle(docID uint) string {
	doc, err := s.docRepo.FindByID(docID)
	if err != nil || doc.Title == "" {
		return fmt.Sprintf("document #%d", docID)
	}
	return doc.Title
}

// isNotFound : erreur « enregistrement absent ».
func isNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
