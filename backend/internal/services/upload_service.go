package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"archiflow/backend/internal/config"
	"archiflow/backend/internal/dto"
	"archiflow/backend/internal/jobqueue"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
)

type UploadService struct {
	uploadRepo *repository.UploadRepository
	docRepo    *repository.DocumentRepository
	folderRepo *repository.FolderRepository
	quota      *UploadQuotaService
	realtime   *NotificationRealtime
	bucket     string
	sessionTTL time.Duration
	versions   VersionPublisher
}

// SetVersionPublisher active l'envoi multipart de nouvelles versions.
func (s *UploadService) SetVersionPublisher(p VersionPublisher) { s.versions = p }

func NewUploadService(
	uploadRepo *repository.UploadRepository,
	docRepo *repository.DocumentRepository,
	folderRepo *repository.FolderRepository,
	quota *UploadQuotaService,
	realtime *NotificationRealtime,
	bucket string,
) *UploadService {
	if bucket == "" {
		bucket = "archiflow-documents"
	}
	return &UploadService{
		uploadRepo: uploadRepo,
		docRepo:    docRepo,
		folderRepo: folderRepo,
		quota:      quota,
		realtime:   realtime,
		bucket:     bucket,
		sessionTTL: 7 * 24 * time.Hour,
	}
}

type InitUploadInput struct {
	UserID           uint
	IsAdmin          bool
	FileName         string
	FileSize         int64
	ContentType      string
	FileSHA256       string
	FolderID         *uint
	Title            string
	Description      string
	Category         string
	ResumeSessionID  string
	Role             string
	TargetDocumentID *uint
}

func (s *UploadService) InitSession(ctx context.Context, in InitUploadInput) (*dto.InitUploadResponse, error) {
	if err := ValidateResumableUploadMeta(in.FileName, in.ContentType, in.FileSize); err != nil {
		return nil, err
	}
	if in.TargetDocumentID != nil {
		if s.versions == nil {
			return nil, errors.New("ajout de version indisponible")
		}
		if err := s.versions.AssertCanAddVersion(*in.TargetDocumentID, in.UserID, in.Role); err != nil {
			return nil, err
		}
		in.FolderID = nil
	} else if err := s.validateFolder(in.FolderID, in.UserID, in.IsAdmin); err != nil {
		return nil, err
	}
	s.cleanupStaleSessions(ctx, in.UserID, staleSessionAge())

	// La reprise précède le contrôle de quota : la session réserve déjà ses octets.
	sha := strings.TrimSpace(in.FileSHA256)
	if existing := s.findResumable(in, sha); existing != nil {
		if res, err := s.resumeResponse(ctx, existing); err == nil {
			_ = s.uploadRepo.Touch(existing.ID)
			return res, nil
		}
		// L'upload multipart n'existe plus côté stockage : on repart de zéro.
		_ = s.Abort(ctx, existing.ID, in.UserID)
	}
	if err := s.quota.CheckStorage(ctx, in.UserID, in.FileSize); err != nil {
		return nil, err
	}

	if err := s.ensureConcurrentSlot(ctx, in.UserID); err != nil {
		return nil, err
	}
	partSize := config.PartSizeForFile(in.FileSize)
	objectKey := config.NewArchiveObjectName(in.FileName)
	contentType := in.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	uploadID, err := config.NewMultipartUpload(ctx, s.bucket, objectKey, contentType)
	if err != nil {
		return nil, err
	}

	sessionID := uuid.New()
	expires := time.Now().Add(s.sessionTTL)
	session := &models.UploadSession{
		ID:               sessionID,
		UserID:           in.UserID,
		FileName:         in.FileName,
		FileSize:         in.FileSize,
		ContentType:      contentType,
		FileSHA256:       sha,
		MinioBucket:      s.bucket,
		MinioUploadID:    uploadID,
		MinioObjectKey:   objectKey,
		PartSize:         partSize,
		Status:           models.UploadStatusUploading,
		FolderID:         in.FolderID,
		Title:            truncateRunes(in.Title, 255),
		Description:      in.Description,
		Category:         in.Category,
		ExpiresAt:        expires,
		TargetDocumentID: in.TargetDocumentID,
	}
	if err := s.uploadRepo.CreateSession(session); err != nil {
		_ = config.AbortMultipartUpload(ctx, s.bucket, objectKey, uploadID)
		return nil, err
	}
	RecordUploadInit()

	return &dto.InitUploadResponse{
		SessionID:     sessionID,
		MinioUploadID: uploadID,
		ObjectKey:     objectKey,
		PartSize:      partSize,
		TotalParts:    config.TotalParts(in.FileSize, partSize),
		ExpiresAt:     expires.UTC().Format(time.RFC3339),
		Resumed:       false,
	}, nil
}

func (s *UploadService) resumeResponse(ctx context.Context, session *models.UploadSession) (*dto.InitUploadResponse, error) {
	completed, err := s.mergeParts(ctx, session)
	if err != nil {
		return nil, err
	}
	nums := make([]int, 0, len(completed))
	for _, p := range completed {
		nums = append(nums, p.PartNumber)
	}
	sort.Ints(nums)
	return &dto.InitUploadResponse{
		SessionID:      session.ID,
		MinioUploadID:  session.MinioUploadID,
		ObjectKey:      session.MinioObjectKey,
		PartSize:       session.PartSize,
		TotalParts:     config.TotalParts(session.FileSize, session.PartSize),
		ExpiresAt:      session.ExpiresAt.UTC().Format(time.RFC3339),
		Resumed:        true,
		CompletedParts: nums,
	}, nil
}

func (s *UploadService) GetStatus(ctx context.Context, sessionID uuid.UUID, userID uint) (*dto.UploadSessionStatusResponse, error) {
	session, err := s.loadOwnedSession(sessionID, userID)
	if err != nil {
		return nil, err
	}
	completed, err := s.mergeParts(ctx, session)
	if err != nil {
		return nil, err
	}
	return &dto.UploadSessionStatusResponse{
		SessionID:      session.ID,
		Status:         session.Status,
		FileName:       session.FileName,
		FileSize:       session.FileSize,
		PartSize:       session.PartSize,
		TotalParts:     config.TotalParts(session.FileSize, session.PartSize),
		CompletedParts: completed,
		DocumentID:     session.DocumentID,
		ErrorMessage:   session.ErrorMessage,
	}, nil
}

func (s *UploadService) PresignPart(ctx context.Context, sessionID uuid.UUID, userID uint, partNumber int) (*dto.UploadPartURLResponse, error) {
	session, err := s.loadOwnedSession(sessionID, userID)
	if err != nil {
		return nil, err
	}
	if session.Status == models.UploadStatusCompleted || session.Status == models.UploadStatusAborted {
		return nil, fmt.Errorf("session is %s", session.Status)
	}
	total := config.TotalParts(session.FileSize, session.PartSize)
	if partNumber < 1 || partNumber > total {
		return nil, fmt.Errorf("invalid part number")
	}
	_ = s.uploadRepo.Touch(session.ID)
	url, err := config.PresignUploadPart(ctx, session.MinioBucket, session.MinioObjectKey, session.MinioUploadID, partNumber)
	if err != nil {
		return nil, err
	}
	ttl := int(config.PresignedPartURLTTL().Seconds())
	return &dto.UploadPartURLResponse{
		PartNumber: partNumber,
		URL:        url,
		ExpiresIn:  ttl,
	}, nil
}

func (s *UploadService) Complete(ctx context.Context, sessionID uuid.UUID, userID uint, role string, parts []dto.CompletePartInput) (*dto.CompleteUploadResponse, error) {
	session, err := s.loadOwnedSession(sessionID, userID)
	if err != nil {
		return nil, err
	}
	if session.Status == models.UploadStatusCompleted {
		if session.DocumentID != nil {
			return &dto.CompleteUploadResponse{
				DocumentID: *session.DocumentID,
				Title:      session.Title,
				Status:     session.Status,
			}, nil
		}
		return nil, fmt.Errorf("session already completed without document")
	}
	if session.Status == models.UploadStatusAborted {
		return nil, fmt.Errorf("session aborted")
	}

	if session.TargetDocumentID != nil {
		// Les droits peuvent avoir changé pendant le transfert.
		if s.versions == nil {
			return nil, errors.New("ajout de version indisponible")
		}
		if err := s.versions.AssertCanAddVersion(*session.TargetDocumentID, userID, role); err != nil {
			return nil, err
		}
	}

	session.Status = models.UploadStatusCompleting
	_ = s.uploadRepo.UpdateSession(session)

	minioParts, err := config.ListUploadedParts(ctx, session.MinioBucket, session.MinioObjectKey, session.MinioUploadID)
	if err != nil {
		return nil, err
	}
	merged := mergeMinioAndClientParts(minioParts, parts)
	expected := config.TotalParts(session.FileSize, session.PartSize)
	if len(merged) < expected {
		session.Status = models.UploadStatusUploading
		_ = s.uploadRepo.UpdateSession(session)
		return nil, fmt.Errorf("missing parts: got %d, need %d", len(merged), expected)
	}

	var stored int64
	for _, p := range minioParts {
		stored += p.Size
	}
	if stored != session.FileSize {
		session.Status = models.UploadStatusUploading
		_ = s.uploadRepo.UpdateSession(session)
		return nil, fmt.Errorf("taille recue incorrecte: %d octets sur %d", stored, session.FileSize)
	}

	completeParts := make([]minio.CompletePart, 0, len(merged))
	for _, p := range merged {
		completeParts = append(completeParts, minio.CompletePart{
			PartNumber: p.PartNumber,
			ETag:       p.ETag,
		})
		_ = s.uploadRepo.UpsertPart(&models.UploadPart{
			SessionID:  session.ID,
			PartNumber: p.PartNumber,
			ETag:       p.ETag,
			Size:       p.Size,
			Status:     models.UploadPartCompleted,
		})
	}

	_, err = config.CompleteMultipartUpload(ctx, session.MinioBucket, session.MinioObjectKey, session.MinioUploadID, completeParts)
	if err != nil {
		session.Status = models.UploadStatusFailed
		session.ErrorMessage = err.Error()
		_ = s.uploadRepo.UpdateSession(session)
		return nil, err
	}

	if session.TargetDocumentID != nil {
		return s.completeVersion(ctx, session)
	}

	title := session.Title
	if title == "" {
		title = truncateRunes(session.FileName, 255)
	}
	category := session.Category
	if category == "" {
		category = "Document"
	}
	minioURL := fmt.Sprintf("%s/%s/%s", s.bucket, s.bucket, session.MinioObjectKey)

	doc := &models.Document{
		Title:           title,
		Description:     session.Description,
		FileName:        session.FileName,
		MimeType:        session.ContentType,
		Size:            session.FileSize,
		Category:        category,
		MinioBucket:     s.bucket,
		MinioObjectName: session.MinioObjectKey,
		MinioURL:        minioURL,
		OwnerID:         session.UserID,
		FolderID:        session.FolderID,
		CreatedByID:     session.UserID,
		ModifiedByID:    session.UserID,
		Status:          models.DocumentStatusDraft,
		Classification:  models.ClassificationInternal,
		ContentSHA256:   session.FileSHA256,
		ScanStatus:      models.ScanStatusPending,
	}
	if err := s.docRepo.Create(doc); err != nil {
		session.Status = models.UploadStatusFailed
		session.ErrorMessage = err.Error()
		_ = s.uploadRepo.UpdateSession(session)
		return nil, err
	}

	session.Status = models.UploadStatusCompleted
	session.DocumentID = &doc.ID
	session.ErrorMessage = ""
	if err := s.uploadRepo.UpdateSession(session); err != nil {
		return nil, err
	}
	RecordUploadComplete()
	jobqueue.EnqueueAfterUpload(ctx, doc)
	if !jobqueue.HasClient() {
		_ = s.docRepo.UpdateFields(doc.ID, map[string]any{"scan_status": models.ScanStatusSkipped})
		doc.ScanStatus = models.ScanStatusSkipped
	}

	if s.realtime != nil {
		s.realtime.PublishDocumentEvent(session.UserID, "upload_completed", doc.ID, doc.Title)
	}

	return &dto.CompleteUploadResponse{
		DocumentID: doc.ID,
		Title:      doc.Title,
		Status:     session.Status,
	}, nil
}

func (s *UploadService) completeVersion(ctx context.Context, session *models.UploadSession) (*dto.CompleteUploadResponse, error) {
	docID := *session.TargetDocumentID
	err := s.versions.PublishUploadedVersion(ctx, docID, session.UserID, UploadedObject{
		Bucket: session.MinioBucket, Key: session.MinioObjectKey, FileName: session.FileName,
		MimeType: session.ContentType, SHA256: session.FileSHA256, Comment: session.Description,
		Size: session.FileSize,
	})
	if err != nil {
		session.Status = models.UploadStatusFailed
		session.ErrorMessage = err.Error()
		_ = s.uploadRepo.UpdateSession(session)
		return nil, err
	}
	session.Status = models.UploadStatusCompleted
	session.DocumentID = &docID
	session.ErrorMessage = ""
	if err := s.uploadRepo.UpdateSession(session); err != nil {
		return nil, err
	}
	RecordUploadComplete()
	return &dto.CompleteUploadResponse{DocumentID: docID, Title: session.FileName, Status: session.Status}, nil
}

func (s *UploadService) Abort(ctx context.Context, sessionID uuid.UUID, userID uint) error {
	session, err := s.loadOwnedSession(sessionID, userID)
	if err != nil {
		return err
	}
	if session.Status == models.UploadStatusCompleted {
		return fmt.Errorf("cannot abort completed session")
	}
	_ = config.AbortMultipartUpload(ctx, session.MinioBucket, session.MinioObjectKey, session.MinioUploadID)
	session.Status = models.UploadStatusAborted
	_ = s.uploadRepo.UpdateSession(session)
	RecordUploadAbort()
	return nil
}

func (s *UploadService) ensureConcurrentSlot(ctx context.Context, userID uint) error {
	if err := s.quota.CheckConcurrent(ctx, userID); err == nil {
		return nil
	}
	// Toutes les places sont prises : libérer les transferts inactifs depuis longtemps.
	s.cleanupStaleSessions(ctx, userID, time.Hour)
	return s.quota.CheckConcurrent(ctx, userID)
}

// staleSessionAge : au-delà de cette inactivité, un transfert est considéré abandonné.
func staleSessionAge() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("UPLOAD_STALE_HOURS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return time.Duration(n) * time.Hour
		}
	}
	return 24 * time.Hour
}

// cleanupStaleSessions aborts transfers with no client activity for idleFor.
// Les parts vont directement du navigateur au stockage : une session sans part
// enregistrée en base est normale pendant un transfert et ne doit pas être annulée.
func (s *UploadService) cleanupStaleSessions(ctx context.Context, userID uint, idleFor time.Duration) {
	rows, err := s.uploadRepo.ListStaleActive(userID, time.Now().Add(-idleFor), 50)
	if err != nil {
		return
	}
	for _, row := range rows {
		_ = s.Abort(ctx, row.ID, userID)
	}
}

// findResumable retrouve une session active correspondant exactement au même transfert.
func (s *UploadService) findResumable(in InitUploadInput, sha string) *models.UploadSession {
	var candidate *models.UploadSession
	if id, err := uuid.Parse(strings.TrimSpace(in.ResumeSessionID)); err == nil {
		candidate, _ = s.loadOwnedSession(id, in.UserID)
	}
	if candidate == nil && sha != "" {
		candidate, _ = s.uploadRepo.FindActiveByUserAndHash(in.UserID, sha)
	}
	if candidate == nil || !sameTransfer(candidate, in) {
		return nil
	}
	return candidate
}

func sameTransfer(session *models.UploadSession, in InitUploadInput) bool {
	if session.Status != models.UploadStatusPending && session.Status != models.UploadStatusUploading {
		return false
	}
	sameFolder := (session.FolderID == nil && in.FolderID == nil) ||
		(session.FolderID != nil && in.FolderID != nil && *session.FolderID == *in.FolderID)
	sameTarget := (session.TargetDocumentID == nil && in.TargetDocumentID == nil) ||
		(session.TargetDocumentID != nil && in.TargetDocumentID != nil && *session.TargetDocumentID == *in.TargetDocumentID)
	return sameFolder && sameTarget && session.FileName == in.FileName && session.FileSize == in.FileSize
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// CleanupExpired aborts MPU sessions past expiry (cron).
func (s *UploadService) CleanupExpired(ctx context.Context) (int, error) {
	rows, err := s.uploadRepo.ListExpired(time.Now(), 50)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		_ = config.AbortMultipartUpload(ctx, row.MinioBucket, row.MinioObjectKey, row.MinioUploadID)
		row.Status = models.UploadStatusAborted
		row.ErrorMessage = "expired"
		_ = s.uploadRepo.UpdateSession(&row)
		n++
	}
	return n, nil
}

func (s *UploadService) loadOwnedSession(id uuid.UUID, userID uint) (*models.UploadSession, error) {
	session, err := s.uploadRepo.FindSessionByID(id)
	if err != nil {
		return nil, fmt.Errorf("session not found")
	}
	if session.UserID != userID {
		return nil, fmt.Errorf("session not found")
	}
	return session, nil
}

func (s *UploadService) validateFolder(folderID *uint, ownerID uint, isAdmin bool) error {
	if folderID == nil {
		return nil
	}
	f, err := s.folderRepo.FindByID(*folderID)
	if err != nil {
		return fmt.Errorf("folder not found")
	}
	if !isAdmin && f.OwnerID != ownerID {
		return errors.New("dossier inaccessible : choisissez un dossier qui vous appartient")
	}
	return nil
}

func (s *UploadService) mergeParts(ctx context.Context, session *models.UploadSession) ([]dto.PartStatus, error) {
	minioParts, err := config.ListUploadedParts(ctx, session.MinioBucket, session.MinioObjectKey, session.MinioUploadID)
	if err != nil {
		return nil, err
	}
	out := make([]dto.PartStatus, 0, len(minioParts))
	seen := map[int]struct{}{}
	for _, p := range minioParts {
		out = append(out, dto.PartStatus{
			PartNumber: p.PartNumber,
			ETag:       strings.Trim(p.ETag, `"`),
			Size:       p.Size,
		})
		seen[p.PartNumber] = struct{}{}
		_ = s.uploadRepo.UpsertPart(&models.UploadPart{
			SessionID:  session.ID,
			PartNumber: p.PartNumber,
			ETag:       strings.Trim(p.ETag, `"`),
			Size:       p.Size,
			Status:     models.UploadPartCompleted,
		})
	}
	for _, p := range session.Parts {
		if _, ok := seen[p.PartNumber]; ok {
			continue
		}
		if p.Status == models.UploadPartCompleted {
			out = append(out, dto.PartStatus{
				PartNumber: p.PartNumber,
				ETag:       p.ETag,
				Size:       p.Size,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PartNumber < out[j].PartNumber })
	return out, nil
}

type mergedPart struct {
	PartNumber int
	ETag       string
	Size       int64
}

func mergeMinioAndClientParts(minioParts []minio.ObjectPart, clientParts []dto.CompletePartInput) []mergedPart {
	byNum := map[int]mergedPart{}
	for _, p := range minioParts {
		byNum[p.PartNumber] = mergedPart{
			PartNumber: p.PartNumber,
			ETag:       strings.Trim(p.ETag, `"`),
			Size:       p.Size,
		}
	}
	for _, p := range clientParts {
		if p.PartNumber < 1 || p.ETag == "" {
			continue
		}
		if _, ok := byNum[p.PartNumber]; !ok {
			byNum[p.PartNumber] = mergedPart{
				PartNumber: p.PartNumber,
				ETag:       strings.Trim(p.ETag, `"`),
			}
		}
	}
	out := make([]mergedPart, 0, len(byNum))
	for _, p := range byNum {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PartNumber < out[j].PartNumber })
	return out
}
