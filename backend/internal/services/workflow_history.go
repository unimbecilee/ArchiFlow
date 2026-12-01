package services

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
)

// Catégories d'entrées de l'historique.
const (
	HistoryCatDecision     = "decision"     // approbation, rejet, renvoi
	HistoryCatFlow         = "flow"         // démarrage, reprise, annulation, fin
	HistoryCatAutomatic    = "automatic"    // étapes enchaînées, rappels, escalades, archivage
	HistoryCatConsultation = "consultation" // l'approbateur a ouvert le document
)

// HistoryPerson personne citée dans l'historique.
type HistoryPerson struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role,omitempty"`
}

// HistoryEntry une ligne de l'historique : qui a fait quoi, quand, sur quoi, avec quelles preuves.
type HistoryEntry struct {
	Key      string    `json:"key"`
	At       time.Time `json:"at"`
	Type     string    `json:"type"`
	Category string    `json:"category"`
	Auto     bool      `json:"automatic"`

	Actor      *HistoryPerson `json:"actor,omitempty"`
	OnBehalfOf *HistoryPerson `json:"on_behalf_of,omitempty"`

	InstanceID     uint   `json:"instance_id"`
	InstanceStatus string `json:"instance_status"`
	WorkflowID     uint   `json:"workflow_id"`
	WorkflowName   string `json:"workflow_name"`
	DocumentID     uint   `json:"document_id"`
	DocumentTitle  string `json:"document_title"`
	Round          int    `json:"round"`
	StepName       string `json:"step_name,omitempty"`

	Detail   string `json:"detail,omitempty"`
	Decision string `json:"decision,omitempty"`
	Comment  string `json:"comment,omitempty"`

	// Preuves attachées à une décision.
	DocumentVersion int    `json:"document_version,omitempty"`
	ContentSHA256   string `json:"content_sha256,omitempty"`
	Attested        bool   `json:"attested,omitempty"`
	ConsultedKind   string `json:"consulted_kind,omitempty"`
}

// HistoryFilter critères de recherche (champs vides ignorés).
type HistoryFilter struct {
	DocumentID uint
	InstanceID uint
	WorkflowID uint
	ActorID    uint
	Status     string
	Category   string
	Decision   string // APPROUVE | REJETE | RENVOYE
	Query      string
	From, To   *time.Time
}

func personOf(u *models.User, id uint) *HistoryPerson {
	if u == nil {
		return &HistoryPerson{ID: id, Name: fmt.Sprintf("Utilisateur #%d", id)}
	}
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name == "" {
		name = u.Email
	}
	return &HistoryPerson{ID: u.ID, Name: name, Email: u.Email, Role: u.Role}
}

func categoryOf(t string) (string, bool) {
	switch t {
	case models.WorkflowEventDecision, models.WorkflowEventDelegated, models.WorkflowEventReturned:
		return HistoryCatDecision, false
	case models.WorkflowEventStarted, models.WorkflowEventResubmitted, models.WorkflowEventCancelled, models.WorkflowEventFinished:
		return HistoryCatFlow, false
	default:
		return HistoryCatAutomatic, true
	}
}

// History reconstitue l'historique des circuits visibles par l'utilisateur, du plus récent au plus ancien.
// Retourne la page demandée et le total.
func (s *WorkflowService) History(userID uint, role string, f HistoryFilter, limit, offset int) ([]HistoryEntry, int, error) {
	all, err := s.buildHistory(userID, role, f)
	if err != nil {
		return nil, 0, err
	}
	total := len(all)
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return all[offset:end], total, nil
}

// HistoryAll : tout l'historique filtré (export).
func (s *WorkflowService) HistoryAll(userID uint, role string, f HistoryFilter) ([]HistoryEntry, error) {
	return s.buildHistory(userID, role, f)
}

func (s *WorkflowService) buildHistory(userID uint, role string, f HistoryFilter) ([]HistoryEntry, error) {
	raw, err := s.repo.HistoryData(repository.HistoryQuery{
		All:    models.RoleIsAdmin(role) || models.RoleCanViewOrgWorkflows(role),
		UserID: userID, DocumentID: f.DocumentID, InstanceID: f.InstanceID, WorkflowID: f.WorkflowID,
		ActorID: f.ActorID, Status: f.Status, From: f.From, To: f.To,
	})
	if err != nil {
		return nil, err
	}
	insts := map[uint]*models.WorkflowInstance{}
	for i := range raw.Instances {
		insts[raw.Instances[i].ID] = &raw.Instances[i]
	}
	user := func(id uint) *HistoryPerson {
		if u, ok := raw.Users[id]; ok {
			return personOf(&u, id)
		}
		return personOf(nil, id)
	}
	base := func(instID uint) HistoryEntry {
		e := HistoryEntry{InstanceID: instID}
		if in := insts[instID]; in != nil {
			e.InstanceStatus = in.Status
			e.WorkflowID = in.WorkflowID
			e.DocumentID = in.DocumentID
			if in.Workflow != nil {
				e.WorkflowName = in.Workflow.Name
			}
			if in.Document != nil {
				e.DocumentTitle = in.Document.Title
			}
		}
		return e
	}

	type approvalKey struct {
		inst, step uint
		round      int
		approver   uint
	}
	approvals := map[approvalKey]*models.WorkflowApproval{}
	used := map[uint]bool{}
	for i := range raw.Approvals {
		a := &raw.Approvals[i]
		approvals[approvalKey{a.InstanceID, a.StepID, a.Round, a.ApproverID}] = a
	}

	var out []HistoryEntry
	for i := range raw.Events {
		ev := &raw.Events[i]
		cat, auto := categoryOf(ev.Type)
		e := base(ev.InstanceID)
		e.Key = fmt.Sprintf("e%d", ev.ID)
		e.At, e.Type, e.Category, e.Auto = ev.CreatedAt, ev.Type, cat, auto
		e.Round, e.Detail = ev.Round, ev.Detail
		if ev.StepID != nil {
			e.StepName = raw.StepNames[*ev.StepID]
		}
		if ev.ActorID != nil {
			e.Actor = user(*ev.ActorID)
		}
		if (ev.Type == models.WorkflowEventDecision || ev.Type == models.WorkflowEventDelegated) && ev.ActorID != nil && ev.StepID != nil {
			if a := approvals[approvalKey{ev.InstanceID, *ev.StepID, ev.Round, *ev.ActorID}]; a != nil {
				used[a.ID] = true
				fillDecision(&e, a, user)
			}
		}
		out = append(out, e)
	}
	// Décisions sans événement correspondant (anciennes données) : on les montre quand même.
	for i := range raw.Approvals {
		a := &raw.Approvals[i]
		if used[a.ID] {
			continue
		}
		e := base(a.InstanceID)
		e.Key = fmt.Sprintf("a%d", a.ID)
		e.At, e.Type, e.Category, e.Round = a.DecidedAt, models.WorkflowEventDecision, HistoryCatDecision, a.Round
		e.StepName = raw.StepNames[a.StepID]
		e.Actor = user(a.ApproverID)
		fillDecision(&e, a, user)
		out = append(out, e)
	}
	for i := range raw.Consultations {
		c := &raw.Consultations[i]
		e := base(c.InstanceID)
		e.Key = fmt.Sprintf("c%d", c.ID)
		e.At, e.Type, e.Category, e.Round = c.ConsultedAt, "CONSULTATION", HistoryCatConsultation, c.Round
		e.Actor, e.ConsultedKind = user(c.UserID), c.Kind
		out = append(out, e)
	}

	// Filtres sur l'entrée finale.
	q := strings.ToLower(strings.TrimSpace(f.Query))
	filtered := out[:0]
	for _, e := range out {
		if f.Category != "" && e.Category != f.Category {
			continue
		}
		if f.Decision != "" && e.Decision != f.Decision {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{
				e.DocumentTitle, e.WorkflowName, e.StepName, e.Detail, e.Comment,
				personText(e.Actor), personText(e.OnBehalfOf),
			}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, e)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if !filtered[i].At.Equal(filtered[j].At) {
			return filtered[i].At.After(filtered[j].At)
		}
		return filtered[i].Key > filtered[j].Key
	})
	return filtered, nil
}

func personText(p *HistoryPerson) string {
	if p == nil {
		return ""
	}
	return p.Name + " " + p.Email
}

func fillDecision(e *HistoryEntry, a *models.WorkflowApproval, user func(uint) *HistoryPerson) {
	e.Decision, e.Comment = a.Decision, a.Comment
	e.DocumentVersion, e.ContentSHA256 = a.DocumentVersion, a.ContentSHA256
	e.Attested, e.ConsultedKind = a.Attested, a.ConsultedKind
	if a.OnBehalfOfID != nil {
		e.OnBehalfOf = user(*a.OnBehalfOfID)
	}
}
