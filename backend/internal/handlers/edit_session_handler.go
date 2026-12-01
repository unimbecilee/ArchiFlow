package handlers

import (
	"net/http"

	"archiflow/backend/internal/services"

	"github.com/labstack/echo/v4"
)

func editLockResponse(c echo.Context, le *services.EditLockError) error {
	return c.JSON(http.StatusLocked, map[string]any{
		"success": false, "error": le.Error(), "edit_locked": true, "editors": le.Editors,
	})
}

// EditLockGuard refuse (423) l'accès à un document en cours d'édition aux non-participants.
// La route doit porter le paramètre :id (identifiant du document).
func EditLockGuard(svc *services.EditSessionService) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			docID, err := parseUintParam(c, "id")
			if err != nil {
				return err
			}
			uid, _ := c.Get("userID").(uint)
			if lerr := svc.Check(c.Request().Context(), docID, uid); lerr != nil {
				if le, ok := services.IsEditLock(lerr); ok {
					return editLockResponse(c, le)
				}
			}
			return next(c)
		}
	}
}

type EditSessionHandler struct{ svc *services.EditSessionService }

func NewEditSessionHandler(svc *services.EditSessionService) *EditSessionHandler {
	return &EditSessionHandler{svc: svc}
}

// Status GET /documents/:id/edit-session — qui édite en ce moment.
func (h *EditSessionHandler) Status(c echo.Context) error {
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	editors, err := h.svc.Active(c.Request().Context(), docID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	if editors == nil {
		editors = []services.ActiveEditor{}
	}
	uid, _ := c.Get("userID").(uint)
	mine := false
	for _, e := range editors {
		if e.UserID == uid {
			mine = true
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": map[string]any{
		"active": len(editors) > 0, "editors": editors, "me_editing": mine,
	}})
}

// Heartbeat POST /documents/:id/edit-session/heartbeat — signe de vie d'une personne dans l'éditeur.
func (h *EditSessionHandler) Heartbeat(c echo.Context) error {
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	uid, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	h.svc.Touch(c.Request().Context(), docID, uid)
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

// Leave POST /documents/:id/edit-session/leave — la personne ferme l'éditeur.
func (h *EditSessionHandler) Leave(c echo.Context) error {
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	uid, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	h.svc.Leave(c.Request().Context(), docID, uid)
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}
