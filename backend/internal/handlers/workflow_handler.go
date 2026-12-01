package handlers

import (
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"archiflow/backend/internal/dto"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/services"
	"archiflow/backend/internal/workflowrules"

	"github.com/labstack/echo/v4"
)

type WorkflowHandler struct {
	workflowService *services.WorkflowService
	delegations     *services.WorkflowDelegationService
	audit           *services.AuditService
	policy          *services.PolicyService
}

// SetPolicy restreint le contexte de validation aux personnes qui peuvent lire le document.
func (h *WorkflowHandler) SetPolicy(p *services.PolicyService) { h.policy = p }

func NewWorkflowHandler(workflowService *services.WorkflowService, delegations *services.WorkflowDelegationService, audit *services.AuditService) *WorkflowHandler {
	return &WorkflowHandler{workflowService: workflowService, delegations: delegations, audit: audit}
}

func instanceView(inst *models.WorkflowInstance) map[string]any {
	v := map[string]any{
		"id":              inst.ID,
		"workflow_id":     inst.WorkflowID,
		"document_id":     inst.DocumentID,
		"initiator_id":    inst.InitiatorID,
		"current_step_id": inst.CurrentStepID,
		"statut":          inst.Status,
		"status":          inst.Status,
		"commentaire":     inst.Comment,
		"date_debut":      inst.StartedAt,
		"date_fin":        inst.FinishedAt,
		"round":           inst.Round,
		"escalated_at":    inst.EscalatedAt,
	}
	if inst.Workflow != nil {
		v["workflow_nom"] = inst.Workflow.Name
	}
	if inst.Document != nil {
		v["document_titre"] = inst.Document.Title
	}
	if inst.CurrentStep != nil {
		v["etape_courante_nom"] = inst.CurrentStep.Name
		if inst.Status == models.WorkflowInstanceInProgress {
			v["en_attente_label"] = waitingLabelForStep(inst.CurrentStep)
			if due := workflowrules.StepDueAt(inst.CurrentStep, inst); due != nil {
				v["echeance"] = *due
				v["en_retard"] = workflowrules.IsOverdue(inst.CurrentStep, inst, time.Now())
			}
		}
	}
	if inst.Status == models.WorkflowInstanceReturned {
		v["returned_at_version"] = inst.ReturnedAtVersion
	}
	return v
}

func approvalView(a *models.WorkflowApproval) map[string]any {
	v := map[string]any{
		"id":               a.ID,
		"decision":         a.Decision,
		"commentaire":      a.Comment,
		"date":             a.DecidedAt,
		"step_id":          a.StepID,
		"round":            a.Round,
		"attested":         a.Attested,
		"attested_at":      a.AttestedAt,
		"consulted_kind":   a.ConsultedKind,
		"document_version": a.DocumentVersion,
		"content_sha256":   a.ContentSHA256,
		"on_behalf_of_id":  a.OnBehalfOfID,
	}
	if a.Step != nil {
		v["etape_nom"] = a.Step.Name
	}
	if a.Approver != nil {
		v["approver_email"] = a.Approver.Email
	}
	return v
}

func eventView(e *models.WorkflowEvent) map[string]any {
	v := map[string]any{
		"id":      e.ID,
		"type":    e.Type,
		"round":   e.Round,
		"detail":  e.Detail,
		"date":    e.CreatedAt,
		"step_id": e.StepID,
	}
	if e.Actor != nil {
		v["actor_email"] = e.Actor.Email
	}
	return v
}

// workflowErrorResponse traduit une erreur métier en code HTTP et en code lisible par l'interface.
func workflowErrorResponse(c echo.Context, err error) error {
	status, code := http.StatusBadRequest, ""
	switch {
	case errors.Is(err, workflowrules.ErrAttestationRequired):
		status, code = http.StatusUnprocessableEntity, "ATTESTATION_REQUIRED"
	case errors.Is(err, workflowrules.ErrCommentRequired):
		status, code = http.StatusUnprocessableEntity, "COMMENT_REQUIRED"
	case errors.Is(err, workflowrules.ErrInvalidDecision):
		status, code = http.StatusUnprocessableEntity, "INVALID_DECISION"
	case errors.Is(err, workflowrules.ErrConsultationRequired):
		status, code = http.StatusConflict, "CONSULTATION_REQUIRED"
	case errors.Is(err, workflowrules.ErrNotApprover):
		status, code = http.StatusForbidden, "NOT_APPROVER"
	case errors.Is(err, workflowrules.ErrSelfApproval):
		status, code = http.StatusForbidden, "SELF_APPROVAL"
	case errors.Is(err, workflowrules.ErrSameApproverTwice):
		status, code = http.StatusForbidden, "SAME_APPROVER_TWICE"
	case errors.Is(err, workflowrules.ErrAlreadyDecided):
		status, code = http.StatusConflict, "ALREADY_DECIDED"
	case errors.Is(err, workflowrules.ErrNotInProgress):
		status, code = http.StatusConflict, "NOT_IN_PROGRESS"
	}
	body := map[string]any{"success": false, "error": err.Error()}
	if code != "" {
		body["code"] = code
	}
	return c.JSON(status, body)
}

// ListWorkflows GET /api/workflows
func (h *WorkflowHandler) ListWorkflows(c echo.Context) error {
	rows, err := h.workflowService.ListWorkflows()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": rows})
}

// Route GET /api/workflows/route?document_id= — circuit qui s'appliquera à un document du demandeur.
func (h *WorkflowHandler) Route(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	docID, perr := strconv.ParseUint(c.QueryParam("document_id"), 10, 64)
	if perr != nil || docID == 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "document_id required"})
	}
	wf, applicable, err := h.workflowService.RoutePreview(uint(docID), userID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": map[string]any{
		"workflow": wf, "applicable_step_ids": applicable,
	}})
}

// Start POST /api/workflows/:id/start
func (h *WorkflowHandler) Start(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	wfID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	var body struct {
		DocumentID  uint   `json:"document_id" validate:"required,gt=0"`
		Commentaire string `json:"commentaire"`
	}
	if err := bindJSONStrict(c, &body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "document_id required"})
	}
	inst, err := h.workflowService.StartInstance(wfID, body.DocumentID, userID, body.Commentaire)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	logAudit(h.audit, newAuditEvent(c, "workflow.start", "document", strconv.FormatUint(uint64(body.DocumentID), 10)))
	return c.JSON(http.StatusCreated, map[string]any{"success": true, "data": instanceView(inst)})
}

// StartValidation POST /api/workflows/validation/start — le circuit est choisi selon le document.
func (h *WorkflowHandler) StartValidation(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	var body struct {
		DocumentID  uint   `json:"document_id" validate:"required,gt=0"`
		Commentaire string `json:"commentaire"`
	}
	if err := bindJSONStrict(c, &body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "document_id required"})
	}
	inst, err := h.workflowService.StartValidation(body.DocumentID, userID, body.Commentaire)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	logAudit(h.audit, newAuditEvent(c, "workflow.validation_start", "document", strconv.FormatUint(uint64(body.DocumentID), 10)))
	return c.JSON(http.StatusCreated, map[string]any{"success": true, "data": instanceView(inst)})
}

// RestartValidation POST /api/workflows/validation/restart
func (h *WorkflowHandler) RestartValidation(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	var body struct {
		DocumentID  uint   `json:"document_id" validate:"required,gt=0"`
		Commentaire string `json:"commentaire"`
	}
	if err := bindJSONStrict(c, &body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "document_id required"})
	}
	inst, err := h.workflowService.RestartValidation(body.DocumentID, userID, body.Commentaire)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	logAudit(h.audit, newAuditEvent(c, "workflow.validation_restart", "document", strconv.FormatUint(uint64(body.DocumentID), 10)))
	return c.JSON(http.StatusCreated, map[string]any{"success": true, "data": instanceView(inst)})
}

// ValidationContext GET /api/documents/:id/validation-context
func (h *WorkflowHandler) ValidationContext(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if h.policy != nil {
		if err := h.policy.EnsureCan(userID, roleFromContext(c), docID, services.ActionRead); err != nil {
			return c.JSON(http.StatusForbidden, map[string]any{"success": false, "error": "acces refuse"})
		}
	}
	ctx, err := h.workflowService.GetValidationContext(docID)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"success": false, "error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": ctx})
}

// Pending GET /api/workflows/instances/pending
func (h *WorkflowHandler) Pending(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	role, _ := c.Get("role").(string)
	items, err := h.workflowService.PendingApprovalItems(userID, role)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	out := make([]map[string]any, 0, len(items))
	for i := range items {
		v := instanceView(&items[i].Instance)
		v["consulte"] = items[i].Consulted // « preview », « download » ou vide : preuve tenue par le serveur
		v["par_delegation"] = items[i].OnBehalfOf != nil
		if items[i].OnBehalfOf != nil {
			v["delegant_id"] = *items[i].OnBehalfOf
		}
		out = append(out, v)
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": out})
}

// InProgress GET /api/workflows/instances/in-progress
func (h *WorkflowHandler) InProgress(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	rows, err := h.workflowService.MyInProgress(userID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, instanceView(&rows[i]))
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": out})
}

// Completed GET /api/workflows/instances/completed
func (h *WorkflowHandler) Completed(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	orgWide := hasOrgWorkflowView(c) && c.QueryParam("all") == "true"
	statusFilter := c.QueryParam("status")
	rows, err := h.workflowService.Completed(userID, orgWide, statusFilter)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, instanceView(&rows[i]))
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": out})
}

// MyDecisions GET /api/workflows/instances/my-decisions
func (h *WorkflowHandler) MyDecisions(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	rows, err := h.workflowService.MyDecisions(userID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, instanceView(&rows[i]))
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": out})
}

// GetInstance GET /api/workflows/instances/:id
func (h *WorkflowHandler) GetInstance(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	inst, approvals, err := h.workflowService.GetInstanceDetail(id, userID, roleFromContext(c))
	if err != nil {
		return c.JSON(http.StatusForbidden, map[string]any{"success": false, "error": err.Error()})
	}
	apprOut := make([]map[string]any, 0, len(approvals))
	for i := range approvals {
		apprOut = append(apprOut, approvalView(&approvals[i]))
	}
	v := instanceView(inst)
	v["approvals"] = apprOut
	if initiator, uerr := h.workflowService.InitiatorEmail(inst.InitiatorID); uerr == nil && initiator != "" {
		v["initiator_email"] = initiator
	}
	v["consulte"] = h.workflowService.ConsultationKind(inst, userID)
	if events, eerr := h.workflowService.InstanceEvents(id); eerr == nil {
		evOut := make([]map[string]any, 0, len(events))
		for i := range events {
			evOut = append(evOut, eventView(&events[i]))
		}
		v["evenements"] = evOut
	}
	if inst.Workflow != nil {
		v["on_approved"] = inst.Workflow.OnApproved
		v["separation_des_taches"] = inst.Workflow.EnforceSeparation
	}
	if steps := h.workflowService.InstanceStepsProgress(inst, approvals); len(steps) > 0 {
		v["etapes"] = steps
		// Sur instance terminee, current_step est null : exposer la derniere etape utile.
		if v["etape_courante_nom"] == nil || v["etape_courante_nom"] == "" {
			for i := len(steps) - 1; i >= 0; i-- {
				if st, _ := steps[i]["statut"].(string); st == "APPROUVE" || st == "REJETE" || st == "EN_COURS" || st == "RENVOYE" {
					if name, ok := steps[i]["nom"].(string); ok && name != "" {
						v["etape_courante_nom"] = name
						break
					}
				}
			}
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": v})
}

// Approve POST /api/workflows/instances/:id/approve
func (h *WorkflowHandler) Approve(c echo.Context) error {
	return h.decide(c, models.ApprovalDecisionApprove, "workflow.approve")
}

// Reject POST /api/workflows/instances/:id/reject
func (h *WorkflowHandler) Reject(c echo.Context) error {
	return h.decide(c, models.ApprovalDecisionReject, "workflow.reject")
}

// Return POST /api/workflows/instances/:id/return — renvoi pour correction.
func (h *WorkflowHandler) Return(c echo.Context) error {
	return h.decide(c, models.ApprovalDecisionReturn, "workflow.return")
}

func (h *WorkflowHandler) decide(c echo.Context, decision, action string) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	role, _ := c.Get("role").(string)
	var body dto.DecisionRequest
	if err := bindJSONOptionalStrict(c, &body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "invalid body"})
	}
	if err := h.workflowService.Decide(id, services.DecisionInput{
		Decision: decision, Comment: body.Commentaire, Attested: body.Attestation, ActorID: userID, ActorRole: role,
	}); err != nil {
		return workflowErrorResponse(c, err)
	}
	logAudit(h.audit, newAuditEvent(c, action, "workflow_instance", strconv.FormatUint(uint64(id), 10)))
	inst, _ := h.workflowService.GetInstance(id)
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": instanceView(inst)})
}

// Resubmit POST /api/workflows/instances/:id/resubmit — reprise après correction.
func (h *WorkflowHandler) Resubmit(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	var body struct {
		Commentaire string `json:"commentaire" validate:"omitempty,max=4000"`
	}
	if err := bindJSONOptionalStrict(c, &body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "invalid body"})
	}
	if err := h.workflowService.Resubmit(id, userID, body.Commentaire); err != nil {
		return workflowErrorResponse(c, err)
	}
	logAudit(h.audit, newAuditEvent(c, "workflow.resubmit", "workflow_instance", strconv.FormatUint(uint64(id), 10)))
	inst, _ := h.workflowService.GetInstance(id)
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": instanceView(inst)})
}

// Cancel POST /api/workflows/instances/:id/cancel
func (h *WorkflowHandler) Cancel(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.workflowService.Cancel(id, userID, isAdminFromContext(c)); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	logAudit(h.audit, newAuditEvent(c, "workflow.cancel", "workflow_instance", strconv.FormatUint(uint64(id), 10)))
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

// ---------------------------------------------------------------- délégations

func delegationView(d *models.WorkflowDelegation, userID uint) map[string]any {
	v := map[string]any{
		"id":           d.ID,
		"delegator_id": d.DelegatorID,
		"delegate_id":  d.DelegateID,
		"start_at":     d.StartAt,
		"end_at":       d.EndAt,
		"reason":       d.Reason,
		"revoked_at":   d.RevokedAt,
		"active":       d.ActiveAt(time.Now()),
		"direction":    "recue",
	}
	if d.DelegatorID == userID {
		v["direction"] = "donnee"
	}
	if d.Delegator != nil {
		v["delegator_email"] = d.Delegator.Email
	}
	if d.Delegate != nil {
		v["delegate_email"] = d.Delegate.Email
	}
	return v
}

// ListDelegations GET /api/workflows/delegations
func (h *WorkflowHandler) ListDelegations(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	rows, err := h.delegations.ListForUser(userID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, delegationView(&rows[i], userID))
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": out})
}

func parseDelegationTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			if layout == "2006-01-02" {
				// une date seule couvre la journée entière
				return t, nil
			}
			return t, nil
		}
	}
	return time.Time{}, errors.New("date invalide")
}

// CreateDelegation POST /api/workflows/delegations
func (h *WorkflowHandler) CreateDelegation(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	var body dto.CreateDelegationRequest
	if err := bindJSONStrict(c, &body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "invalid body"})
	}
	start, err := parseDelegationTime(body.StartAt)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "date de début invalide"})
	}
	end, err := parseDelegationTime(body.EndAt)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": "date de fin invalide"})
	}
	if len(body.EndAt) == len("2006-01-02") {
		end = end.Add(24*time.Hour - time.Second) // fin de journée
	}
	d, err := h.delegations.Create(userID, roleFromContext(c), body.DelegateID, start, end, body.Reason)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	logAudit(h.audit, newAuditEvent(c, "workflow.delegate", "user", strconv.FormatUint(uint64(body.DelegateID), 10)))
	return c.JSON(http.StatusCreated, map[string]any{"success": true, "data": delegationView(d, userID)})
}

// RevokeDelegation DELETE /api/workflows/delegations/:id
func (h *WorkflowHandler) RevokeDelegation(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.delegations.Revoke(id, userID, isAdminFromContext(c)); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
	}
	logAudit(h.audit, newAuditEvent(c, "workflow.delegate_revoke", "workflow_delegation", strconv.FormatUint(uint64(id), 10)))
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

// ListDelegates GET /api/workflows/delegates — annuaire minimal des personnes pouvant recevoir une délégation.
func (h *WorkflowHandler) ListDelegates(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	users, err := h.delegations.ListCandidates(userID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, map[string]any{
			"id": u.ID, "email": u.Email, "first_name": u.FirstName, "last_name": u.LastName, "role": u.Role,
		})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": out})
}

// historyFilterFromQuery lit les filtres de l'historique dans la requête.
func historyFilterFromQuery(c echo.Context) services.HistoryFilter {
	num := func(name string) uint {
		n, err := strconv.ParseUint(strings.TrimSpace(c.QueryParam(name)), 10, 64)
		if err != nil {
			return 0
		}
		return uint(n)
	}
	day := func(name string, endOfDay bool) *time.Time {
		raw := strings.TrimSpace(c.QueryParam(name))
		if raw == "" {
			return nil
		}
		t, err := time.ParseInLocation("2006-01-02", raw, time.Local)
		if err != nil {
			return nil
		}
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		return &t
	}
	return services.HistoryFilter{
		DocumentID: num("document_id"), InstanceID: num("instance_id"), WorkflowID: num("workflow_id"),
		ActorID: num("actor_id"), Status: strings.TrimSpace(c.QueryParam("status")),
		Category: strings.TrimSpace(c.QueryParam("category")), Decision: strings.TrimSpace(c.QueryParam("decision")),
		Query: strings.TrimSpace(c.QueryParam("q")), From: day("from", false), To: day("to", true),
	}
}

// History GET /api/workflows/history
func (h *WorkflowHandler) History(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	offset, _ := strconv.Atoi(c.QueryParam("offset"))
	rows, total, err := h.workflowService.History(userID, roleFromContext(c), historyFilterFromQuery(c), limit, offset)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	if rows == nil {
		rows = []services.HistoryEntry{}
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": rows, "total": total})
}

// DocumentHistory GET /api/documents/:id/workflow-history
func (h *WorkflowHandler) DocumentHistory(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	docID, err := parseUintParam(c, "id")
	if err != nil {
		return err
	}
	f := historyFilterFromQuery(c)
	f.DocumentID = docID
	rows, total, err := h.workflowService.History(userID, roleFromContext(c), f, 200, 0)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	if rows == nil {
		rows = []services.HistoryEntry{}
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "data": rows, "total": total})
}

var historyLabels = map[string]string{
	models.WorkflowEventStarted: "Validation lancée", models.WorkflowEventStepStarted: "Étape activée",
	models.WorkflowEventStepSkipped: "Étape ignorée", models.WorkflowEventDecision: "Décision",
	models.WorkflowEventDelegated: "Décision par délégation", models.WorkflowEventReminder: "Rappel envoyé",
	models.WorkflowEventEscalated: "Escalade", models.WorkflowEventReturned: "Renvoyé pour correction",
	models.WorkflowEventResubmitted: "Validation reprise", models.WorkflowEventCancelled: "Validation annulée",
	models.WorkflowEventFinished: "Validation terminée", models.WorkflowEventAutoAction: "Action automatique",
	"CONSULTATION": "Document consulté",
}

var historyDecisionLabels = map[string]string{
	models.ApprovalDecisionApprove: "Approuvé", models.ApprovalDecisionReject: "Rejeté", models.ApprovalDecisionReturn: "Renvoyé pour correction",
}

// csvCell neutralise l'injection de formules tableur (=, +, -, @) dans une cellule exportée.
func csvCell(s string) string {
	if s != "" && strings.ContainsAny(s[:1], "=+-@\t\r") {
		return "'" + s
	}
	return s
}

// HistoryExport GET /api/workflows/history/export — CSV (séparateur « ; », UTF-8 avec BOM pour Excel).
func (h *WorkflowHandler) HistoryExport(c echo.Context) error {
	userID, err := userIDFromContext(c)
	if err != nil {
		return err
	}
	rows, err := h.workflowService.HistoryAll(userID, roleFromContext(c), historyFilterFromQuery(c))
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
	}
	c.Response().Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.Response().Header().Set("Content-Disposition", `attachment; filename="historique-workflows.csv"`)
	c.Response().WriteHeader(http.StatusOK)
	w := csv.NewWriter(c.Response())
	w.Comma = ';'
	_, _ = c.Response().Write([]byte("\xef\xbb\xbf"))
	_ = w.Write([]string{"Date", "Action", "Décision", "Par", "E-mail", "Pour le compte de", "Document", "Version validée", "Circuit", "Étape", "Tour", "Commentaire", "Détail", "Consultation", "Empreinte SHA-256", "Automatique"})
	for _, e := range rows {
		label := historyLabels[e.Type]
		if label == "" {
			label = e.Type
		}
		by, mail, behalf := "", "", ""
		if e.Actor != nil {
			by, mail = e.Actor.Name, e.Actor.Email
		}
		if e.OnBehalfOf != nil {
			behalf = e.OnBehalfOf.Name
		}
		ver := ""
		if e.DocumentVersion > 0 {
			ver = strconv.Itoa(e.DocumentVersion)
		}
		auto := "non"
		if e.Auto {
			auto = "oui"
		}
		_ = w.Write([]string{
			e.At.Local().Format("2006-01-02 15:04:05"), csvCell(label), csvCell(historyDecisionLabels[e.Decision]),
			csvCell(by), csvCell(mail), csvCell(behalf), csvCell(e.DocumentTitle), ver, csvCell(e.WorkflowName),
			csvCell(e.StepName), strconv.Itoa(e.Round), csvCell(e.Comment), csvCell(e.Detail), e.ConsultedKind, e.ContentSHA256, auto,
		})
	}
	w.Flush()
	return nil
}
