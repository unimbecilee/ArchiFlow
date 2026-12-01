package handlers

import (
	"errors"
	"net/http"

	"archiflow/backend/internal/services"
	"archiflow/backend/internal/utils"

	"github.com/labstack/echo/v4"
)

// PublicLinkHandler sert les pages publiques : aucun compte n'est requis.
type PublicLinkHandler struct {
	svc *services.ShareService
}

func NewPublicLinkHandler(svc *services.ShareService) *PublicLinkHandler {
	return &PublicLinkHandler{svc: svc}
}

func publicLinkError(c echo.Context, err error) error {
	status := http.StatusBadRequest
	if _, ok := services.IsEditLock(err); ok {
		return c.JSON(http.StatusLocked, map[string]any{
			"success": false, "edit_locked": true,
			"error": "Ce document est en cours de modification. Réessayez dans quelques minutes.",
		})
	}
	switch {
	case errors.Is(err, services.ErrLinkPassword):
		status = http.StatusUnauthorized
	case errors.Is(err, services.ErrLinkUnavailable):
		status = http.StatusNotFound
	}
	return c.JSON(status, map[string]any{
		"success": false, "error": err.Error(),
		"password_required": status == http.StatusUnauthorized,
	})
}

type linkPasswordBody struct {
	Password string `json:"password" validate:"max=128"`
}

func (h *PublicLinkHandler) OpenShare(c echo.Context) error {
	var body linkPasswordBody
	if err := bindJSONStrict(c, &body); err != nil {
		return publicLinkError(c, errors.New("demande invalide"))
	}
	info, err := h.svc.OpenShare(c.Request().Context(), c.Param("token"), body.Password, c.RealIP(), c.Request().UserAgent())
	if err != nil {
		return publicLinkError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": info})
}

func (h *PublicLinkHandler) PreviewShare(c echo.Context) error {
	reader, mime, _, err := h.svc.ShareContent(c.Request().Context(), c.Param("token"), c.QueryParam("ticket"), false)
	if err != nil {
		return publicLinkError(c, err)
	}
	defer reader.Close()
	safe := utils.SafeInlineContentType(mime)
	utils.ApplyPreviewSecurityHeaders(c.Response().Header(), safe)
	return c.Stream(http.StatusOK, safe, reader)
}

func (h *PublicLinkHandler) DownloadShare(c echo.Context) error {
	reader, mime, filename, err := h.svc.ShareContent(c.Request().Context(), c.Param("token"), c.QueryParam("ticket"), true)
	if err != nil {
		return publicLinkError(c, err)
	}
	defer reader.Close()
	c.Response().Header().Set("X-Content-Type-Options", "nosniff")
	c.Response().Header().Set("Content-Disposition", utils.ContentDispositionAttachment(filename))
	return c.Stream(http.StatusOK, mime, reader)
}

func (h *PublicLinkHandler) OpenDeposit(c echo.Context) error {
	var body linkPasswordBody
	if err := bindJSONStrict(c, &body); err != nil {
		return publicLinkError(c, errors.New("demande invalide"))
	}
	info, err := h.svc.OpenDeposit(c.Request().Context(), c.Param("token"), body.Password)
	if err != nil {
		return publicLinkError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": info})
}

func (h *PublicLinkHandler) PrepareDeposit(c echo.Context) error {
	var body struct {
		Ticket      string `json:"ticket" validate:"required"`
		FileName    string `json:"file_name" validate:"required"`
		ContentType string `json:"content_type"`
		Size        int64  `json:"size"`
	}
	if err := bindJSONStrict(c, &body); err != nil {
		return publicLinkError(c, errors.New("demande invalide"))
	}
	upload, err := h.svc.PrepareDeposit(c.Request().Context(), c.Param("token"), body.Ticket, body.FileName, body.ContentType, body.Size)
	if err != nil {
		return publicLinkError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": upload})
}

func (h *PublicLinkHandler) CompleteDeposit(c echo.Context) error {
	var body struct {
		UploadTicket string `json:"upload_ticket" validate:"required"`
	}
	if err := bindJSONStrict(c, &body); err != nil {
		return publicLinkError(c, errors.New("demande invalide"))
	}
	upload, err := h.svc.CompleteDeposit(c.Request().Context(), c.Param("token"), body.UploadTicket, c.RealIP())
	if err != nil {
		return publicLinkError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"success": true, "data": map[string]any{
		"file_name": upload.FileName, "size": upload.Size,
	}})
}
