package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"archiflow/backend/internal/config"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/utils"

	"gorm.io/gorm"
)

var (
	ErrSignatureAuth      = errors.New("mot de passe ou code incorrect")
	ErrSignatureMFA       = errors.New("code de double authentification requis")
	ErrSignatureDocState  = errors.New("ce document ne peut pas être signé dans son état actuel")
	ErrSignatureDuplicate = errors.New("vous avez déjà signé cette version")
	ErrSignatureMeaning   = errors.New("indiquez la portée de la signature (3 à 255 caractères)")
)

// ObjectHasher calcule l'empreinte SHA-256 d'un objet stocké (injectable pour les tests).
type ObjectHasher func(ctx context.Context, bucket, object string) (sha string, size int64, err error)

func minioObjectHasher(ctx context.Context, bucket, object string) (string, int64, error) {
	obj, err := config.GetObjectStream(ctx, bucket, object)
	if err != nil {
		return "", 0, err
	}
	defer obj.Close()
	h := sha256.New()
	n, err := io.Copy(h, obj)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// SignatureService signature électronique et scellement des documents.
type SignatureService struct {
	db     *gorm.DB
	docs   *repository.DocumentRepository
	users  repository.UserRepository
	mfa    *MFAService
	hasher ObjectHasher
}

func NewSignatureService(db *gorm.DB, docs *repository.DocumentRepository, users repository.UserRepository, mfa *MFAService) *SignatureService {
	return &SignatureService{db: db, docs: docs, users: users, mfa: mfa, hasher: minioObjectHasher}
}

func signatureKey() []byte {
	key := []byte(os.Getenv("JWT_SECRET"))
	if len(key) == 0 {
		key = mfaFallbackKey
	}
	return key
}

// sealSignature calcule le sceau HMAC d'une signature (champs canoniques, séparateur 0x1f).
func sealSignature(s *models.DocumentSignature) string {
	var signer string
	if s.SignerID != nil {
		signer = strconv.FormatUint(uint64(*s.SignerID), 10)
	}
	parts := []string{
		"signature", "1",
		strconv.FormatUint(uint64(s.DocumentID), 10),
		strconv.Itoa(s.VersionNumber),
		s.Kind, signer, s.SignerEmail, s.Meaning,
		s.ContentSHA256, strconv.FormatInt(s.ContentSize, 10),
		strconv.FormatInt(s.SignedAt.UnixNano(), 10),
	}
	mac := hmac.New(sha256.New, signatureKey())
	mac.Write([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(mac.Sum(nil))
}

type SignInput struct {
	DocumentID uint
	UserID     uint
	Password   string
	MFACode    string
	Meaning    string
	IP         string
}

// Sign appose la signature de l'utilisateur sur la version courante du document, après
// ré-authentification (mot de passe, et code TOTP si la double authentification est active).
func (s *SignatureService) Sign(ctx context.Context, in SignInput) (*models.DocumentSignature, error) {
	meaning := strings.TrimSpace(in.Meaning)
	if len([]rune(meaning)) < 3 || len([]rune(meaning)) > 255 {
		return nil, ErrSignatureMeaning
	}
	user, err := s.users.GetByID(in.UserID)
	if err != nil || user == nil {
		return nil, ErrSignatureAuth
	}
	if !utils.VerifyPassword(in.Password, user.PasswordHash) {
		return nil, ErrSignatureAuth
	}
	method := "password"
	if user.MFAEnabled {
		if strings.TrimSpace(in.MFACode) == "" {
			return nil, ErrSignatureMFA
		}
		if !s.mfa.ValidateCode(user.MFASecret, strings.TrimSpace(in.MFACode)) {
			return nil, ErrSignatureAuth
		}
		method = "password+mfa"
	}
	doc, err := s.docs.FindByID(in.DocumentID)
	if err != nil {
		return nil, err
	}
	if doc.ScanStatus == models.ScanStatusInfected || doc.ScanStatus == models.ScanStatusPending {
		return nil, ErrSignatureDocState
	}
	sha, size, err := s.hasher(ctx, doc.MinioBucket, doc.MinioObjectName)
	if err != nil {
		return nil, fmt.Errorf("lecture du fichier impossible : %w", err)
	}
	var dup int64
	s.db.WithContext(ctx).Model(&models.DocumentSignature{}).
		Where("document_id = ? AND signer_id = ? AND content_sha256 = ? AND kind = ?",
			doc.ID, user.ID, sha, models.SignatureKindSignature).Count(&dup)
	if dup > 0 {
		return nil, ErrSignatureDuplicate
	}
	uid := user.ID
	sig := &models.DocumentSignature{
		DocumentID: doc.ID, VersionNumber: doc.CurrentVersionNumber, Kind: models.SignatureKindSignature,
		SignerID: &uid, SignerName: strings.TrimSpace(user.FullName()), SignerEmail: user.Email,
		Meaning: meaning, ContentSHA256: sha, ContentSize: size, Method: method, IP: in.IP,
		SignedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
	sig.Seal = sealSignature(sig)
	if err := s.db.WithContext(ctx).Create(sig).Error; err != nil {
		return nil, err
	}
	return sig, nil
}

// SealDocument appose le sceau système (archivage). Silencieux si le fichier est illisible : le
// statut « archivé » ne doit jamais dépendre du stockage.
func (s *SignatureService) SealDocument(ctx context.Context, docID uint) error {
	var doc models.Document
	if err := s.db.WithContext(ctx).First(&doc, docID).Error; err != nil {
		return err
	}
	sha, size, err := s.hasher(ctx, doc.MinioBucket, doc.MinioObjectName)
	if err != nil {
		return err
	}
	sig := &models.DocumentSignature{
		DocumentID: doc.ID, VersionNumber: doc.CurrentVersionNumber, Kind: models.SignatureKindSeal,
		SignerName: "ArchiFlow", Meaning: "Scellement à l'archivage",
		ContentSHA256: sha, ContentSize: size, Method: "system",
		SignedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
	sig.Seal = sealSignature(sig)
	return s.db.WithContext(ctx).Create(sig).Error
}

func (s *SignatureService) List(ctx context.Context, docID uint) ([]models.DocumentSignature, error) {
	var rows []models.DocumentSignature
	err := s.db.WithContext(ctx).Where("document_id = ?", docID).Order("signed_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

// SignatureCheck résultat de contrôle d'une signature.
type SignatureCheck struct {
	models.DocumentSignature
	SealValid   bool `json:"seal_valid"`   // la ligne n'a pas été altérée
	ContentOK   bool `json:"content_ok"`   // le fichier actuel a toujours cette empreinte
	CurrentFile bool `json:"current_file"` // la signature porte sur la version courante
}

type VerifyReport struct {
	DocumentID    uint             `json:"document_id"`
	CurrentSHA256 string           `json:"current_sha256"`
	CheckedAt     time.Time        `json:"checked_at"`
	Signatures    []SignatureCheck `json:"signatures"`
	AllValid      bool             `json:"all_valid"`
}

// Verify recalcule l'empreinte du fichier stocké et contrôle chaque sceau.
func (s *SignatureService) Verify(ctx context.Context, docID uint) (*VerifyReport, error) {
	doc, err := s.docs.FindByID(docID)
	if err != nil {
		return nil, err
	}
	rows, err := s.List(ctx, docID)
	if err != nil {
		return nil, err
	}
	rep := &VerifyReport{DocumentID: docID, CheckedAt: time.Now().UTC(), AllValid: true}
	if len(rows) == 0 {
		return rep, nil
	}
	sha, _, err := s.hasher(ctx, doc.MinioBucket, doc.MinioObjectName)
	if err != nil {
		return nil, fmt.Errorf("lecture du fichier impossible : %w", err)
	}
	rep.CurrentSHA256 = sha
	for i := range rows {
		r := rows[i]
		c := SignatureCheck{DocumentSignature: r}
		c.SealValid = hmac.Equal([]byte(sealSignature(&rows[i])), []byte(r.Seal))
		c.ContentOK = r.ContentSHA256 == sha
		c.CurrentFile = r.VersionNumber == doc.CurrentVersionNumber
		// Une signature sur une version antérieure reste valable : seul son sceau compte.
		if !c.SealValid || (c.CurrentFile && !c.ContentOK) {
			rep.AllValid = false
		}
		rep.Signatures = append(rep.Signatures, c)
	}
	return rep, nil
}

// WithHasher remplace le lecteur d'empreinte (tests).
func (s *SignatureService) WithHasher(h ObjectHasher) *SignatureService {
	s.hasher = h
	return s
}
