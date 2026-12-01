package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"archiflow/backend/internal/config"
	"archiflow/backend/internal/models"

	"github.com/minio/minio-go/v7"
)

// Pages publiques : ouverture d'un lien de partage et dépôt de fichiers sans compte.

const (
	shareTicketTTL   = 15 * time.Minute
	depositTicketTTL = 2 * time.Hour
	uploadTicketTTL  = 6 * time.Hour
	// MaxDepositFileMB : un dépôt est envoyé en une requête au stockage (limite S3 de 5 Gio).
	MaxDepositFileMB = 5120
)

var (
	ErrLinkUnavailable = errors.New("ce lien n'existe pas, a expiré ou a été révoqué")
	ErrLinkPassword    = errors.New("mot de passe requis ou incorrect")
)

type PublicShareInfo struct {
	Title         string     `json:"title"`
	FileName      string     `json:"file_name"`
	MimeType      string     `json:"mime_type"`
	Size          int64      `json:"size"`
	CanPreview    bool       `json:"can_preview"`
	CanDownload   bool       `json:"can_download"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	DownloadsLeft *int       `json:"downloads_left,omitempty"`
	Ticket        string     `json:"ticket"`
}

// availableShare vérifie qu'un lien est utilisable et que son document peut encore sortir.
func (s *ShareService) availableShare(ctx context.Context, token string) (*models.ExternalShare, *models.Document, error) {
	share, err := s.GetShareByToken(ctx, token)
	if err != nil {
		return nil, nil, ErrLinkUnavailable
	}
	if share.MaxDownloads > 0 && share.DownloadCount >= share.MaxDownloads {
		return nil, nil, errors.New("le nombre maximal de téléchargements est atteint")
	}
	doc, err := s.repo.GetDocumentByID(ctx, share.DocumentID)
	if err != nil || !externallyShareable(doc) {
		return nil, nil, ErrLinkUnavailable
	}
	return share, doc, nil
}

// externallyShareable : un lien public contourne les contrôles d'accès, il ne vaut donc
// ni pour un document supprimé ou infecté, ni pour un document confidentiel.
func externallyShareable(doc *models.Document) bool {
	return !doc.IsDeleted && doc.ScanStatus != models.ScanStatusInfected &&
		doc.Classification != models.ClassificationConfidential
}

// OpenShare vérifie le mot de passe et délivre un ticket court pour l'aperçu et le téléchargement.
func (s *ShareService) OpenShare(ctx context.Context, token, password, ip, userAgent string) (*PublicShareInfo, error) {
	share, doc, err := s.availableShare(ctx, token)
	if err != nil {
		return nil, err
	}
	if !s.ValidatePassword(share, password) {
		s.logAccess(ctx, share.ID, ip, userAgent, "access", false, "invalid password")
		return nil, ErrLinkPassword
	}
	ticket, err := signTicket("share", share.Token+share.PasswordHash, shareTicketTTL, share.ID)
	if err != nil {
		return nil, err
	}
	s.logAccess(ctx, share.ID, ip, userAgent, "access", true, "")
	info := &PublicShareInfo{
		Title: doc.Title, FileName: doc.FileName, MimeType: doc.MimeType, Size: doc.Size,
		CanPreview:  s.HasPermission(share, "preview", "download"),
		CanDownload: s.HasPermission(share, "download"),
		ExpiresAt:   share.ExpiresAt, Ticket: ticket,
	}
	if share.MaxDownloads > 0 {
		left := share.MaxDownloads - share.DownloadCount
		info.DownloadsLeft = &left
	}
	return info, nil
}

// ShareContent ouvre le fichier d'un lien à partir d'un ticket délivré par OpenShare.
func (s *ShareService) ShareContent(ctx context.Context, token, ticket string, download bool) (io.ReadCloser, string, string, error) {
	share, doc, err := s.availableShare(ctx, token)
	if err != nil {
		return nil, "", "", err
	}
	var id uint
	if err := readTicket(ticket, "share", share.Token+share.PasswordHash, &id); err != nil || id != share.ID {
		return nil, "", "", errTicketInvalid
	}
	if download {
		if !s.HasPermission(share, "download") {
			return nil, "", "", errors.New("téléchargement non autorisé par ce lien")
		}
		return s.DownloadFile(ctx, share)
	}
	if !s.HasPermission(share, "preview", "download") {
		return nil, "", "", errors.New("aperçu non autorisé par ce lien")
	}
	reader, mime, err := s.PreviewFile(ctx, share)
	return reader, mime, doc.FileName, err
}

type PublicDepositInfo struct {
	Title         string     `json:"title"`
	Description   string     `json:"description,omitempty"`
	MaxFileSizeMB int        `json:"max_file_size_mb"`
	Remaining     int        `json:"remaining"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	Ticket        string     `json:"ticket"`
}

type DepositUpload struct {
	URL    string            `json:"url"`
	Fields map[string]string `json:"fields"`
	Ticket string            `json:"upload_ticket"`
}

type depositObject struct {
	RequestID uint   `json:"r"`
	Key       string `json:"k"`
	FileName  string `json:"n"`
	MimeType  string `json:"m"`
	Size      int64  `json:"s"`
}

// activeRequest retourne une demande de dépôt ouverte et le nombre de places restantes.
func (s *ShareService) activeRequest(ctx context.Context, token string) (*models.FileRequest, int, error) {
	fr, err := s.repo.GetFileRequestByToken(ctx, token)
	if err != nil || !fr.IsActive || (fr.ExpiresAt != nil && fr.ExpiresAt.Before(time.Now())) {
		return nil, 0, ErrLinkUnavailable
	}
	count, err := s.repo.CountUploadsForRequest(ctx, fr.ID)
	if err != nil {
		return nil, 0, err
	}
	return fr, max(fr.MaxFiles-int(count), 0), nil
}

func checkRequestPassword(fr *models.FileRequest, password string) error {
	if fr.PasswordHash != "" && !utilsVerify(password, fr.PasswordHash) {
		return ErrLinkPassword
	}
	return nil
}

func (s *ShareService) OpenDeposit(ctx context.Context, token, password string) (*PublicDepositInfo, error) {
	fr, remaining, err := s.activeRequest(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := checkRequestPassword(fr, password); err != nil {
		return nil, err
	}
	ticket, err := signTicket("deposit", fr.Token+fr.PasswordHash, depositTicketTTL, fr.ID)
	if err != nil {
		return nil, err
	}
	return &PublicDepositInfo{
		Title: fr.Title, Description: fr.Description, MaxFileSizeMB: fr.MaxFileSizeMB,
		Remaining: remaining, ExpiresAt: fr.ExpiresAt, Ticket: ticket,
	}, nil
}

// PrepareDeposit autorise l'envoi direct d'un fichier de taille connue vers le stockage.
func (s *ShareService) PrepareDeposit(ctx context.Context, token, ticket, fileName, mimeType string, size int64) (*DepositUpload, error) {
	fr, remaining, err := s.activeRequest(ctx, token)
	if err != nil {
		return nil, err
	}
	var id uint
	if err := readTicket(ticket, "deposit", fr.Token+fr.PasswordHash, &id); err != nil || id != fr.ID {
		return nil, errTicketInvalid
	}
	fileName = strings.TrimSpace(fileName)
	if remaining == 0 {
		return nil, errors.New("le nombre maximal de fichiers est atteint")
	}
	if fileName == "" || len([]rune(fileName)) > 255 {
		return nil, errors.New("nom de fichier invalide (255 caractères au maximum)")
	}
	if size <= 0 {
		return nil, errors.New("fichier vide")
	}
	if size > int64(min(fr.MaxFileSizeMB, MaxDepositFileMB))<<20 {
		return nil, fmt.Errorf("fichier trop volumineux (%d Mo au maximum)", fr.MaxFileSizeMB)
	}
	if err := ValidateAnonymousDeposit(fileName); err != nil {
		return nil, errors.New("ce type de fichier n'est pas accepté en dépôt public")
	}
	if mimeType == "" || len(mimeType) > 128 {
		mimeType = "application/octet-stream"
	}
	if !allowedDepositType(fr, mimeType) {
		return nil, errors.New("ce type de fichier n'est pas accepté par cette demande")
	}
	object := depositObject{
		RequestID: fr.ID, FileName: fileName, MimeType: mimeType, Size: size,
		Key: fmt.Sprintf("file-requests/%d/%s", fr.ID, config.NewArchiveObjectName(fileName)),
	}
	url, fields, err := config.PresignUploadForm(ctx, s.bucket, object.Key, mimeType, size, uploadTicketTTL)
	if err != nil {
		return nil, err
	}
	uploadTicket, err := signTicket("deposit-upload", fr.Token, uploadTicketTTL, object)
	if err != nil {
		return nil, err
	}
	return &DepositUpload{URL: url, Fields: fields, Ticket: uploadTicket}, nil
}

// CompleteDeposit enregistre un fichier effectivement reçu par le stockage.
func (s *ShareService) CompleteDeposit(ctx context.Context, token, uploadTicket, ip string) (*models.FileRequestUpload, error) {
	fr, _, err := s.activeRequest(ctx, token)
	if err != nil {
		return nil, err
	}
	var object depositObject
	if err := readTicket(uploadTicket, "deposit-upload", fr.Token, &object); err != nil || object.RequestID != fr.ID {
		return nil, errTicketInvalid
	}
	size, _, err := config.StatObject(ctx, s.bucket, object.Key)
	if err != nil || size != object.Size {
		return nil, errors.New("le fichier n'a pas été reçu en entier : recommencez")
	}
	upload, created, err := s.recordDeposit(ctx, fr, object, ip)
	if err != nil {
		if errors.Is(err, errDepositFull) {
			_ = config.RemoveObject(ctx, s.bucket, object.Key)
		}
		return nil, err
	}
	if created != nil {
		s.afterDeposit(ctx, fr, created)
	}
	return upload, nil
}

// CleanupAbandonedDeposits supprime les fichiers envoyés mais jamais enregistrés.
func (s *ShareService) CleanupAbandonedDeposits(ctx context.Context) int {
	if s.minioClient == nil {
		return 0
	}
	removed := 0
	for object := range s.minioClient.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: "file-requests/", Recursive: true}) {
		if object.Err != nil {
			log.Printf("deposit cleanup: %v", object.Err)
			break
		}
		if time.Since(object.LastModified) < 24*time.Hour {
			continue
		}
		used, err := s.repo.ObjectInUse(ctx, s.bucket, object.Key)
		if err != nil || used {
			continue
		}
		if config.RemoveObject(ctx, s.bucket, object.Key) == nil {
			removed++
		}
	}
	return removed
}
