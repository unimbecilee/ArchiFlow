package repository

import (
	"context"

	"archiflow/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ShareRepository struct {
	db *gorm.DB
}

func NewShareRepository(db *gorm.DB) *ShareRepository {
	return &ShareRepository{db: db}
}

func (r *ShareRepository) CreateExternalShare(ctx context.Context, share *models.ExternalShare) error {
	return r.db.WithContext(ctx).Create(share).Error
}

func (r *ShareRepository) GetExternalShareByToken(ctx context.Context, token string) (*models.ExternalShare, error) {
	var share models.ExternalShare
	err := r.db.WithContext(ctx).Where("token = ?", token).First(&share).Error
	return &share, err
}

func (r *ShareRepository) GetExternalShareByID(ctx context.Context, id uint) (*models.ExternalShare, error) {
	var share models.ExternalShare
	err := r.db.WithContext(ctx).First(&share, id).Error
	return &share, err
}

func (r *ShareRepository) UpdateExternalShare(ctx context.Context, share *models.ExternalShare) error {
	return r.db.WithContext(ctx).Save(share).Error
}

func (r *ShareRepository) ListExternalShares(ctx context.Context, ownerID uint, admin bool) ([]models.ExternalShare, error) {
	var shares []models.ExternalShare
	q := r.db.WithContext(ctx).Where("is_active = ?", true)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	err := q.Order("created_at DESC").Find(&shares).Error
	return shares, err
}

func (r *ShareRepository) CreateShareAccessLog(ctx context.Context, l *models.ShareAccessLog) error {
	return r.db.WithContext(ctx).Create(l).Error
}

func (r *ShareRepository) GetDocumentByID(ctx context.Context, id uint) (*models.Document, error) {
	var doc models.Document
	err := r.db.WithContext(ctx).First(&doc, id).Error
	return &doc, err
}

func (r *ShareRepository) CreateDocumentRecord(ctx context.Context, doc *models.Document) error {
	return r.db.WithContext(ctx).Create(doc).Error
}

func (r *ShareRepository) CreateFileRequest(ctx context.Context, fr *models.FileRequest) error {
	return r.db.WithContext(ctx).Create(fr).Error
}

func (r *ShareRepository) GetFileRequestByToken(ctx context.Context, token string) (*models.FileRequest, error) {
	var fr models.FileRequest
	err := r.db.WithContext(ctx).Where("token = ? AND is_active = ?", token, true).First(&fr).Error
	return &fr, err
}

func (r *ShareRepository) CountUploadsForRequest(ctx context.Context, requestID uint) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&models.FileRequestUpload{}).Where("file_request_id = ?", requestID).Count(&count).Error
	return count, err
}

func (r *ShareRepository) CreateFileRequestUpload(ctx context.Context, upload *models.FileRequestUpload) error {
	return r.db.WithContext(ctx).Create(upload).Error
}

// CountDownload incrémente le compteur si la limite n'est pas atteinte.
func (r *ShareRepository) CountDownload(ctx context.Context, id uint) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.ExternalShare{}).
		Where("id = ? AND (max_downloads = 0 OR download_count < max_downloads)", id).
		UpdateColumn("download_count", gorm.Expr("download_count + 1"))
	return res.RowsAffected == 1, res.Error
}

func (r *ShareRepository) ListFileRequests(ctx context.Context, ownerID uint) ([]models.FileRequest, error) {
	var rows []models.FileRequest
	err := r.db.WithContext(ctx).Where("owner_id = ? AND is_active = ?", ownerID, true).
		Order("created_at DESC").Find(&rows).Error
	return rows, err
}

func (r *ShareRepository) GetFileRequestByID(ctx context.Context, id uint) (*models.FileRequest, error) {
	var fr models.FileRequest
	err := r.db.WithContext(ctx).First(&fr, id).Error
	return &fr, err
}

func (r *ShareRepository) DeactivateFileRequest(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Model(&models.FileRequest{}).Where("id = ?", id).Update("is_active", false).Error
}

func (r *ShareRepository) ListFileRequestUploads(ctx context.Context, requestID uint) ([]models.FileRequestUpload, error) {
	var rows []models.FileRequestUpload
	err := r.db.WithContext(ctx).Where("file_request_id = ?", requestID).Order("uploaded_at DESC").Find(&rows).Error
	return rows, err
}

func (r *ShareRepository) FolderOwnedBy(ctx context.Context, folderID, ownerID uint) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&models.Folder{}).Where("id = ? AND owner_id = ?", folderID, ownerID).Count(&n).Error
	return n == 1, err
}

func (r *ShareRepository) ObjectInUse(ctx context.Context, bucket, key string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Raw(`SELECT (SELECT COUNT(*) FROM documents WHERE minio_bucket = ? AND minio_object_name = ?)
		+ (SELECT COUNT(*) FROM document_versions WHERE minio_bucket = ? AND minio_object_name = ?)`,
		bucket, key, bucket, key).Scan(&n).Error
	return n > 0, err
}

func (r *ShareRepository) SetScanStatus(ctx context.Context, documentID uint, status string) error {
	return r.db.WithContext(ctx).Model(&models.Document{}).Where("id = ?", documentID).Update("scan_status", status).Error
}

// RecordDeposit crée document et trace sous verrou de la demande. Renvoie la trace existante si le
// fichier est déjà enregistré ; laisse upload.ID à zéro si la demande est complète.
func (r *ShareRepository) RecordDeposit(ctx context.Context, fr *models.FileRequest, doc *models.Document, upload *models.FileRequestUpload) (*models.FileRequestUpload, error) {
	var existing *models.FileRequestUpload
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked models.FileRequest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, fr.ID).Error; err != nil {
			return err
		}
		var previous models.Document
		if err := tx.Where("minio_bucket = ? AND minio_object_name = ?", doc.MinioBucket, doc.MinioObjectName).
			Limit(1).Find(&previous).Error; err != nil {
			return err
		}
		if previous.ID != 0 {
			var row models.FileRequestUpload
			if err := tx.Where("document_id = ?", previous.ID).First(&row).Error; err != nil {
				return err
			}
			existing = &row
			return nil
		}
		var count int64
		if err := tx.Model(&models.FileRequestUpload{}).Where("file_request_id = ?", fr.ID).Count(&count).Error; err != nil {
			return err
		}
		if int(count) >= locked.MaxFiles {
			return nil
		}
		if err := tx.Create(doc).Error; err != nil {
			return err
		}
		upload.DocumentID = &doc.ID
		return tx.Create(upload).Error
	})
	return existing, err
}
