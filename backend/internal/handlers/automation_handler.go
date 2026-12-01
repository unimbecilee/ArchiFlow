package handlers

import (
	"errors"
	"net/http"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/services"

	"github.com/labstack/echo/v4"
)

type AutomationHandler struct{ svc *services.AutomationService }

func NewAutomationHandler(svc *services.AutomationService) *AutomationHandler {
	return &AutomationHandler{svc: svc}
}

type automationBody struct {
	Name              string `json:"name"`
	Enabled           *bool  `json:"enabled"`
	Priority          int    `json:"priority"`
	FolderID          *uint  `json:"folder_id"`
	IncludeSubfolders bool   `json:"include_subfolders"`
	Classification    string `json:"classification"`
	FileExtensions    string `json:"file_extensions"`
	NameContains      string `json:"name_contains"`
	MimePrefix        string `json:"mime_prefix"`
	SetClassification string `json:"set_classification"`
	AddTags           string `json:"add_tags"`
	StartWorkflowID   *uint  `json:"start_workflow_id"`
	WorkflowComment   string `json:"workflow_comment"`
}

func (b automationBody) rule(creator uint) *models.AutomationRule {
	enabled := true
	if b.Enabled != nil {
		enabled = *b.Enabled
	}
	return &models.AutomationRule{
		Name: b.Name, Enabled: enabled, Priority: b.Priority, FolderID: b.FolderID,
		IncludeSubfolders: b.IncludeSubfolders, Classification: b.Classification,
		FileExtensions: b.FileExtensions, NameContains: b.NameContains, MimePrefix: b.MimePrefix,
		SetClassification: b.SetClassification, AddTags: b.AddTags,
		StartWorkflowID: b.StartWorkflowID, WorkflowComment: b.WorkflowComment, CreatedByID: creator,
	}
}

func automationError(c echo.Context, err error) error {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, services.ErrAutomationInvalid):
		status = http.StatusBadRequest
	case errors.Is(err, services.ErrAutomationNotFound):
		status = http.StatusNotFound
	}
	return c.JSON(status, map[string]any{"success": false, "error": err.Error()})
}

func (h *AutomationHandler) List(c echo.Context) error {
	rows, err := h.svc.List(c.Request().Context())
	if err != nil {
		return automationError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": rows})
}

func (h *AutomationHandler) Create(c echo.Context) error {
	uid, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	var body automationBody
	if err := bindJSONStrict(c, &body); err != nil {
		return err
	}
	r := body.rule(uid)
	if err := h.svc.Create(c.Request().Context(), r); err != nil {
		return automationError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"success": true, "data": r})
}

func (h *AutomationHandler) Update(c echo.Context) error {
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	var body automationBody
	if err := bindJSONStrict(c, &body); err != nil {
		return err
	}
	r, err := h.svc.Update(c.Request().Context(), id, body.rule(0))
	if err != nil {
		return automationError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": r})
}

func (h *AutomationHandler) Delete(c echo.Context) error {
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return automationError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *AutomationHandler) Runs(c echo.Context) error {
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	rows, err := h.svc.Runs(c.Request().Context(), id, 50)
	if err != nil {
		return automationError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": rows})
}
