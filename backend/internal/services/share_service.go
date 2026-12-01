package services

import (
	"archiflow/backend/internal/config"
	"archiflow/backend/internal/jobqueue"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"

	"github.com/minio/minio-go/v7"
	"golang.org/x/crypto/bcrypt"
)

type ShareService struct {
	notifier    *NotificationService
	repo        *repository.ShareRepository
	minioClient *minio.Client
	bucket      string
	editGuard   func(ctx context.Context, docID, userID uint) error
}

// SetEditGuard branche le verrou d'édition collaborative (visiteur externe : userID = 0).
func (s *ShareService) SetEditGuard(fn func(ctx context.Context, docID, userID uint) error) { s.editGuard = fn }

func (s *ShareService) checkEdit(ctx context.Context, docID, userID uint) error {
	if s.editGuard == nil {
		return nil
	}
	return s.editGuard(ctx, docID, userID)
}

func NewShareService(repo *repository.ShareRepository, minioClient *minio.Client, bucket string) *ShareService {
	return &ShareService{repo: repo, minioClient: minioClient, bucket: bucket}
}

// SetNotifier prévient le demandeur lorsqu'un fichier est déposé.
func (s *ShareService) SetNotifier(n *NotificationService) { s.notifier = n }

func (s *ShareService) CreateShare(ctx context.Context, ownerID, documentID uint, req CreateShareRequest) (*models.ExternalShare, error) {
	doc, err := s.repo.GetDocumentByID(ctx, documentID)
	if err != nil {
		return nil, errors.New("document not found")
	}
	if doc.OwnerID != ownerID {
		return nil, errors.New("seul le propriétaire peut créer un lien externe")
	}
	if err := s.checkEdit(ctx, documentID, ownerID); err != nil {
		return nil, err
	}
	if !externallyShareable(doc) {
		return nil, errors.New("un document confidentiel, supprimé ou infecté ne peut pas être partagé par lien public")
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now()) {
		return nil, errors.New("la date d'expiration doit être dans le futur")
	}
	if req.MaxDownloads < 0 {
		return nil, errors.New("nombre de téléchargements invalide")
	}
	token, err := generateToken(32)
	if err != nil {
		return nil, err
	}
	var passwordHash string
	if req.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		passwordHash = string(hash)
	}
	perms, err := validateSharePermissions(req.Permissions)
	if err != nil {
		return nil, err
	}
	watermarkText := req.WatermarkText
	if watermarkText == "" {
		watermarkText = "{{email}} - {{timestamp}}"
	}
	share := &models.ExternalShare{
		DocumentID:       documentID,
		OwnerID:          ownerID,
		Token:            token,
		PasswordHash:     passwordHash,
		ExpiresAt:        req.ExpiresAt,
		MaxDownloads:     req.MaxDownloads,
		Permissions:      marshalPermissions(perms),
		WatermarkEnabled: req.WatermarkEnabled,
		WatermarkText:    watermarkText,
		IsActive:         true,
	}
	if err := s.repo.CreateExternalShare(ctx, share); err != nil {
		return nil, err
	}
	return share, nil
}

func (s *ShareService) GetShareByToken(ctx context.Context, token string) (*models.ExternalShare, error) {
	share, err := s.repo.GetExternalShareByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if !share.IsActive {
		return nil, errors.New("share inactive")
	}
	if share.ExpiresAt != nil && share.ExpiresAt.Before(time.Now()) {
		return nil, errors.New("share expired")
	}
	return share, nil
}

func (s *ShareService) ValidatePassword(share *models.ExternalShare, password string) bool {
	if share.PasswordHash == "" {
		return true
	}
	return bcrypt.CompareHashAndPassword([]byte(share.PasswordHash), []byte(password)) == nil
}

func (s *ShareService) AccessShare(ctx context.Context, token, password, ip, userAgent string) (*models.ExternalShare, error) {
	share, err := s.GetShareByToken(ctx, token)
	if err != nil {
		s.logAccess(ctx, 0, ip, userAgent, "access", false, err.Error())
		return nil, err
	}
	if !s.ValidatePassword(share, password) {
		s.logAccess(ctx, share.ID, ip, userAgent, "access", false, "invalid password")
		return nil, errors.New("invalid password")
	}
	if share.MaxDownloads > 0 && share.DownloadCount >= share.MaxDownloads {
		s.logAccess(ctx, share.ID, ip, userAgent, "access", false, "max downloads reached")
		return nil, errors.New("max downloads reached")
	}
	// Un lien ne survit pas à la suppression du document ni à sa mise en quarantaine.
	if doc, err := s.repo.GetDocumentByID(ctx, share.DocumentID); err != nil || doc.IsDeleted ||
		doc.ScanStatus == models.ScanStatusInfected {
		s.logAccess(ctx, share.ID, ip, userAgent, "access", false, "document unavailable")
		return nil, errors.New("document indisponible")
	}
	s.logAccess(ctx, share.ID, ip, userAgent, "access", true, "")
	return share, nil
}

// HasPermission indique si le lien accorde l'une des permissions demandées.
func (s *ShareService) HasPermission(share *models.ExternalShare, wanted ...string) bool {
	perms := []string{}
	_ = json.Unmarshal([]byte(share.Permissions), &perms)
	for _, w := range wanted {
		if contains(perms, w) {
			return true
		}
	}
	return false
}

func (s *ShareService) DownloadFile(ctx context.Context, share *models.ExternalShare) (io.ReadCloser, string, string, error) {
	doc, err := s.repo.GetDocumentByID(ctx, share.DocumentID)
	if err != nil {
		return nil, "", "", err
	}
	if err := s.checkEdit(ctx, doc.ID, 0); err != nil {
		return nil, "", "", err
	}
	if s.minioClient == nil {
		return nil, "", "", errors.New("storage unavailable")
	}
	obj, err := s.minioClient.GetObject(ctx, s.documentBucket(doc), doc.MinioObjectName, minio.GetObjectOptions{})
	if err != nil {
		return nil, "", "", err
	}
	// Décompte atomique : la limite tient même avec des téléchargements simultanés.
	counted, err := s.repo.CountDownload(ctx, share.ID)
	if err != nil || !counted {
		obj.Close()
		return nil, "", "", errors.New("le nombre maximal de téléchargements est atteint")
	}
	s.logAccess(ctx, share.ID, "", "", "download", true, "")
	perms := []string{}
	_ = json.Unmarshal([]byte(share.Permissions), &perms)
	if share.WatermarkEnabled && contains(perms, "watermark") {
		wm, err := s.applyWatermarkStream(obj, doc.MimeType)
		if err == nil {
			return wm, doc.MimeType, doc.FileName, nil
		}
	}
	return obj, doc.MimeType, doc.FileName, nil
}

func (s *ShareService) PreviewFile(ctx context.Context, share *models.ExternalShare) (io.ReadCloser, string, error) {
	doc, err := s.repo.GetDocumentByID(ctx, share.DocumentID)
	if err != nil {
		return nil, "", err
	}
	if err := s.checkEdit(ctx, doc.ID, 0); err != nil {
		return nil, "", err
	}
	if s.minioClient == nil {
		return nil, "", errors.New("storage unavailable")
	}
	obj, err := s.minioClient.GetObject(ctx, s.documentBucket(doc), doc.MinioObjectName, minio.GetObjectOptions{})
	if err != nil {
		return nil, "", err
	}
	perms := []string{}
	_ = json.Unmarshal([]byte(share.Permissions), &perms)
	if share.WatermarkEnabled && contains(perms, "watermark") {
		wm, err := s.applyWatermarkStream(obj, doc.MimeType)
		if err == nil {
			return wm, doc.MimeType, nil
		}
	}
	return obj, doc.MimeType, nil
}

func (s *ShareService) applyWatermarkStream(reader io.Reader, mime string) (io.ReadCloser, error) {
	if strings.HasPrefix(mime, "image/") {
		return s.watermarkImage(reader)
	}
	return io.NopCloser(reader), nil
}

func (s *ShareService) watermarkImage(reader io.Reader) (io.ReadCloser, error) {
	img, format, err := image.Decode(reader)
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	watermark := image.NewRGBA(bounds)
	draw.Draw(watermark, bounds, img, image.Point{}, draw.Src)
	buf := new(bytes.Buffer)
	switch format {
	case "jpeg", "jpg":
		_ = jpeg.Encode(buf, watermark, &jpeg.Options{Quality: 90})
	case "png":
		_ = png.Encode(buf, watermark)
	default:
		_ = jpeg.Encode(buf, watermark, &jpeg.Options{Quality: 90})
	}
	return io.NopCloser(buf), nil
}

func (s *ShareService) ListShares(ctx context.Context, ownerID uint, admin bool) ([]models.ExternalShare, error) {
	return s.repo.ListExternalShares(ctx, ownerID, admin)
}

func (s *ShareService) RevokeShare(ctx context.Context, shareID, ownerID uint, admin bool) error {
	share, err := s.repo.GetExternalShareByID(ctx, shareID)
	if err != nil {
		return err
	}
	if !admin && share.OwnerID != ownerID {
		return errors.New("forbidden")
	}
	share.IsActive = false
	return s.repo.UpdateExternalShare(ctx, share)
}

func (s *ShareService) CreateFileRequest(ctx context.Context, ownerID uint, req CreateFileRequestRequest) (*models.FileRequest, error) {
	if strings.TrimSpace(req.Title) == "" {
		return nil, errors.New("le titre est obligatoire")
	}
	if req.FolderID != nil {
		owned, err := s.repo.FolderOwnedBy(ctx, *req.FolderID, ownerID)
		if err != nil || !owned {
			return nil, errors.New("dossier inaccessible : choisissez un dossier qui vous appartient")
		}
	}
	if req.MaxFileSizeMB > MaxDepositFileMB {
		return nil, fmt.Errorf("taille maximale par fichier : %d Mo", MaxDepositFileMB)
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now()) {
		return nil, errors.New("la date d'expiration doit être dans le futur")
	}
	token, err := generateToken(32)
	if err != nil {
		return nil, err
	}
	var passwordHash string
	if req.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		passwordHash = string(hash)
	}
	allowedTypes := req.AllowedTypes
	if allowedTypes == "" {
		allowedTypes = "[]"
	}
	fr := &models.FileRequest{
		OwnerID:        ownerID,
		FolderID:       req.FolderID,
		Token:          token,
		Title:          req.Title,
		Description:    req.Description,
		ExpiresAt:      req.ExpiresAt,
		MaxFiles:       req.MaxFiles,
		MaxFileSizeMB:  req.MaxFileSizeMB,
		AllowedTypes:   allowedTypes,
		PasswordHash:   passwordHash,
		NotifyOnUpload: req.NotifyOnUpload,
		IsActive:       true,
	}
	if fr.MaxFiles == 0 {
		fr.MaxFiles = 10
	}
	if fr.MaxFileSizeMB == 0 {
		fr.MaxFileSizeMB = 100
	}
	if err := s.repo.CreateFileRequest(ctx, fr); err != nil {
		return nil, err
	}
	return fr, nil
}

func (s *ShareService) UploadToFileRequest(ctx context.Context, token string, file FileUpload) (*models.FileRequestUpload, error) {
	fr, err := s.repo.GetFileRequestByToken(ctx, token)
	if err != nil {
		return nil, errors.New("invalid or expired request")
	}
	if !fr.IsActive {
		return nil, errors.New("request inactive")
	}
	if fr.ExpiresAt != nil && fr.ExpiresAt.Before(time.Now()) {
		return nil, errors.New("request expired")
	}
	count, _ := s.repo.CountUploadsForRequest(ctx, fr.ID)
	if int(count) >= fr.MaxFiles {
		return nil, errors.New("max files reached")
	}
	if file.Size > int64(fr.MaxFileSizeMB)*1024*1024 {
		return nil, errors.New("file too large")
	}
	if err := checkRequestPassword(fr, file.Password); err != nil {
		return nil, err
	}
	if !allowedDepositType(fr, file.MimeType) {
		return nil, errors.New("file type not allowed")
	}
	if err := ValidateAnonymousDeposit(file.FileName); err != nil {
		return nil, err
	}
	if s.minioClient == nil {
		return nil, errors.New("storage unavailable")
	}
	// Nom unique : deux dépôts homonymes ne doivent pas s'écraser.
	object := depositObject{
		RequestID: fr.ID, FileName: file.FileName, MimeType: file.MimeType, Size: file.Size,
		Key: fmt.Sprintf("file-requests/%d/%s", fr.ID, config.NewArchiveObjectName(file.FileName)),
	}
	if _, err = s.minioClient.PutObject(ctx, s.bucket, object.Key, file.Reader, file.Size, minio.PutObjectOptions{ContentType: file.MimeType}); err != nil {
		return nil, err
	}
	upload, doc, err := s.recordDeposit(ctx, fr, object, file.UploadedBy)
	if err != nil {
		_ = config.RemoveObject(ctx, s.bucket, object.Key)
		return nil, err
	}
	if doc != nil {
		s.afterDeposit(ctx, fr, doc)
	}
	return upload, nil
}

func enqueueDeposit(ctx context.Context, s *ShareService, doc *models.Document) {
	if !jobqueue.HasClient() {
		_ = s.repo.SetScanStatus(ctx, doc.ID, models.ScanStatusSkipped)
		return
	}
	jobqueue.EnqueueAfterUpload(ctx, doc)
}

func (s *ShareService) logAccess(ctx context.Context, shareID uint, ip, ua, action string, success bool, errMsg string) {
	l := &models.ShareAccessLog{ShareID: shareID, IP: ip, UserAgent: ua, Action: action, Success: success, ErrorMsg: errMsg}
	_ = s.repo.CreateShareAccessLog(ctx, l)
}

func generateToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

type CreateShareRequest struct {
	ExpiresAt        *time.Time `json:"expires_at"`
	MaxDownloads     int        `json:"max_downloads"`
	Password         string     `json:"password,omitempty"`
	Permissions      []string   `json:"permissions"`
	WatermarkEnabled bool       `json:"watermark_enabled"`
	WatermarkText    string     `json:"watermark_text,omitempty"`
}

type CreateFileRequestRequest struct {
	FolderID       *uint      `json:"folder_id,omitempty"`
	Title          string     `json:"title" validate:"required,max=255"`
	Description    string     `json:"description,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	MaxFiles       int        `json:"max_files" validate:"gte=1"`
	MaxFileSizeMB  int        `json:"max_file_size_mb" validate:"gte=1"`
	AllowedTypes   string     `json:"allowed_types,omitempty"`
	Password       string     `json:"password,omitempty"`
	NotifyOnUpload bool       `json:"notify_on_upload"`
}

type FileUpload struct {
	FileName   string
	Size       int64
	MimeType   string
	Reader     io.Reader
	UploadedBy string
	Password   string
}

func (s *ShareService) documentBucket(doc *models.Document) string {
	if doc.MinioBucket != "" {
		return doc.MinioBucket
	}
	return s.bucket
}

func allowedDepositType(fr *models.FileRequest, mimeType string) bool {
	allowed := []string{}
	_ = json.Unmarshal([]byte(fr.AllowedTypes), &allowed)
	return len(allowed) == 0 || contains(allowed, mimeType)
}
