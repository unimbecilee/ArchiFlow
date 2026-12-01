package handlers

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"archiflow/backend/internal/config"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/services"
	"archiflow/backend/internal/utils"

	"github.com/labstack/echo/v4"
)

type DocumentHandler struct {
	documentService      *services.DocumentService
	collaborationService *services.CollaborationService
	policyService        *services.PolicyService
	auditService         *services.AuditService
	consultations        ConsultationRecorder
}

// ConsultationRecorder enregistre qu'un approbateur a ouvert ou téléchargé un document en validation.
type ConsultationRecorder interface {
	RecordConsultation(docID, userID uint, role, kind string)
}

// SetConsultationRecorder branche le moteur de workflow (preuve de consultation côté serveur).
func (h *DocumentHandler) SetConsultationRecorder(r ConsultationRecorder) { h.consultations = r }

func (h *DocumentHandler) recordConsultation(c echo.Context, docID uint, kind string) {
	if h.consultations == nil {
		return
	}
	if userID, err := userIDFromContext(c); err == nil {
		h.consultations.RecordConsultation(docID, userID, roleFromContext(c), kind)
	}
}

func NewDocumentHandler(
	documentService *services.DocumentService,
	collaborationService *services.CollaborationService,
	policyService *services.PolicyService,
	auditService *services.AuditService,
) *DocumentHandler {
	return &DocumentHandler{
		documentService:      documentService,
		collaborationService: collaborationService,
		policyService:        policyService,
		auditService:         auditService,
	}
}

func contentErrorStatus(err error) int {
	switch {
	case errors.Is(err, services.ErrScanPending):
		return http.StatusLocked
	case errors.Is(err, services.ErrScanInfected):
		return http.StatusForbidden
	case errors.Is(err, services.ErrStorageMissing):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

func (h *DocumentHandler) ensureDocAccess(c echo.Context, docID uint) error {
	return h.ensureDocPolicy(c, docID, services.ActionRead)
}

func (h *DocumentHandler) ensureDocPolicy(c echo.Context, docID uint, action string) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	role := roleFromContext(c)
	if h.policyService != nil {
		if err := h.policyService.EnsureCan(userID, role, docID, action); err != nil {
			return echo.NewHTTPError(http.StatusForbidden, "acces refuse (role, partage ou politique de securite)")
		}
		return nil
	}
	if h.collaborationService == nil {
		return nil
	}
	ok, _, err := h.collaborationService.CanAccess(docID, userID, role)
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "document not found")
	}
	if !ok {
		return echo.NewHTTPError(http.StatusForbidden, "forbidden")
	}
	return nil
}

func parseFolderIDQuery(c echo.Context) *uint {
	raw := c.QueryParam("folder_id")
	if raw == "" || raw == "null" || raw == "0" {
		return nil
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return nil
	}
	u := uint(id)
	return &u
}

func parseCursorQuery(c echo.Context) *repository.Cursor {
	idStr := c.QueryParam("cursor_id")
	tsStr := c.QueryParam("cursor_created_at")
	if idStr == "" || tsStr == "" {
		return nil
	}
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		return nil
	}
	return &repository.Cursor{CreatedAt: tsStr, ID: uint(id)}
}

func parseLimitQuery(c echo.Context, def int) int {
	raw := c.QueryParam("limit")
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return def
	}
	if v > 200 {
		return 200
	}
	return v
}

func documentToView(d models.Document) map[string]any {
	return map[string]any{
		"id":                     d.ID,
		"titre":                  d.Title,
		"title":                  d.Title,
		"description":            d.Description,
		"date_creation":          d.CreatedAt,
		"derniere_modification":  d.UpdatedAt,
		"taille":                 d.Size,
		"taille_formatee":        services.FormatFileSize(d.Size),
		"type_document":          d.Category,
		"categorie":              d.Category,
		"dossier_id":             d.FolderID,
		"folder_id":              d.FolderID,
		"minio_url":              d.MinioURL,
		"mime_type":              d.MimeType,
		"file_name":              d.FileName,
		"status":                 d.Status,
		"current_version_number": d.CurrentVersionNumber,
		"rejected_at_version":    d.RejectedAtVersion,
		"previewable":            services.IsPreviewableMime(d.MimeType),
		"editable":               services.IsEditableDocument(d.MimeType, d.FileName),
		"office_editable":        services.IsOfficeDocument(d.MimeType, d.FileName),
		"classification":         d.Classification,
		"department":             d.Department,
		"owner_id":               d.OwnerID,
		"locked_by_id":           d.LockedByID,
		"locked_at":              d.LockedAt,
		"is_locked":              d.LockedByID != nil,
		"content_sha256":         d.ContentSHA256,
	}
}

func (h *DocumentHandler) documentToViewForUser(c echo.Context, d models.Document) map[string]any {
	view := documentToView(d)
	userID, err := userIDFromContext(c)
	if err != nil {
		view["can_write"] = false
		return view
	}
	role := roleFromContext(c)
	ok, perms, _ := h.collaborationService.CanAccess(d.ID, userID, role)
	canWrite := false
	if ok {
		for _, p := range perms {
			if p == models.PermWrite {
				canWrite = true
				break
			}
		}
	}
	view["can_write"] = canWrite
	view["can_classify"] = ok && (canWrite || role == models.RoleArchivist || models.RoleIsAdmin(role))
	return view
}

// Lock POST /api/documents/:id/lock
func (h *DocumentHandler) Lock(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.documentService.Lock(id, userID, isAdminFromContext(c)); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "message": "document locked"})
}

// Unlock DELETE /api/documents/:id/lock
func (h *DocumentHandler) Unlock(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.documentService.Unlock(id, userID, isAdminFromContext(c)); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "message": "document unlocked"})
}

func (h *DocumentHandler) documentsJSON(docs []models.Document) []map[string]any {
	views := make([]map[string]any, 0, len(docs))
	for _, d := range docs {
		views = append(views, documentToView(d))
	}
	return views
}

func (h *DocumentHandler) documentsJSONForUser(c echo.Context, docs []models.Document) []map[string]any {
	views := make([]map[string]any, 0, len(docs))
	for _, d := range docs {
		views = append(views, h.documentToViewForUser(c, d))
	}
	return views
}

// ListMy GET /api/documents/my
func (h *DocumentHandler) ListMy(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	adminMode := c.QueryParam("admin_mode") == "true"
	cursor := parseCursorQuery(c)
	limit := parseLimitQuery(c, 50)
	docs, nextCursor, err := h.documentService.ListMyCursor(userID, adminMode && hasOrgDocReadAccess(c), parseFolderIDQuery(c), limit, cursor)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	resp := map[string]any{
		"success":   true,
		"documents": h.documentsJSONForUser(c, docs),
		"total":     len(docs),
	}
	if nextCursor != nil {
		resp["next_cursor"] = map[string]any{"cursor_id": nextCursor.ID, "cursor_created_at": nextCursor.CreatedAt}
	}
	return c.JSON(http.StatusOK, resp)
}

// Search GET /api/documents/search?q=
func (h *DocumentHandler) Search(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	q := c.QueryParam("q")
	fullText := c.QueryParam("mode") == "fts" || c.QueryParam("fulltext") == "1"
	limit := parseLimitQuery(c, 50)
	offset := 0
	if raw := c.QueryParam("offset"); raw != "" {
		if n, e := strconv.Atoi(raw); e == nil && n > 0 {
			offset = n
		}
	}
	filters := map[string]string{
		"classification": c.QueryParam("classification"),
		"category":       c.QueryParam("category"),
	}
	docs, total, facets, err := h.documentService.SearchFacets(userID, hasOrgDocReadAccess(c), q, filters, limit, offset)
	if err != nil {
		docs, err = h.documentService.Search(userID, hasOrgDocReadAccess(c), q, fullText)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		}
		total = int64(len(docs))
	}
	resp := map[string]any{
		"success":   true,
		"documents": h.documentsJSONForUser(c, docs),
		"total":     total,
		"query":     q,
		"fulltext":  fullText,
		"facets":    facets,
	}
	return c.JSON(http.StatusOK, resp)
}

// ListRecent GET /api/documents/recent
func (h *DocumentHandler) ListRecent(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	cursor := parseCursorQuery(c)
	limit := parseLimitQuery(c, 20)
	docs, nextCursor, err := h.documentService.ListRecentCursor(userID, hasOrgDocReadAccess(c), limit, cursor)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	resp := map[string]any{
		"success":   true,
		"documents": h.documentsJSONForUser(c, docs),
		"total":     len(docs),
	}
	if nextCursor != nil {
		resp["next_cursor"] = map[string]any{"cursor_id": nextCursor.ID, "cursor_created_at": nextCursor.CreatedAt}
	}
	return c.JSON(http.StatusOK, resp)
}

// ListTrash GET /api/documents/trash
func (h *DocumentHandler) ListTrash(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	cursor := parseCursorQuery(c)
	limit := parseLimitQuery(c, 50)
	docs, nextCursor, err := h.documentService.ListTrashCursor(userID, isAdminFromContext(c), limit, cursor)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	resp := map[string]any{
		"success":   true,
		"documents": h.documentsJSONForUser(c, docs),
		"total":     len(docs),
	}
	if nextCursor != nil {
		resp["next_cursor"] = map[string]any{"cursor_id": nextCursor.ID, "cursor_created_at": nextCursor.CreatedAt}
	}
	return c.JSON(http.StatusOK, resp)
}

// Restore POST /api/documents/:id/restore
func (h *DocumentHandler) Restore(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.documentService.Restore(id, userID, isAdminFromContext(c)); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "message": "document restored"})
}

// Get GET /api/documents/:id
func (h *DocumentHandler) Get(c echo.Context) error {
	if _, err := userIDFromContext(c); err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.ensureDocAccess(c, id); err != nil {
		return err
	}
	doc, err := h.documentService.GetByID(id)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"success": false, "error": "document not found"})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": h.documentToViewForUser(c, *doc)})
}

// Upload POST /api/documents/upload
func (h *DocumentHandler) Upload(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	// Bound request body to MAX_CONTENT_LENGTH (+ form field overhead).
	maxBytes := int64(services.MAX_CONTENT_LENGTH)
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, maxBytes+1<<20)
	if err := c.Request().ParseMultipartForm(maxBytes); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "invalid form or exceeds MAX_CONTENT_LENGTH"})
	}
	file, err := c.FormFile("file")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "file required"})
	}
	if file.Size > services.MAX_CONTENT_LENGTH {
		return c.JSON(http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   fmt.Sprintf("fichier trop volumineux (MAX_CONTENT_LENGTH=%d)", services.MAX_CONTENT_LENGTH),
		})
	}

	var folderID *uint
	if raw := c.FormValue("folder_id"); raw != "" && raw != "null" {
		if id, err := strconv.ParseUint(raw, 10, 64); err == nil {
			u := uint(id)
			folderID = &u
		}
	}

	doc, err := h.documentService.Upload(c.Request().Context(), services.UploadDocumentInput{
		File:        file,
		Title:       c.FormValue("titre"),
		Description: c.FormValue("description"),
		Category:    c.FormValue("type_document"),
		FolderID:    folderID,
		OwnerID:     userID,
		IsAdmin:     isAdminFromContext(c),
	})
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	if h.auditService != nil {
		uid := userID
		_ = h.auditService.Log(models.AuditEvent{
			Source: "api", ActorID: &uid, Action: "document.upload",
			ResourceType: "document", ResourceID: strconv.FormatUint(uint64(doc.ID), 10),
			IP: c.RealIP(), CorrelationID: services.NewCorrelationID(),
		})
	}
	return c.JSON(http.StatusCreated, map[string]any{
		"success": true,
		"message": "document uploaded",
		"data":    documentToView(*doc),
	})
}

func (h *DocumentHandler) auditDoc(c echo.Context, action string, docID uint) {
	if h.auditService == nil {
		return
	}
	uid, _ := userIDFromContext(c)
	var actor *uint
	if uid > 0 {
		actor = &uid
	}
	_ = h.auditService.Log(models.AuditEvent{
		Source: "api", ActorID: actor, Action: action,
		ResourceType: "document", ResourceID: strconv.FormatUint(uint64(docID), 10),
		IP: c.RealIP(), CorrelationID: services.NewCorrelationID(),
	})
}

// Download GET /api/documents/:id/download
func (h *DocumentHandler) Download(c echo.Context) error {
	if _, err := userIDFromContext(c); err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.ensureDocAccess(c, id); err != nil {
		return err
	}
	reader, mime, filename, err := h.documentService.OpenContentByID(c.Request().Context(), id)
	if err != nil {
		return c.JSON(contentErrorStatus(err), map[string]any{"success": false, "error": err.Error()})
	}
	defer reader.Close()
	h.recordConsultation(c, id, models.ConsultationDownload)
	h.auditDoc(c, "document.download", id)

	c.Response().Header().Set("Content-Type", mime)
	if cd := utils.ContentDispositionAttachment(filename); cd != "" {
		c.Response().Header().Set("Content-Disposition", cd)
	}
	return c.Stream(http.StatusOK, mime, reader)
}

// DownloadURL GET /api/documents/:id/download-url — lien direct pour les gros fichiers
func (h *DocumentHandler) DownloadURL(c echo.Context) error {
	if _, err := userIDFromContext(c); err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.ensureDocAccess(c, id); err != nil {
		return err
	}
	url, err := h.documentService.PresignedDownloadByID(c.Request().Context(), id)
	if err != nil {
		return c.JSON(contentErrorStatus(err), map[string]any{"success": false, "error": err.Error()})
	}
	h.recordConsultation(c, id, models.ConsultationDownload)
	h.auditDoc(c, "document.download", id)
	return c.JSON(http.StatusOK, map[string]any{"success": true, "url": url})
}

// Preview GET /api/documents/:id/preview — stream inline si type supporté
func (h *DocumentHandler) Preview(c echo.Context) error {
	if _, err := userIDFromContext(c); err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.ensureDocAccess(c, id); err != nil {
		return err
	}

	if c.QueryParam("url") == "1" {
		if !config.PresignedPreviewURLAllowed() {
			return c.JSON(http.StatusForbidden, map[string]any{
				"success": false,
				"error":   "presigned preview URLs disabled in production",
			})
		}
		userID, _ := userIDFromContext(c)
		url, err := h.documentService.PresignedPreviewURL(
			c.Request().Context(), id, userID, isAdminFromContext(c),
		)
		if err != nil {
			return c.JSON(contentErrorStatus(err), map[string]any{"success": false, "error": err.Error()})
		}
		h.recordConsultation(c, id, models.ConsultationPreview)
		return c.JSON(http.StatusOK, map[string]any{"success": true, "url": url})
	}

	reader, mime, filename, err := h.documentService.OpenContentByID(c.Request().Context(), id)
	if err != nil {
		return c.JSON(contentErrorStatus(err), map[string]any{"success": false, "error": err.Error()})
	}
	defer reader.Close()
	h.recordConsultation(c, id, models.ConsultationPreview)

	safeMime := utils.SafeInlineContentType(mime)
	c.Response().Header().Set("Content-Type", safeMime)
	utils.ApplyPreviewSecurityHeaders(c.Response().Header(), safeMime)
	if services.IsPreviewable(mime, filename) {
		if cd := utils.ContentDispositionInline(filename); cd != "" {
			c.Response().Header().Set("Content-Disposition", cd)
		}
	} else if cd := utils.ContentDispositionAttachment(filename); cd != "" {
		c.Response().Header().Set("Content-Disposition", cd)
	}
	c.Response().WriteHeader(http.StatusOK)
	_, copyErr := io.Copy(c.Response().Writer, reader)
	if copyErr != nil {
		return copyErr
	}
	return nil
}

// Patch PATCH /api/documents/:id — deplacer et/ou metadonnees MAC (classification, departement)
func (h *DocumentHandler) Patch(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	role := roleFromContext(c)

	var body struct {
		FolderID       *uint   `json:"folder_id"`
		Classification *string `json:"classification" validate:"omitempty,oneof=PUBLIC INTERNE CONFIDENTIEL"`
		Department     *string `json:"department" validate:"omitempty,max=128"`
		Title          *string `json:"titre" validate:"omitempty,max=255"`
		Description    *string `json:"description" validate:"omitempty,max=2000"`
	}
	if err := bindJSONStrict(c, &body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "invalid body"})
	}

	// Renommage / description : ne déplace pas le document.
	if body.Title != nil || body.Description != nil {
		if err := h.ensureDocPolicy(c, id, services.ActionWrite); err != nil {
			return err
		}
		doc, err := h.documentService.Rename(id, body.Title, body.Description)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		}
		h.auditDoc(c, "document.rename", id)
		if body.Classification == nil && body.Department == nil {
			return c.JSON(http.StatusOK, map[string]any{"success": true, "data": h.documentToViewForUser(c, *doc)})
		}
	}

	metaOnly := body.FolderID == nil && (body.Classification != nil || body.Department != nil)
	if metaOnly {
		if err := h.ensureDocPolicy(c, id, services.ActionRead); err != nil {
			return err
		}
		// Contenu : write requis sauf archiviste / admin (classement MAC org)
		if !models.RoleIsAdmin(role) && role != models.RoleArchivist {
			if err := h.ensureDocPolicy(c, id, services.ActionWrite); err != nil {
				return err
			}
		}
		doc, err := h.documentService.UpdateMACMetadata(id, body.Classification, body.Department)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		}
		if h.policyService != nil {
			h.policyService.InvalidateCache(userID, id)
			h.policyService.InvalidateCache(doc.OwnerID, id)
		}
		h.auditDoc(c, "document.classify", id)
		return c.JSON(http.StatusOK, map[string]any{"success": true, "data": h.documentToViewForUser(c, *doc)})
	}

	if err := h.ensureDocPolicy(c, id, services.ActionWrite); err != nil {
		return err
	}
	doc, err := h.documentService.MoveToFolder(id, userID, isAdminFromContext(c), body.FolderID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	if body.Classification != nil || body.Department != nil {
		doc, err = h.documentService.UpdateMACMetadata(id, body.Classification, body.Department)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		}
		if h.policyService != nil {
			h.policyService.InvalidateCache(userID, id)
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": h.documentToViewForUser(c, *doc)})
}

// Delete DELETE /api/documents/:id
func (h *DocumentHandler) Delete(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.ensureDocPolicy(c, id, services.ActionWrite); err != nil {
		return err
	}
	if err := h.documentService.Delete(id, userID, isAdminFromContext(c)); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	h.auditDoc(c, "document.delete", id)
	return c.JSON(http.StatusOK, map[string]any{"success": true, "message": "document deleted"})
}

func (h *DocumentHandler) Purge(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.documentService.Purge(id, userID, isAdminFromContext(c)); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	h.auditDoc(c, "document.purge", id)
	return c.JSON(http.StatusOK, map[string]any{"success": true, "message": "document purged"})
}
