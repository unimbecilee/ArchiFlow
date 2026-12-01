package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"archiflow/backend/internal/services"

	"github.com/labstack/echo/v4"
)

type PasswordResetHandler struct {
	svc   *services.PasswordResetService
	audit *services.AuditService
}

func NewPasswordResetHandler(svc *services.PasswordResetService, audit *services.AuditService) *PasswordResetHandler {
	return &PasswordResetHandler{svc: svc, audit: audit}
}

// Forgot POST /api/auth/forgot-password
func (h *PasswordResetHandler) Forgot(c echo.Context) error {
	var req struct {
		Email string `json:"email" validate:"required,email,max=255"`
	}
	if err := bindJSONStrict(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "adresse e-mail invalide"})
	}
	if err := h.svc.Request(req.Email); err != nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success": true,
		"message": "Si un compte actif correspond à cette adresse, un e-mail vient d'être envoyé.",
	})
}

// Reset POST /api/auth/reset-password
func (h *PasswordResetHandler) Reset(c echo.Context) error {
	var req struct {
		Token       string `json:"token" validate:"required,max=128"`
		NewPassword string `json:"new_password" validate:"required,max=128"`
	}
	if err := bindJSONStrict(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "demande invalide"})
	}
	user, err := h.svc.Reset(req.Token, req.NewPassword)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, services.ErrResetTokenInvalid) {
			status = http.StatusGone
		}
		return c.JSON(status, map[string]any{"success": false, "error": err.Error()})
	}
	logAuditWithActor(h.audit, newAuditEvent(c, "auth.password_reset", "user", strconv.FormatUint(uint64(user.ID), 10)), user.ID, user.Email)
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}
