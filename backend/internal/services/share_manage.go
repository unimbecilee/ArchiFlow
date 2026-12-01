package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/utils"
)

// Gestion des liens et des demandes de dépôt par leur propriétaire.

var errDepositFull = errors.New("le nombre maximal de fichiers est atteint")

func utilsVerify(password, hash string) bool { return utils.VerifyPassword(password, hash) }

type ShareView struct {
	models.ExternalShare
	DocumentTitle string `json:"document_title"`
	FileName      string `json:"file_name"`
	HasPassword   bool   `json:"has_password"`
	Available     bool   `json:"available"`
}

func (s *ShareService) ListShareViews(ctx context.Context, ownerID uint, admin bool) ([]ShareView, error) {
	shares, err := s.repo.ListExternalShares(ctx, ownerID, admin)
	if err != nil {
		return nil, err
	}
	out := make([]ShareView, 0, len(shares))
	for _, share := range shares {
		view := ShareView{ExternalShare: share, HasPassword: share.PasswordHash != ""}
		if doc, err := s.repo.GetDocumentByID(ctx, share.DocumentID); err == nil {
			view.DocumentTitle, view.FileName = doc.Title, doc.FileName
			view.Available = externallyShareable(doc) &&
				(share.ExpiresAt == nil || share.ExpiresAt.After(time.Now())) &&
				(share.MaxDownloads == 0 || share.DownloadCount < share.MaxDownloads)
		}
		out = append(out, view)
	}
	return out, nil
}

type FileRequestView struct {
	models.FileRequest
	Uploads     int64 `json:"uploads"`
	HasPassword bool  `json:"has_password"`
}

func (s *ShareService) ListFileRequests(ctx context.Context, ownerID uint) ([]FileRequestView, error) {
	rows, err := s.repo.ListFileRequests(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	out := make([]FileRequestView, 0, len(rows))
	for _, fr := range rows {
		count, err := s.repo.CountUploadsForRequest(ctx, fr.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, FileRequestView{FileRequest: fr, Uploads: count, HasPassword: fr.PasswordHash != ""})
	}
	return out, nil
}

func (s *ShareService) ownedFileRequest(ctx context.Context, id, userID uint, admin bool) (*models.FileRequest, error) {
	fr, err := s.repo.GetFileRequestByID(ctx, id)
	if err != nil || (!admin && fr.OwnerID != userID) {
		return nil, errors.New("demande de dépôt introuvable")
	}
	return fr, nil
}

func (s *ShareService) CloseFileRequest(ctx context.Context, id, userID uint, admin bool) error {
	fr, err := s.ownedFileRequest(ctx, id, userID, admin)
	if err != nil {
		return err
	}
	return s.repo.DeactivateFileRequest(ctx, fr.ID)
}

func (s *ShareService) FileRequestUploads(ctx context.Context, id, userID uint, admin bool) ([]models.FileRequestUpload, error) {
	fr, err := s.ownedFileRequest(ctx, id, userID, admin)
	if err != nil {
		return nil, err
	}
	return s.repo.ListFileRequestUploads(ctx, fr.ID)
}

// recordDeposit crée le document et la trace du dépôt sous verrou : deux dépôts simultanés ne
// peuvent pas dépasser la limite. Un second appel pour le même fichier ne crée rien.
func (s *ShareService) recordDeposit(ctx context.Context, fr *models.FileRequest, object depositObject, ip string) (*models.FileRequestUpload, *models.Document, error) {
	doc := &models.Document{
		OwnerID: fr.OwnerID, FolderID: fr.FolderID, Title: object.FileName, FileName: object.FileName,
		MimeType: object.MimeType, Size: object.Size, MinioBucket: s.bucket, MinioObjectName: object.Key,
		Status: models.DocumentStatusDraft, Classification: models.ClassificationInternal,
		ScanStatus: models.ScanStatusPending, CreatedByID: fr.OwnerID, ModifiedByID: fr.OwnerID,
	}
	upload := &models.FileRequestUpload{
		FileRequestID: fr.ID, FileName: object.FileName, Size: object.Size, MimeType: object.MimeType,
		UploadedBy: ip, UploadedAt: time.Now(),
	}
	existing, err := s.repo.RecordDeposit(ctx, fr, doc, upload)
	if err != nil {
		return nil, nil, err
	}
	if existing != nil {
		return existing, nil, nil
	}
	if upload.ID == 0 {
		return nil, nil, errDepositFull
	}
	return upload, doc, nil
}

func (s *ShareService) afterDeposit(ctx context.Context, fr *models.FileRequest, doc *models.Document) {
	enqueueDeposit(ctx, s, doc)
	if fr.NotifyOnUpload && s.notifier != nil {
		_ = s.notifier.Send(fr.OwnerID, "DEPOSIT", "Nouveau fichier déposé",
			fmt.Sprintf("« %s » a été déposé via votre demande « %s »", doc.FileName, fr.Title),
			fmt.Sprintf("/documents/%d", doc.ID))
	}
}

// validateSharePermissions limite un lien public à l'aperçu et au téléchargement.
func validateSharePermissions(perms []string) ([]string, error) {
	if len(perms) == 0 {
		return []string{"preview", "download"}, nil
	}
	for _, p := range perms {
		if p != "preview" && p != "download" && p != "watermark" {
			return nil, fmt.Errorf("permission inconnue : %s", p)
		}
	}
	return perms, nil
}

func marshalPermissions(perms []string) string {
	raw, _ := json.Marshal(perms)
	return string(raw)
}
