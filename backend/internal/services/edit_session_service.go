package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EditSessionTTL : sans signe de vie pendant ce délai, une personne est considérée partie.
const EditSessionTTL = 90 * time.Second

// editSessionGrace : durée pendant laquelle une session vide garde sa version (sauvegarde de fermeture).
const editSessionGrace = 2 * time.Minute

// ActiveEditor personne qui a l'éditeur ouvert.
type ActiveEditor struct {
	UserID uint      `json:"user_id"`
	Name   string    `json:"name"`
	Since  time.Time `json:"since"`
}

// EditLockError : le document est en cours d'édition par d'autres personnes.
type EditLockError struct{ Editors []ActiveEditor }

func (e *EditLockError) Error() string {
	names := make([]string, 0, len(e.Editors))
	for _, a := range e.Editors {
		names = append(names, a.Name)
	}
	return fmt.Sprintf("Document en cours d'édition par %s. Il sera de nouveau accessible à la fin de l'édition.", strings.Join(names, ", "))
}

// IsEditLock extrait l'erreur de verrou d'édition.
func IsEditLock(err error) (*EditLockError, bool) {
	var le *EditLockError
	if errors.As(err, &le) {
		return le, true
	}
	return nil, false
}

// EditSessionService suit l'édition collaborative : qui édite, et quand elle est terminée.
type EditSessionService struct {
	db    *gorm.DB
	users repository.UserRepository
	ttl   time.Duration
}

func NewEditSessionService(db *gorm.DB, users repository.UserRepository) *EditSessionService {
	return &EditSessionService{db: db, users: users, ttl: EditSessionTTL}
}

// Join déclare que la personne ouvre l'éditeur (ou rafraîchit sa présence).
func (s *EditSessionService) Join(ctx context.Context, docID, userID uint) error {
	now := time.Now()
	tx := s.db.WithContext(ctx)
	_, _ = s.Active(ctx, docID) // referme une session périmée avant d'en rouvrir une
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&models.DocumentEditSession{DocumentID: docID, StartedAt: now, LastActivityAt: now}).Error; err != nil {
		return err
	}
	tx.Model(&models.DocumentEditSession{}).Where("document_id = ?", docID).Update("last_activity_at", now)
	p := models.DocumentEditParticipant{DocumentID: docID, UserID: userID, JoinedAt: now, LastSeenAt: now}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "document_id"}, {Name: "user_id"}},
		DoUpdates: clause.Assignments(map[string]any{"last_seen_at": now}),
	}).Create(&p).Error
}

// Touch rafraîchit la présence d'une personne déjà dans la session (sans en créer).
func (s *EditSessionService) Touch(ctx context.Context, docID, userID uint) {
	s.db.WithContext(ctx).Model(&models.DocumentEditParticipant{}).
		Where("document_id = ? AND user_id = ?", docID, userID).Update("last_seen_at", time.Now())
	s.markActivity(ctx, docID)
}

func (s *EditSessionService) markActivity(ctx context.Context, docID uint) {
	s.db.WithContext(ctx).Model(&models.DocumentEditSession{}).
		Where("document_id = ?", docID).Update("last_activity_at", time.Now())
}

// Leave retire la personne ; la session se termine quand plus personne n'édite.
func (s *EditSessionService) Leave(ctx context.Context, docID, userID uint) {
	s.db.WithContext(ctx).Where("document_id = ? AND user_id = ?", docID, userID).
		Delete(&models.DocumentEditParticipant{})
	s.markActivity(ctx, docID) // la session reste ouverte pendant le délai de grâce
}

// Active renvoie les personnes en train d'éditer ; nettoie les absents et referme une session vide.
func (s *EditSessionService) Active(ctx context.Context, docID uint) ([]ActiveEditor, error) {
	tx := s.db.WithContext(ctx)
	cutoff := time.Now().Add(-s.ttl)
	tx.Where("document_id = ? AND last_seen_at < ?", docID, cutoff).Delete(&models.DocumentEditParticipant{})
	var rows []models.DocumentEditParticipant
	if err := tx.Where("document_id = ?", docID).Order("joined_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		tx.Where("document_id = ? AND last_activity_at < ?", docID, time.Now().Add(-editSessionGrace)).
			Delete(&models.DocumentEditSession{})
		return nil, nil
	}
	out := make([]ActiveEditor, 0, len(rows))
	for _, r := range rows {
		name := fmt.Sprintf("utilisateur %d", r.UserID)
		if u, err := s.users.GetByID(r.UserID); err == nil && u != nil {
			if n := strings.TrimSpace(u.FullName()); n != "" {
				name = n
			} else {
				name = u.Email
			}
		}
		out = append(out, ActiveEditor{UserID: r.UserID, Name: name, Since: r.JoinedAt})
	}
	return out, nil
}

// Check renvoie un *EditLockError si le document est en cours d'édition par d'autres que userID
// (userID = 0 : visiteur externe, jamais participant).
func (s *EditSessionService) Check(ctx context.Context, docID, userID uint) error {
	if s == nil {
		return nil
	}
	editors, err := s.Active(ctx, docID)
	if err != nil || len(editors) == 0 {
		return nil // en cas d'erreur de base on ne bloque pas : l'accès normal prévaut
	}
	for _, e := range editors {
		if e.UserID == userID {
			return nil
		}
	}
	return &EditLockError{Editors: editors}
}

// SessionVersionID version déjà créée par la session en cours (nil si aucune).
func (s *EditSessionService) SessionVersionID(ctx context.Context, docID uint) *uint {
	var sess models.DocumentEditSession
	if err := s.db.WithContext(ctx).Where("document_id = ?", docID).First(&sess).Error; err != nil {
		return nil
	}
	return sess.VersionID
}

func (s *EditSessionService) SetSessionVersion(ctx context.Context, docID, versionID uint) {
	s.db.WithContext(ctx).Model(&models.DocumentEditSession{}).
		Where("document_id = ?", docID).Update("version_id", versionID)
}
