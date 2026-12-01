package services

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/utils"

	"gorm.io/gorm"
)

const (
	passwordResetTTL = time.Hour
	// Délai minimal entre deux e-mails pour un même compte.
	passwordResetCooldown = 2 * time.Minute
	// MinPasswordLength : identique à la règle du changement de mot de passe.
	MinPasswordLength = 8
)

var (
	ErrEmailNotConfigured = errors.New("l'envoi d'e-mails n'est pas configuré : contactez votre administrateur")
	ErrResetTokenInvalid  = errors.New("ce lien est invalide ou expiré : refaites une demande")
)

type PasswordResetService struct {
	db       *gorm.DB
	users    repository.UserRepository
	email    *EmailService
	sessions *SessionService
}

func NewPasswordResetService(
	db *gorm.DB,
	users repository.UserRepository,
	email *EmailService,
	sessions *SessionService,
) *PasswordResetService {
	return &PasswordResetService{db: db, users: users, email: email, sessions: sessions}
}

func resetTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Request envoie un lien de réinitialisation. La réponse ne révèle pas si le compte existe :
// la recherche et l'envoi se font en arrière-plan.
func (s *PasswordResetService) Request(email string) error {
	if s.email == nil || !s.email.Enabled() {
		return ErrEmailNotConfigured
	}
	go func(address string) {
		if err := s.issue(address); err != nil {
			log.Printf("password reset: %v", err)
		}
	}(strings.TrimSpace(email))
	return nil
}

func (s *PasswordResetService) issue(email string) error {
	user, err := s.users.GetByEmail(email)
	if err != nil || !user.IsActive {
		return nil
	}
	now := time.Now()
	var recent int64
	if err := s.db.Model(&models.PasswordResetToken{}).
		Where("user_id = ? AND used_at IS NULL AND created_at > ?", user.ID, now.Add(-passwordResetCooldown)).
		Count(&recent).Error; err != nil {
		return err
	}
	if recent > 0 {
		return nil
	}
	token, err := generateToken(32)
	if err != nil {
		return err
	}
	// Un seul lien valable à la fois.
	if err := s.db.Where("user_id = ?", user.ID).Delete(&models.PasswordResetToken{}).Error; err != nil {
		return err
	}
	if err := s.db.Create(&models.PasswordResetToken{
		UserID: user.ID, TokenHash: resetTokenHash(token), ExpiresAt: now.Add(passwordResetTTL),
	}).Error; err != nil {
		return err
	}
	// Le jeton est placé dans le fragment : il n'apparaît pas dans les journaux du serveur.
	body := fmt.Sprintf(`Bonjour %s,

Une réinitialisation du mot de passe de votre compte ArchiFlow a été demandée.

Choisissez un nouveau mot de passe (lien valable 1 heure, utilisable une fois) :
%s

Si vous n'êtes pas à l'origine de cette demande, ignorez ce message : votre mot de passe reste inchangé.

— ArchiFlow`, user.FirstName, AppURL("/reinitialiser-mot-de-passe#token="+token))
	// Envoi direct : le lien ne doit pas rester dans la file de tâches.
	return s.email.Send(user.Email, "ArchiFlow — Réinitialisation de votre mot de passe", body)
}

// Reset applique le nouveau mot de passe, consomme le jeton et ferme les sessions ouvertes.
func (s *PasswordResetService) Reset(token, newPassword string) (*models.User, error) {
	if len([]rune(newPassword)) < MinPasswordLength {
		return nil, fmt.Errorf("le mot de passe doit contenir au moins %d caractères", MinPasswordLength)
	}
	if len(newPassword) > 72 {
		return nil, errors.New("le mot de passe est trop long (72 octets au maximum)")
	}
	hash, err := utils.HashPassword(newPassword)
	if err != nil {
		return nil, err
	}
	var user *models.User
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var row models.PasswordResetToken
		if err := tx.Where("token_hash = ?", resetTokenHash(strings.TrimSpace(token))).First(&row).Error; err != nil {
			return ErrResetTokenInvalid
		}
		now := time.Now()
		claim := tx.Model(&models.PasswordResetToken{}).
			Where("id = ? AND used_at IS NULL AND expires_at > ?", row.ID, now).
			Update("used_at", now)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return ErrResetTokenInvalid
		}
		var u models.User
		if err := tx.First(&u, row.UserID).Error; err != nil || !u.IsActive {
			return ErrResetTokenInvalid
		}
		if err := tx.Model(&models.User{}).Where("id = ?", u.ID).
			Updates(map[string]any{"password_hash": hash, "must_change_password": false}).Error; err != nil {
			return err
		}
		user = &u
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.sessions != nil {
		if err := s.sessions.InvalidateUser(user.ID); err != nil {
			return nil, err
		}
	}
	return user, nil
}
