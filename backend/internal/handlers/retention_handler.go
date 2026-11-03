package handlers

import (
	"errors"
	"net/http"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/services"

	"github.com/labstack/echo/v4"
)

type RetentionHandler struct {
	svc      *services.RetentionService
	docs     *services.DocumentService
	policy   *services.PolicyService
}

func NewRetentionHandler(
	svc *services.RetentionService,
	docs *services.DocumentService,
	policy *services.PolicyService,
) *RetentionHandler {
	return &RetentionHandler{svc: svc, docs: docs, policy: policy}
}

type createPolicyBody struct {
	Name           string `json:"name" validate:"required,min=2,max=100"`
	DurationYears  int    `json:"duration_years" validate:"required,min=1,max=100"`
	Classification string `json:"classification" validate:"omitempty,max=32"`
}

type holdBody struct {
	Reason string `json:"reason" validate:"required,min=3,max=500"`
}

func (h *RetentionHandler) ListPolicies(c echo.Context) error {
	rows, err := h.svc.ListPolicies(c.Request().Context())
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": rows})
}

func (h *RetentionHandler) CreatePolicy(c echo.Context) error {
	var body createPolicyBody
	if err := bindJSONStrict(c, &body); err != nil {
		return err
	}
	p := &models.RetentionPolicy{
		Name:           body.Name,
		DurationYears:  body.DurationYears,
		Classification: body.Classification,
	}
	if err := h.svc.CreatePolicy(c.Request().Context(), p); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusCreated, map[string]any{"success": true, "data": p})
}

func (h *RetentionHandler) ensureDocRead(c echo.Context, docID uint) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	if h.policy == nil {
		return nil
	}
	if err := h.policy.EnsureCan(userID, roleFromContext(c), docID, services.ActionRead); err != nil {
		return writeJSONDone(c, http.StatusForbidden, map[string]any{
			"success": false,
			"error":   "acces refuse",
		})
	}
	return nil
}

func (h *RetentionHandler) authorizeHoldManage(c echo.Context, docID uint) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	if h.docs == nil {
		return writeJSONDone(c, http.StatusInternalServerError, map[string]any{"success": false, "error": "service indisponible"})
	}
	doc, err := h.docs.GetByID(docID)
	if err != nil || doc == nil {
		return writeJSONDone(c, http.StatusNotFound, map[string]any{"success": false, "error": "document introuvable"})
	}
	if !services.CanManageLegalHold(doc.OwnerID, userID, roleFromContext(c)) {
		return writeJSONDone(c, http.StatusForbidden, map[string]any{
			"success": false,
			"error":   "seul le proprietaire, un admin ou un archiviste peut gerer la conservation",
		})
	}
	return nil
}

func (h *RetentionHandler) Hold(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.authorizeHoldManage(c, docID); err != nil {
		return err
	}
	var body holdBody
	if err := bindJSONStrict(c, &body); err != nil {
		return err
	}
	if err := h.svc.HoldDocument(c.Request().Context(), docID, userID, body.Reason); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *RetentionHandler) Release(c echo.Context) error {
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	holdID, err := parseUintParam(c, "holdId")
	if err != nil {
		return err
	}
	if err := h.authorizeHoldManage(c, docID); err != nil {
		return err
	}
	if err := h.svc.ReleaseHold(c.Request().Context(), docID, holdID); err != nil {
		if errors.Is(err, services.ErrHoldNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"success": false, "error": "conservation introuvable"})
		}
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *RetentionHandler) Status(c echo.Context) error {
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.ensureDocRead(c, docID); err != nil {
		return err
	}
	onHold, err := h.svc.IsOnHold(c.Request().Context(), docID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	var hold *models.LegalHold
	if onHold {
		hold, _ = h.svc.ActiveHold(c.Request().Context(), docID)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "on_hold": onHold, "hold": hold})
}
