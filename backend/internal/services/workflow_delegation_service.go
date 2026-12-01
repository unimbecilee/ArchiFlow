package services

import (
	"errors"
	"fmt"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
)

// DelegationService gère les délégations de décisions pendant une absence. Le délégué décide à la
// place du délégant, sur les seules étapes où celui-ci est approbateur ; la décision est tracée
// « par délégation » et la séparation des tâches s'applique aux deux personnes.
type WorkflowDelegationService struct {
	repo     *repository.WorkflowRepository
	userRepo repository.UserRepository
	notify   WorkflowNotifier
	rt       *WorkflowRealtime
}

func NewWorkflowDelegationService(repo *repository.WorkflowRepository, userRepo repository.UserRepository, notify *NotificationService, rt *WorkflowRealtime) *WorkflowDelegationService {
	var n WorkflowNotifier
	if notify != nil {
		n = notify
	}
	return NewWorkflowDelegationServiceWithNotifier(repo, userRepo, n, rt)
}

// NewWorkflowDelegationServiceWithNotifier permet d'injecter un autre mécanisme de notification (tests).
func NewWorkflowDelegationServiceWithNotifier(repo *repository.WorkflowRepository, userRepo repository.UserRepository, notify WorkflowNotifier, rt *WorkflowRealtime) *WorkflowDelegationService {
	return &WorkflowDelegationService{repo: repo, userRepo: userRepo, notify: notify, rt: rt}
}

const maxDelegationDays = 90

// Create enregistre une délégation du délégant vers un délégué.
func (s *WorkflowDelegationService) Create(delegatorID uint, delegatorRole string, delegateID uint, start, end time.Time, reason string) (*models.WorkflowDelegation, error) {
	if !models.CapabilitiesForRole(delegatorRole).ApproveWorkflows {
		return nil, errors.New("seuls les approbateurs peuvent déléguer leurs décisions")
	}
	if delegateID == 0 || delegateID == delegatorID {
		return nil, errors.New("choisissez une autre personne comme délégué")
	}
	delegate, err := s.userRepo.GetByID(delegateID)
	if err != nil || delegate == nil || !delegate.IsActive {
		return nil, errors.New("délégué introuvable ou inactif")
	}
	now := time.Now()
	if start.IsZero() {
		start = now
	}
	if !end.After(start) {
		return nil, errors.New("la fin de la délégation doit suivre son début")
	}
	if end.Before(now) {
		return nil, errors.New("la fin de la délégation est déjà passée")
	}
	if end.Sub(start) > maxDelegationDays*24*time.Hour {
		return nil, fmt.Errorf("une délégation ne peut pas dépasser %d jours", maxDelegationDays)
	}
	// Pas de boucle : le délégué ne doit pas déjà déléguer au délégant.
	if loop, _ := s.repo.HasActiveDelegation(delegateID, delegatorID, now); loop {
		return nil, errors.New("cette personne vous a déjà délégué ses décisions")
	}
	if dup, _ := s.repo.HasActiveDelegation(delegatorID, delegateID, now); dup {
		return nil, errors.New("une délégation vers cette personne est déjà active")
	}
	d := &models.WorkflowDelegation{DelegatorID: delegatorID, DelegateID: delegateID, StartAt: start, EndAt: end, Reason: reason}
	if err := s.repo.CreateDelegation(d); err != nil {
		return nil, err
	}
	if s.notify != nil {
		name := delegatorID
		if u, err := s.userRepo.GetByID(delegatorID); err == nil {
			_ = name
			_ = s.notify.Send(delegateID, NotifTypeWorkflowDelegated, "Délégation reçue",
				fmt.Sprintf("%s vous délègue ses validations du %s au %s.", u.Email, start.Format("02/01/2006"), end.Format("02/01/2006")),
				"/workflows/delegations")
		}
	}
	if s.rt != nil {
		s.rt.PublishUsers(delegateID)
	}
	return d, nil
}

// Revoke met fin à une délégation (par le délégant ou un administrateur).
func (s *WorkflowDelegationService) Revoke(id, userID uint, isAdmin bool) error {
	d, err := s.repo.GetDelegation(id)
	if err != nil {
		return err
	}
	if d.DelegatorID != userID && !isAdmin {
		return errors.New("forbidden")
	}
	if d.RevokedAt != nil {
		return errors.New("délégation déjà révoquée")
	}
	if err := s.repo.RevokeDelegation(id, time.Now()); err != nil {
		return err
	}
	if s.rt != nil {
		s.rt.PublishUsers(d.DelegateID, d.DelegatorID)
	}
	return nil
}

// ListForUser : délégations données et reçues.
func (s *WorkflowDelegationService) ListForUser(userID uint) ([]models.WorkflowDelegation, error) {
	return s.repo.ListDelegations(userID)
}

// ListCandidates : personnes actives pouvant recevoir une délégation (soi-même exclu).
func (s *WorkflowDelegationService) ListCandidates(userID uint) ([]models.User, error) {
	all, err := s.userRepo.ListAll(1000, 0)
	if err != nil {
		return nil, err
	}
	out := make([]models.User, 0, len(all))
	for _, u := range all {
		if u.IsActive && u.ID != userID {
			out = append(out, u)
		}
	}
	return out, nil
}
