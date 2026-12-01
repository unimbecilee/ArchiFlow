package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"archiflow/backend/internal/config"
	"archiflow/backend/internal/jobqueue"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/utils"

	"gorm.io/gorm"
)

type DocumentService struct {
	repo            *repository.DocumentRepository
	folderRepo      *repository.FolderRepository
	retention       *RetentionService
	search          *SearchService
	documentsBucket string
}

func NewDocumentService(
	docRepo *repository.DocumentRepository,
	folderRepo *repository.FolderRepository,
	documentsBucket string,
) *DocumentService {
	if documentsBucket == "" {
		documentsBucket = "archiflow-documents"
	}
	return &DocumentService{
		repo:            docRepo,
		folderRepo:      folderRepo,
		documentsBucket: documentsBucket,
	}
}

func (s *DocumentService) SetRetention(r *RetentionService) { s.retention = r }
func (s *DocumentService) SetSearch(search *SearchService)  { s.search = search }

type UploadDocumentInput struct {
	File        *multipart.FileHeader
	Title       string
	Description string
	Category    string
	FolderID    *uint
	OwnerID     uint
	IsAdmin     bool
}

const maxUploadBytes = MAX_CONTENT_LENGTH

func (s *DocumentService) Upload(ctx context.Context, in UploadDocumentInput) (*models.Document, error) {
	if in.File == nil {
		return nil, fmt.Errorf("file is required")
	}
	if in.File.Size > MAX_CONTENT_LENGTH || in.File.Size > maxUploadBytes {
		return nil, fmt.Errorf("fichier trop volumineux (MAX_CONTENT_LENGTH=%d)", MAX_CONTENT_LENGTH)
	}
	if in.FolderID != nil {
		f, err := s.folderRepo.FindByID(*in.FolderID)
		if err != nil {
			return nil, fmt.Errorf("folder not found")
		}
		if !in.IsAdmin && f.OwnerID != in.OwnerID {
			return nil, errors.New("dossier inaccessible : choisissez un dossier qui vous appartient")
		}
	}

	contentType, raw, err := ValidateMultipartFile(in.File)
	if err != nil {
		return nil, err
	}

	objectName := config.NewArchiveObjectName(in.File.Filename)
	_, err = config.UploadObject(ctx, s.documentsBucket, objectName, bytes.NewReader(raw), int64(len(raw)), contentType)
	if err != nil {
		return nil, err
	}

	title := in.Title
	if title == "" {
		title = in.File.Filename
	}
	category := in.Category
	if category == "" {
		category = "Document"
	}

	minioURL := fmt.Sprintf("%s/%s/%s", s.documentsBucket, s.documentsBucket, objectName)

	doc := &models.Document{
		Title:           title,
		Description:     in.Description,
		FileName:        in.File.Filename,
		MimeType:        contentType,
		Size:            int64(len(raw)),
		Category:        category,
		MinioBucket:     s.documentsBucket,
		MinioObjectName: objectName,
		MinioURL:        minioURL,
		OwnerID:         in.OwnerID,
		FolderID:        in.FolderID,
		CreatedByID:     in.OwnerID,
		ModifiedByID:    in.OwnerID,
		Status:          models.DocumentStatusDraft,
		ContentSHA256:   sha256Hex(raw),
		ScanStatus:      models.ScanStatusPending,
	}
	if doc.Classification == "" {
		doc.Classification = models.ClassificationInternal
	}
	if err := s.repo.Create(doc); err != nil {
		return nil, err
	}
	if ocr := ExtractTextFromUpload(in.File.Filename, contentType, bytes.NewReader(raw)); ocr != "" {
		doc.OCRText = ocr
		_ = s.repo.UpdateOCRText(doc.ID, ocr)
	}
	jobqueue.EnqueueAfterUpload(ctx, doc)
	if !jobqueue.HasClient() {
		_ = s.MarkScanStatus(doc.ID, models.ScanStatusSkipped)
		doc.ScanStatus = models.ScanStatusSkipped
	}
	return doc, nil
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (s *DocumentService) ListMy(ownerID uint, isAdmin bool, folderID *uint) ([]models.Document, error) {
	return s.repo.ListByOwner(ownerID, folderID, isAdmin)
}

func (s *DocumentService) ListMyCursor(ownerID uint, isAdmin bool, folderID *uint, limit int, cursor *repository.Cursor) ([]models.Document, *repository.Cursor, error) {
	return s.repo.ListByOwnerCursor(ownerID, folderID, isAdmin, limit, cursor)
}

func (s *DocumentService) ListTrash(ownerID uint, isAdmin bool) ([]models.Document, error) {
	return s.repo.ListTrash(ownerID, isAdmin, 100)
}

func (s *DocumentService) ListTrashCursor(ownerID uint, isAdmin bool, limit int, cursor *repository.Cursor) ([]models.Document, *repository.Cursor, error) {
	return s.repo.ListTrashCursor(ownerID, isAdmin, limit, cursor)
}

func (s *DocumentService) Search(ownerID uint, isAdmin bool, query string, fullText bool) ([]models.Document, error) {
	query = strings.TrimSpace(query)
	if len(query) < 2 {
		return nil, fmt.Errorf("query must be at least 2 characters")
	}
	if s.search != nil {
		docs, _, _, err := s.search.SearchWithFacets(context.Background(), ownerID, isAdmin, query, nil, 50, 0)
		if err == nil {
			return docs, nil
		}
	}
	if fullText {
		rows, err := s.repo.SearchFullText(ownerID, isAdmin, query, 50)
		if err == nil && len(rows) > 0 {
			return rows, nil
		}
	}
	return s.repo.Search(ownerID, isAdmin, query, 50)
}

func (s *DocumentService) SearchFacets(ownerID uint, isAdmin bool, query string, filters map[string]string, limit, offset int) ([]models.Document, int64, map[string]map[string]int64, error) {
	if s.search != nil {
		return s.search.SearchWithFacets(context.Background(), ownerID, isAdmin, query, filters, limit, offset)
	}
	docs, err := s.Search(ownerID, isAdmin, query, true)
	return docs, int64(len(docs)), nil, err
}

func (s *DocumentService) SearchCursor(ownerID uint, isAdmin bool, query string, limit int, cursor *repository.Cursor, fullText bool) ([]models.Document, *repository.Cursor, error) {
	return s.repo.SearchCursor(ownerID, isAdmin, query, limit, cursor, fullText)
}

func (s *DocumentService) ListRecent(ownerID uint, isAdmin bool) ([]models.Document, error) {
	return s.repo.ListRecent(ownerID, isAdmin, 20)
}

func (s *DocumentService) ListRecentCursor(ownerID uint, isAdmin bool, limit int, cursor *repository.Cursor) ([]models.Document, *repository.Cursor, error) {
	return s.repo.ListRecentCursor(ownerID, isAdmin, limit, cursor)
}

func (s *DocumentService) GetByID(id uint) (*models.Document, error) {
	return s.repo.FindByID(id)
}

func (s *DocumentService) UpdateOCRText(id uint, text string) error {
	return s.repo.UpdateOCRText(id, text)
}

// ErrStorageMissing : métadonnées présentes mais objet absent de MinIO.
var ErrStorageMissing = errors.New("fichier introuvable dans le stockage")

// ErrScanPending : téléchargement/aperçu bloqué tant que le scan AV n'est pas terminé.
var ErrScanPending = errors.New("analyse antivirus en cours")

// ErrScanInfected : fichier quarantainé.
var ErrScanInfected = errors.New("fichier bloqué par l'antivirus")

func (s *DocumentService) assertScanAllowsContent(doc *models.Document) error {
	switch doc.ScanStatus {
	case "", models.ScanStatusClean, models.ScanStatusSkipped:
		return nil
	case models.ScanStatusInfected:
		return ErrScanInfected
	case models.ScanStatusPending:
		// Fenêtre courte après upload ; au-delà, ne pas bloquer si AV non requis
		// (worker down / docs historiques restés « pending »).
		grace := 2 * time.Minute
		if os.Getenv("ANTIVIRUS_REQUIRED") == "true" {
			return ErrScanPending
		}
		if time.Since(doc.CreatedAt) <= grace {
			return ErrScanPending
		}
		return nil
	default:
		return nil
	}
}

func (s *DocumentService) MarkScanStatus(id uint, status string) error {
	return s.repo.UpdateFields(id, map[string]any{"scan_status": status})
}

func (s *DocumentService) OpenContentByID(ctx context.Context, id uint) (io.ReadCloser, string, string, error) {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return nil, "", "", err
	}
	if err := s.assertScanAllowsContent(doc); err != nil {
		return nil, "", "", err
	}
	bucket, key := resolveObjectLocation(doc, s.documentsBucket)
	if bucket == "" || key == "" {
		return nil, "", "", ErrStorageMissing
	}
	// Stat avant GetObject : GetObject est lazy et masque NoSuchKey jusqu'au Read,
	// ce qui produit un HTTP 200 puis une erreur mid-stream côté client.
	if _, _, err := config.StatObject(ctx, bucket, key); err != nil {
		if isMinioNotFound(err) {
			return nil, "", "", ErrStorageMissing
		}
		return nil, "", "", fmt.Errorf("stockage: %w", err)
	}
	obj, err := config.GetObjectStream(ctx, bucket, key)
	if err != nil {
		if isMinioNotFound(err) {
			return nil, "", "", ErrStorageMissing
		}
		return nil, "", "", err
	}
	filename := doc.FileName
	if filename == "" {
		filename = doc.Title
	}
	mime := doc.MimeType
	if mime == "" {
		mime = "application/octet-stream"
	}
	return obj, mime, filename, nil
}

// PresignedDownloadByID applique les mêmes contrôles que OpenContentByID
// puis délivre un lien de téléchargement direct de courte durée.
func (s *DocumentService) PresignedDownloadByID(ctx context.Context, id uint) (string, error) {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return "", err
	}
	if err := s.assertScanAllowsContent(doc); err != nil {
		return "", err
	}
	bucket, key := resolveObjectLocation(doc, s.documentsBucket)
	if bucket == "" || key == "" {
		return "", ErrStorageMissing
	}
	if _, _, err := config.StatObject(ctx, bucket, key); err != nil {
		if isMinioNotFound(err) {
			return "", ErrStorageMissing
		}
		return "", fmt.Errorf("stockage: %w", err)
	}
	filename := doc.FileName
	if filename == "" {
		filename = doc.Title
	}
	return config.PresignDownload(ctx, bucket, key, utils.ContentDispositionAttachment(filename))
}

func resolveObjectLocation(doc *models.Document, defaultBucket string) (bucket, key string) {
	bucket = strings.TrimSpace(doc.MinioBucket)
	key = strings.TrimSpace(doc.MinioObjectName)
	if bucket == "" {
		bucket = strings.TrimSpace(defaultBucket)
	}
	if key != "" {
		return bucket, key
	}
	raw := strings.TrimSpace(doc.MinioURL)
	if raw == "" {
		return bucket, ""
	}
	raw = strings.TrimPrefix(raw, "/")
	// Formats usuels: "bucket/key" (retour UploadObject) ou URL path.
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
		if slash := strings.Index(raw, "/"); slash >= 0 {
			raw = raw[slash+1:]
		}
	}
	parts := strings.SplitN(raw, "/", 2)
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		if bucket == "" || bucket == parts[0] {
			return parts[0], parts[1]
		}
		return bucket, raw
	}
	return bucket, raw
}

func isMinioNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "nosuchkey") ||
		strings.Contains(msg, "nosuchbucket") ||
		strings.Contains(msg, "the specified key does not exist") ||
		strings.Contains(msg, "not found")
}

func (s *DocumentService) Restore(id, ownerID uint, isAdmin bool) error {
	if s.retention != nil {
		onHold, err := s.retention.IsOnHold(context.Background(), id)
		if err != nil {
			return err
		}
		if onHold {
			return errors.New("document sous conservation légale")
		}
	}
	if err := s.repo.Restore(id, ownerID, isAdmin); err != nil {
		return err
	}
	// Dossier d'origine supprimé : revenir à la racine, sinon le document reste invisible.
	if doc, err := s.repo.FindByID(id); err == nil {
		if doc.FolderID != nil {
			if _, ferr := s.folderRepo.FindByID(*doc.FolderID); ferr != nil {
				if err := s.repo.UpdateFields(id, map[string]any{"folder_id": nil}); err != nil {
					return err
				}
			}
		}
		if task, err := jobqueue.NewSearchIndexTask(jobqueue.SearchIndexPayload{DocumentID: id}); err == nil {
			_, _ = jobqueue.Enqueue(context.Background(), task)
		}
	}
	return nil
}

func (s *DocumentService) Lock(id, userID uint, isAdmin bool) error {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return err
	}
	if !isAdmin && doc.OwnerID != userID {
		return errors.New("forbidden")
	}
	if doc.LockedByID != nil && *doc.LockedByID != userID {
		return errors.New("document locked by another user")
	}
	return s.repo.SetLock(id, userID)
}

func (s *DocumentService) Unlock(id, userID uint, isAdmin bool) error {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return err
	}
	if doc.LockedByID == nil {
		return nil
	}
	if !isAdmin && *doc.LockedByID != userID && doc.OwnerID != userID {
		return errors.New("forbidden")
	}
	return s.repo.ClearLock(id)
}

func (s *DocumentService) Delete(id, ownerID uint, isAdmin bool) error {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return err
	}
	if !isAdmin && doc.OwnerID != ownerID {
		return errors.New("seul le propriétaire peut supprimer ce document")
	}
	if doc.Status == models.DocumentStatusValidation {
		return errors.New("document en validation : annulez le circuit avant de le supprimer")
	}
	if doc.LockedByID != nil && *doc.LockedByID != ownerID && !isAdmin {
		return errors.New("document verrouillé par un autre utilisateur")
	}
	if s.retention != nil {
		onHold, err := s.retention.IsOnHold(context.Background(), id)
		if err != nil {
			return err
		}
		if onHold {
			return errors.New("document sous conservation légale : suppression interdite")
		}
	}
	if err := s.repo.SoftDelete(id, ownerID, isAdmin); err != nil {
		return err
	}
	jobqueue.EnqueueSearchDelete(context.Background(), id)
	return nil
}

// QuarantineInfected soft-deletes a document after a positive antivirus result.
// Bypasses retention hold intentionally — infected binaries must leave the vault.
func (s *DocumentService) QuarantineInfected(id uint, reason string) error {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return err
	}
	note := strings.TrimSpace(reason)
	if note == "" {
		note = "malware"
	}
	if len(note) > 200 {
		note = note[:200]
	}
	prefix := "[QUARANTAINE AV] " + note
	desc := strings.TrimSpace(doc.Description)
	if desc == "" {
		desc = prefix
	} else if !strings.HasPrefix(desc, "[QUARANTAINE AV]") {
		desc = prefix + " — " + desc
	}
	_ = s.repo.UpdateFields(id, map[string]any{"description": desc})
	if err := s.repo.SoftDelete(id, doc.OwnerID, true); err != nil {
		return err
	}
	jobqueue.EnqueueSearchDelete(context.Background(), id)
	return nil
}

func (s *DocumentService) Purge(id, ownerID uint, isAdmin bool) error {
	if s.retention != nil {
		onHold, err := s.retention.IsOnHold(context.Background(), id)
		if err != nil {
			return err
		}
		if onHold {
			return errors.New("document sous conservation légale : purge interdite")
		}
	}
	// Les clés sont relevées avant la suppression des enregistrements.
	keys, err := s.repo.ObjectKeys(id, s.documentsBucket)
	if err != nil {
		return fmt.Errorf("purge impossible : %w", err)
	}
	if err := s.repo.HardDelete(id, ownerID, isAdmin); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("document introuvable dans la corbeille (déjà purgé ou non autorisé)")
		}
		return fmt.Errorf("purge impossible : %w", err)
	}
	jobqueue.EnqueueSearchDelete(context.Background(), id)
	s.removeOrphanObjects(context.Background(), keys)
	return nil
}

// removeOrphanObjects libère le stockage des fichiers qui ne sont plus référencés.
func (s *DocumentService) removeOrphanObjects(ctx context.Context, keys []string) {
	for _, key := range keys {
		used, err := s.repo.ObjectReferenced(s.documentsBucket, key)
		if err != nil || used {
			continue
		}
		if err := config.RemoveObject(ctx, s.documentsBucket, key); err != nil {
			log.Printf("purge: suppression de l'objet %s/%s impossible: %v", s.documentsBucket, key, err)
		}
	}
}

func (s *DocumentService) IsOnHold(ctx context.Context, id uint) (bool, error) {
	if s.retention == nil {
		return false, nil
	}
	return s.retention.IsOnHold(ctx, id)
}

// MoveToFolder assigne le document a un dossier (folderID nil = racine).
func (s *DocumentService) MoveToFolder(id, ownerID uint, isAdmin bool, folderID *uint) (*models.Document, error) {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if !isAdmin && doc.OwnerID != ownerID {
		return nil, errors.New("forbidden")
	}
	if folderID != nil {
		f, err := s.folderRepo.FindByID(*folderID)
		if err != nil {
			return nil, fmt.Errorf("folder not found")
		}
		if !isAdmin && f.OwnerID != ownerID {
			return nil, errors.New("forbidden folder")
		}
	}
	doc.FolderID = folderID
	doc.ModifiedByID = ownerID
	if err := s.repo.Update(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// UpdateMACMetadata met a jour classification / departement (archiviste ou proprietaire).
// Rename modifie le titre et la description d'un document.
func (s *DocumentService) Rename(id uint, title, description *string) (*models.Document, error) {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{}
	if title != nil {
		t := strings.TrimSpace(*title)
		if t == "" {
			return nil, errors.New("le titre est obligatoire")
		}
		fields["title"], doc.Title = t, t
	}
	if description != nil {
		d := strings.TrimSpace(*description)
		fields["description"], doc.Description = d, d
	}
	if len(fields) == 0 {
		return doc, nil
	}
	if err := s.repo.UpdateFields(id, fields); err != nil {
		return nil, err
	}
	if task, err := jobqueue.NewSearchIndexTask(jobqueue.SearchIndexPayload{DocumentID: id}); err == nil {
		_, _ = jobqueue.Enqueue(context.Background(), task)
	}
	return doc, nil
}

func (s *DocumentService) UpdateMACMetadata(id uint, classification, department *string) (*models.Document, error) {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if classification != nil {
		c := strings.TrimSpace(*classification)
		switch c {
		case models.ClassificationPublic, models.ClassificationInternal, models.ClassificationConfidential, "":
			if c == "" {
				c = models.ClassificationInternal
			}
			doc.Classification = c
		default:
			return nil, fmt.Errorf("classification invalide")
		}
	}
	if department != nil {
		doc.Department = strings.TrimSpace(*department)
	}
	if err := s.repo.Update(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (s *DocumentService) OpenContent(ctx context.Context, id uint, ownerID uint, isAdmin bool) (io.ReadCloser, string, string, error) {
	doc, err := s.GetByIDWithAuth(id, ownerID, isAdmin)
	if err != nil {
		return nil, "", "", err
	}
	if err := s.assertScanAllowsContent(doc); err != nil {
		return nil, "", "", err
	}
	obj, err := config.GetObjectStream(ctx, doc.MinioBucket, doc.MinioObjectName)
	if err != nil {
		return nil, "", "", err
	}
	filename := doc.FileName
	if filename == "" {
		filename = doc.Title
	}
	return obj, doc.MimeType, filename, nil
}

func (s *DocumentService) PresignedPreviewURL(ctx context.Context, id uint, ownerID uint, isAdmin bool) (string, error) {
	doc, err := s.GetByIDWithAuth(id, ownerID, isAdmin)
	if err != nil {
		return "", err
	}
	if err := s.assertScanAllowsContent(doc); err != nil {
		return "", err
	}
	return config.PresignedGetURL(ctx, doc.MinioBucket, doc.MinioObjectName)
}

func (s *DocumentService) GetByIDWithAuth(id uint, ownerID uint, isAdmin bool) (*models.Document, error) {
	doc, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if !isAdmin && doc.OwnerID != ownerID {
		return nil, errors.New("forbidden")
	}
	return doc, nil
}

func FormatFileSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGTPE"[exp])
}

func IsPreviewableMime(mime string) bool {
	m := strings.ToLower(strings.TrimSpace(mime))
	if strings.HasPrefix(m, "image/") ||
		strings.HasPrefix(m, "text/") ||
		strings.HasPrefix(m, "audio/") ||
		strings.HasPrefix(m, "video/") {
		return true
	}
	switch m {
	case "application/pdf",
		"application/json",
		"application/xml",
		"application/javascript",
		"text/csv",
		"application/csv",
		"application/x-yaml",
		"application/yaml":
		return true
	default:
		return false
	}
}

// IsPreviewable combine MIME + extension (ex. octet-stream + .pdf).
func IsPreviewable(mime, fileName string) bool {
	if IsPreviewableMime(mime) {
		return true
	}
	ext := ExtFromFilename(fileName)
	switch ext {
	case ".pdf", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".avif", ".ico",
		".txt", ".md", ".markdown", ".json", ".xml", ".csv", ".log", ".yml", ".yaml",
		".html", ".htm", ".css", ".js", ".ts", ".tsx", ".jsx",
		".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac",
		".mp4", ".webm", ".mov", ".mkv":
		return true
	default:
		return false
	}
}

func ExtFromFilename(name string) string {
	return strings.ToLower(filepath.Ext(name))
}
