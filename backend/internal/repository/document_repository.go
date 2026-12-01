package repository

import (
	"strings"
	"time"

	"archiflow/backend/internal/models"

	"gorm.io/gorm"
)

type DocumentRepository struct {
	db *gorm.DB
}

func NewDocumentRepository(db *gorm.DB) *DocumentRepository {
	return &DocumentRepository{db: db}
}

func (r *DocumentRepository) Create(d *models.Document) error {
	return r.db.Create(d).Error
}

func (r *DocumentRepository) UpdateOCRText(id uint, text string) error {
	return r.db.Model(&models.Document{}).Where("id = ?", id).Update("ocr_text", text).Error
}

func (r *DocumentRepository) FindByID(id uint) (*models.Document, error) {
	var d models.Document
	if err := r.db.Where("is_deleted = ?", false).First(&d, id).Error; err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *DocumentRepository) ListByOwner(ownerID uint, folderID *uint, admin bool) ([]models.Document, error) {
	var rows []models.Document
	q := r.db.Where("is_deleted = ?", false)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	if folderID == nil {
		q = q.Where("folder_id IS NULL")
	} else {
		q = q.Where("folder_id = ?", *folderID)
	}
	return rows, q.Order("created_at DESC").Find(&rows).Error
}

func (r *DocumentRepository) UpdateFields(id uint, fields map[string]any) error {
	return r.db.Model(&models.Document{}).Where("id = ?", id).Updates(fields).Error
}

func (r *DocumentRepository) Update(d *models.Document) error {
	return r.db.Save(d).Error
}

func (r *DocumentRepository) ListSharedDocumentIDs(userID uint) ([]uint, error) {
	var ids []uint
	err := r.db.Table("document_shares").
		Where("shared_with_id = ? AND active = ?", userID, true).
		Pluck("document_id", &ids).Error
	return ids, err
}

func (r *DocumentRepository) SoftDelete(id uint, ownerID uint, admin bool) error {
	q := r.db.Model(&models.Document{}).Where("id = ? AND is_deleted = ?", id, false)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	return q.Update("is_deleted", true).Error
}

func (r *DocumentRepository) HardDelete(id uint, ownerID uint, admin bool) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var d models.Document
		q := tx.Where("id = ? AND is_deleted = ?", id, true)
		if !admin {
			q = q.Where("owner_id = ?", ownerID)
		}
		if err := q.First(&d).Error; err != nil {
			return err
		}

		// FK dures (document_shares, workflow_instances) + orphelins sans contrainte.
		if err := tx.Exec(
			`DELETE FROM workflow_approvals WHERE instance_id IN (SELECT id FROM workflow_instances WHERE document_id = ?)`,
			id,
		).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.WorkflowInstance{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.DocumentShare{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.ExternalShare{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.DocumentComment{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.DocumentVersion{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.DocumentTagLink{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.DocumentFavorite{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.LegalHold{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&models.FileRequestUpload{}).Error; err != nil {
			return err
		}
		// Références optionnelles : on détache plutôt que supprimer l'historique.
		_ = tx.Exec(`UPDATE sftp_ingest_events SET document_id = NULL WHERE document_id = ?`, id).Error
		_ = tx.Exec(`UPDATE upload_sessions SET document_id = NULL WHERE document_id = ?`, id).Error

		res := tx.Delete(&d)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func (r *DocumentRepository) SoftDeleteByFolderIDs(folderIDs []uint, ownerID uint, admin bool) (int64, error) {
	if len(folderIDs) == 0 {
		return 0, nil
	}
	q := r.db.Model(&models.Document{}).
		Where("folder_id IN ? AND is_deleted = ?", folderIDs, false)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	res := q.Update("is_deleted", true)
	return res.RowsAffected, res.Error
}

// OwnerHasLockedOrValidatingFile true si fichier même nom EN_VALIDATION ou verrouillé.
func (r *DocumentRepository) OwnerHasLockedOrValidatingFile(ownerID uint, fileName string) (bool, error) {
	var n int64
	err := r.db.Model(&models.Document{}).
		Where("owner_id = ? AND is_deleted = ? AND file_name = ?", ownerID, false, fileName).
		Where("status = ? OR locked_by_id IS NOT NULL", models.DocumentStatusValidation).
		Count(&n).Error
	return n > 0, err
}

func (r *DocumentRepository) ListTrash(ownerID uint, admin bool, limit int) ([]models.Document, error) {
	var rows []models.Document
	q := r.db.Where("is_deleted = ?", true)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	if limit <= 0 {
		limit = 100
	}
	return rows, q.Order("updated_at DESC").Limit(limit).Find(&rows).Error
}

func (r *DocumentRepository) Restore(id uint, ownerID uint, admin bool) error {
	q := r.db.Model(&models.Document{}).Where("id = ? AND is_deleted = ?", id, true)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	return q.Update("is_deleted", false).Error
}

func (r *DocumentRepository) Search(ownerID uint, admin bool, query string, limit int) ([]models.Document, error) {
	return r.search(ownerID, admin, query, limit, false)
}

func (r *DocumentRepository) SearchFullText(ownerID uint, admin bool, query string, limit int) ([]models.Document, error) {
	return r.search(ownerID, admin, query, limit, true)
}

func (r *DocumentRepository) search(ownerID uint, admin bool, query string, limit int, fullText bool) ([]models.Document, error) {
	var rows []models.Document
	q := r.db.Where("is_deleted = ?", false)
	if !admin {
		q = q.Where(
			`(owner_id = ? OR id IN (SELECT document_id FROM document_shares WHERE shared_with_id = ?))`,
			ownerID, ownerID,
		)
	}
	if fullText {
		tsQuery := strings.TrimSpace(query)
		if tsQuery == "" {
			return rows, nil
		}
		q = q.Where(
			`to_tsvector('french', coalesce(title,'') || ' ' || coalesce(description,'') || ' ' || coalesce(file_name,'') || ' ' || coalesce(ocr_text,''))
			@@ plainto_tsquery('french', ?)`,
			tsQuery,
		)
	} else {
		pattern := "%" + query + "%"
		q = q.Where(
			`(title ILIKE ? OR description ILIKE ? OR file_name ILIKE ? OR category ILIKE ? OR ocr_text ILIKE ?
			OR id IN (
				SELECT dtl.document_id FROM document_tag_links dtl
				JOIN document_tags dt ON dt.id = dtl.tag_id
				WHERE dt.name ILIKE ?
			))`,
			pattern, pattern, pattern, pattern, pattern, pattern,
		)
	}
	if limit <= 0 {
		limit = 50
	}
	return rows, q.Order("updated_at DESC").Limit(limit).Find(&rows).Error
}

func (r *DocumentRepository) ListRecent(ownerID uint, admin bool, limit int) ([]models.Document, error) {
	var rows []models.Document
	q := r.db.Where("is_deleted = ?", false)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	if limit <= 0 {
		limit = 20
	}
	return rows, q.Order("updated_at DESC").Limit(limit).Find(&rows).Error
}

func (r *DocumentRepository) CountActive(ownerID uint, admin bool) (int64, error) {
	var n int64
	q := r.db.Model(&models.Document{}).Where("is_deleted = ?", false)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	return n, q.Count(&n).Error
}

func (r *DocumentRepository) SetLock(id uint, userID uint) error {
	now := time.Now()
	return r.db.Model(&models.Document{}).Where("id = ? AND is_deleted = ?", id, false).
		Updates(map[string]any{
			"locked_by_id": userID,
			"locked_at":    &now,
		}).Error
}

func (r *DocumentRepository) ClearLock(id uint) error {
	return r.db.Model(&models.Document{}).Where("id = ?", id).
		Updates(map[string]any{
			"locked_by_id": nil,
			"locked_at":    nil,
		}).Error
}

func (r *DocumentRepository) FindByIDIncludeDeleted(id uint) (*models.Document, error) {
	var d models.Document
	if err := r.db.First(&d, id).Error; err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *DocumentRepository) CountTrash(ownerID uint, admin bool) (int64, error) {
	var n int64
	q := r.db.Model(&models.Document{}).Where("is_deleted = ?", true)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	return n, q.Count(&n).Error
}

// SumSizeByOwner returns total bytes stored for a user (non-deleted documents).
func (r *DocumentRepository) SumSizeByOwner(ownerID uint) (int64, error) {
	var total int64
	err := r.db.Model(&models.Document{}).
		Where("owner_id = ? AND is_deleted = ?", ownerID, false).
		Select("COALESCE(SUM(size), 0)").
		Scan(&total).Error
	return total, err
}

// Cursor pagination helpers (keyset pagination on created_at DESC, id DESC)

type Cursor struct {
	CreatedAt string `json:"created_at"`
	ID        uint   `json:"id"`
}

func (r *DocumentRepository) ListByOwnerCursor(ownerID uint, folderID *uint, admin bool, limit int, cursor *Cursor) ([]models.Document, *Cursor, error) {
	var rows []models.Document
	q := r.db.Where("is_deleted = ?", false)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	if folderID == nil {
		q = q.Where("folder_id IS NULL")
	} else {
		q = q.Where("folder_id = ?", *folderID)
	}
	if cursor != nil && cursor.ID > 0 {
		q = q.Where("(created_at, id) < (?, ?)", cursor.CreatedAt, cursor.ID)
	}
	if limit <= 0 {
		limit = 50
	}
	err := q.Order("created_at DESC, id DESC").Limit(limit + 1).Find(&rows).Error
	if err != nil {
		return nil, nil, err
	}
	var nextCursor *Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		nextCursor = &Cursor{CreatedAt: last.CreatedAt.UTC().Format(time.RFC3339Nano), ID: last.ID}
	}
	return rows, nextCursor, nil
}

func (r *DocumentRepository) ListTrashCursor(ownerID uint, admin bool, limit int, cursor *Cursor) ([]models.Document, *Cursor, error) {
	var rows []models.Document
	q := r.db.Where("is_deleted = ?", true)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	if cursor != nil && cursor.ID > 0 {
		q = q.Where("(updated_at, id) < (?, ?)", cursor.CreatedAt, cursor.ID)
	}
	if limit <= 0 {
		limit = 50
	}
	err := q.Order("updated_at DESC, id DESC").Limit(limit + 1).Find(&rows).Error
	if err != nil {
		return nil, nil, err
	}
	var nextCursor *Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		nextCursor = &Cursor{CreatedAt: last.UpdatedAt.UTC().Format(time.RFC3339Nano), ID: last.ID}
	}
	return rows, nextCursor, nil
}

func (r *DocumentRepository) ListRecentCursor(ownerID uint, admin bool, limit int, cursor *Cursor) ([]models.Document, *Cursor, error) {
	var rows []models.Document
	q := r.db.Where("is_deleted = ?", false)
	if !admin {
		q = q.Where("owner_id = ?", ownerID)
	}
	if cursor != nil && cursor.ID > 0 {
		q = q.Where("(updated_at, id) < (?, ?)", cursor.CreatedAt, cursor.ID)
	}
	if limit <= 0 {
		limit = 20
	}
	err := q.Order("updated_at DESC, id DESC").Limit(limit + 1).Find(&rows).Error
	if err != nil {
		return nil, nil, err
	}
	var nextCursor *Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		nextCursor = &Cursor{CreatedAt: last.UpdatedAt.UTC().Format(time.RFC3339Nano), ID: last.ID}
	}
	return rows, nextCursor, nil
}

func (r *DocumentRepository) SearchCursor(ownerID uint, admin bool, query string, limit int, cursor *Cursor, fullText bool) ([]models.Document, *Cursor, error) {
	var rows []models.Document
	q := r.db.Where("is_deleted = ?", false)
	if !admin {
		q = q.Where(
			`(owner_id = ? OR id IN (SELECT document_id FROM document_shares WHERE shared_with_id = ?))`,
			ownerID, ownerID,
		)
	}
	if fullText {
		tsQuery := strings.TrimSpace(query)
		if tsQuery != "" {
			q = q.Where(
				`to_tsvector('french', coalesce(title,'') || ' ' || coalesce(description,'') || ' ' || coalesce(file_name,'') || ' ' || coalesce(ocr_text,''))
				@@ plainto_tsquery('french', ?)`,
				tsQuery,
			)
		}
	} else {
		pattern := "%" + query + "%"
		q = q.Where(
			`(title ILIKE ? OR description ILIKE ? OR file_name ILIKE ? OR category ILIKE ? OR ocr_text ILIKE ?
			OR id IN (
				SELECT dtl.document_id FROM document_tag_links dtl
				JOIN document_tags dt ON dt.id = dtl.tag_id
				WHERE dt.name ILIKE ?
			))`,
			pattern, pattern, pattern, pattern, pattern, pattern,
		)
	}
	if cursor != nil && cursor.ID > 0 {
		q = q.Where("(updated_at, id) < (?, ?)", cursor.CreatedAt, cursor.ID)
	}
	if limit <= 0 {
		limit = 50
	}
	err := q.Order("updated_at DESC, id DESC").Limit(limit + 1).Find(&rows).Error
	if err != nil {
		return nil, nil, err
	}
	var nextCursor *Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		nextCursor = &Cursor{CreatedAt: last.UpdatedAt.UTC().Format(time.RFC3339Nano), ID: last.ID}
	}
	return rows, nextCursor, nil
}

// ObjectKeys liste les objets (document et versions) stockés dans un bucket.
func (r *DocumentRepository) ObjectKeys(documentID uint, bucket string) ([]string, error) {
	var keys []string
	err := r.db.Raw(`SELECT minio_object_name FROM documents WHERE id = ? AND minio_bucket = ? AND minio_object_name <> ''
		UNION SELECT minio_object_name FROM document_versions WHERE document_id = ? AND minio_bucket = ? AND minio_object_name <> ''`,
		documentID, bucket, documentID, bucket).Scan(&keys).Error
	return keys, err
}

// ObjectReferenced indique si un document ou une version utilise encore l'objet.
func (r *DocumentRepository) ObjectReferenced(bucket, key string) (bool, error) {
	var n int64
	err := r.db.Raw(`SELECT (SELECT COUNT(*) FROM documents WHERE minio_bucket = ? AND minio_object_name = ?)
		+ (SELECT COUNT(*) FROM document_versions WHERE minio_bucket = ? AND minio_object_name = ?)`,
		bucket, key, bucket, key).Scan(&n).Error
	return n > 0, err
}

// CountProtectedInFolders compte les documents qu'une suppression de dossier ne doit pas emporter
// (en cours de validation ou sous conservation légale).
func (r *DocumentRepository) CountProtectedInFolders(folderIDs []uint) (int64, error) {
	var n int64
	err := r.db.Model(&models.Document{}).
		Where("folder_id IN ? AND is_deleted = ?", folderIDs, false).
		Where("status = ? OR id IN (SELECT document_id FROM legal_holds WHERE released_at IS NULL)", models.DocumentStatusValidation).
		Count(&n).Error
	return n, err
}
