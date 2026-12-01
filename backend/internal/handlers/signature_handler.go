package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/services"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

type SignatureHandler struct {
	svc    *services.SignatureService
	policy *services.PolicyService
	audit  *services.AuditService
}

func NewSignatureHandler(svc *services.SignatureService, policy *services.PolicyService, audit *services.AuditService) *SignatureHandler {
	return &SignatureHandler{svc: svc, policy: policy, audit: audit}
}

type signBody struct {
	Password string `json:"password" validate:"required"`
	MFACode  string `json:"mfa_code"`
	Meaning  string `json:"meaning" validate:"required,min=3,max=255"`
}

func (h *SignatureHandler) ensureRead(c echo.Context, docID uint) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	if h.policy != nil {
		if err := h.policy.EnsureCan(userID, roleFromContext(c), docID, services.ActionRead); err != nil {
			return writeJSONDone(c, http.StatusForbidden, map[string]any{"success": false, "error": "accès refusé"})
		}
	}
	return nil
}

// List renvoie les signatures et le résultat de leur vérification.
func (h *SignatureHandler) List(c echo.Context) error {
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.ensureRead(c, docID); err != nil {
		return err
	}
	rep, err := h.svc.Verify(c.Request().Context(), docID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"success": false, "error": "document introuvable"})
		}
		return c.JSON(http.StatusBadGateway, map[string]any{"success": false, "error": err.Error()})
	}
	if rep.Signatures == nil {
		rep.Signatures = []services.SignatureCheck{}
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": rep})
}

// Sign signe la version courante.
func (h *SignatureHandler) Sign(c echo.Context) error {
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.ensureRead(c, docID); err != nil {
		return err
	}
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	var body signBody
	if err := bindJSONStrict(c, &body); err != nil {
		return err
	}
	sig, err := h.svc.Sign(c.Request().Context(), services.SignInput{
		DocumentID: docID, UserID: userID, Password: body.Password, MFACode: body.MFACode,
		Meaning: body.Meaning, IP: c.RealIP(),
	})
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, services.ErrSignatureAuth):
			status = http.StatusForbidden
		case errors.Is(err, services.ErrSignatureMFA):
			return c.JSON(http.StatusForbidden, map[string]any{"success": false, "error": err.Error(), "mfa_required": true})
		case errors.Is(err, services.ErrSignatureDuplicate):
			status = http.StatusConflict
		case errors.Is(err, gorm.ErrRecordNotFound):
			status = http.StatusNotFound
		}
		return c.JSON(status, map[string]any{"success": false, "error": err.Error()})
	}
	if h.audit != nil {
		ev := newAuditEvent(c, "document.sign", "document", strconv.FormatUint(uint64(docID), 10))
		ev.Metadata = `{"version":` + strconv.Itoa(sig.VersionNumber) + `,"sha256":"` + sig.ContentSHA256 + `"}`
		_ = h.audit.Log(ev)
	}
	return c.JSON(http.StatusCreated, map[string]any{"success": true, "data": sig})
}

var _ = models.SignatureKindSeal
