// Package workflowrules regroupe les règles pures du moteur de workflow (sans base de données) :
// habilitation à décider, délégation, séparation des tâches, quorum, conditions d'étape, routage,
// délais et escalade. Elles sont partagées par le dépôt et le service, et testées isolément.
package workflowrules

import (
	"errors"
	"strings"
	"time"

	"archiflow/backend/internal/models"
)

// Erreurs métier (le handler les traduit en codes HTTP).
var (
	ErrAttestationRequired  = errors.New("l'attestation de lecture est obligatoire")
	ErrConsultationRequired = errors.New("ouvrez l'aperçu ou téléchargez le document avant de décider")
	ErrNotApprover          = errors.New("vous n'êtes pas approbateur de cette étape")
	ErrSelfApproval         = errors.New("le demandeur ne peut pas valider sa propre demande")
	ErrSameApproverTwice    = errors.New("une même personne ne peut pas décider deux étapes du même circuit")
	ErrAlreadyDecided       = errors.New("vous avez déjà décidé sur cette étape")
	ErrCommentRequired      = errors.New("un commentaire est obligatoire pour rejeter ou renvoyer un document")
	ErrInvalidDecision      = errors.New("décision invalide")
	ErrNotInProgress        = errors.New("la validation n'est plus en cours")
)

// Durée de rappel par défaut quand une étape n'en définit pas.
const DefaultReminderHours = 24

// ---------------------------------------------------------------- listes et conditions

func splitList(csv string) []string {
	var out []string
	for _, p := range strings.Split(csv, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ListContains indique si value figure (sans tenir compte de la casse) dans la liste csv.
func ListContains(csv, value string) bool {
	for _, p := range splitList(csv) {
		if strings.EqualFold(p, strings.TrimSpace(value)) {
			return true
		}
	}
	return false
}

// DocumentClassification renvoie la classification effective (INTERNE par défaut).
func DocumentClassification(doc *models.Document) string {
	if doc == nil || strings.TrimSpace(doc.Classification) == "" {
		return models.ClassificationInternal
	}
	return doc.Classification
}

// StepApplies : une étape sans condition s'applique toujours ; sinon la classification ET le
// département du document doivent correspondre aux listes renseignées.
func StepApplies(step *models.WorkflowStep, doc *models.Document) bool {
	if step == nil {
		return false
	}
	if strings.TrimSpace(step.ConditionClassifications) != "" &&
		!ListContains(step.ConditionClassifications, DocumentClassification(doc)) {
		return false
	}
	if strings.TrimSpace(step.ConditionDepartments) != "" {
		dept := ""
		if doc != nil {
			dept = doc.Department
		}
		if !ListContains(step.ConditionDepartments, dept) {
			return false
		}
	}
	return true
}

// NextApplicableStep renvoie la première étape applicable d'ordre > afterOrder et les étapes
// ignorées en chemin. steps doit être trié par ordre croissant.
func NextApplicableStep(steps []models.WorkflowStep, afterOrder int, doc *models.Document) (next *models.WorkflowStep, skipped []models.WorkflowStep) {
	for i := range steps {
		st := steps[i]
		if st.StepOrder <= afterOrder {
			continue
		}
		if StepApplies(&st, doc) {
			return &steps[i], skipped
		}
		skipped = append(skipped, st)
	}
	return nil, skipped
}

// ResolveWorkflow choisit automatiquement un workflow actif selon la classification du document
// (priorité la plus haute, puis identifiant le plus bas). Renvoie nil si aucune règle ne correspond.
func ResolveWorkflow(candidates []models.Workflow, doc *models.Document) *models.Workflow {
	class := DocumentClassification(doc)
	var best *models.Workflow
	for i := range candidates {
		w := &candidates[i]
		if !w.IsActive || strings.TrimSpace(w.AutoClassifications) == "" || !ListContains(w.AutoClassifications, class) {
			continue
		}
		if best == nil || w.AutoPriority > best.AutoPriority || (w.AutoPriority == best.AutoPriority && w.ID < best.ID) {
			best = w
		}
	}
	return best
}

// ---------------------------------------------------------------- quorum

// RequiredApprovals : nombre d'approbateurs distincts nécessaires pour clore l'étape.
//
//	SIMPLE → 1 ; MULTIPLE → un par approbateur désigné (unanimité) ; PARALLELE → quorum fixé
//	(par défaut tous les approbateurs désignés).
func RequiredApprovals(step *models.WorkflowStep) int {
	if step == nil {
		return 1
	}
	designated := len(step.Approvers)
	if designated < 1 {
		designated = 1
	}
	switch step.ApprovalType {
	case models.StepApprovalMultiple:
		return designated
	case models.StepApprovalParallel:
		if step.RequiredApprovals > 0 {
			return step.RequiredApprovals
		}
		return designated
	default:
		return 1
	}
}

// StepSatisfied indique si le nombre d'approbateurs distincts suffit à clore l'étape.
func StepSatisfied(step *models.WorkflowStep, distinctApprovals int) bool {
	return distinctApprovals >= RequiredApprovals(step)
}

// ---------------------------------------------------------------- habilitation et délégation

// DelegatorRef identifie une personne qui a délégué ses décisions à l'utilisateur courant.
type DelegatorRef struct {
	UserID uint
	Role   string
}

// ApproverContext : l'utilisateur qui tente de décider, avec les délégations actives qui le visent.
type ApproverContext struct {
	UserID     uint
	Role       string
	Delegators []DelegatorRef
}

func directlyApprover(step *models.WorkflowStep, userID uint, role string) bool {
	if step == nil {
		return false
	}
	for _, a := range step.Approvers {
		if a.UserID != nil && *a.UserID == userID {
			return true
		}
		if a.RoleName != "" && models.RoleMatchesStepApprover(a.RoleName, role) {
			return true
		}
	}
	return false
}

func escalationTarget(step *models.WorkflowStep, userID uint, role string) bool {
	if step == nil {
		return false
	}
	if step.EscalateUserID != nil && *step.EscalateUserID == userID {
		return true
	}
	return step.EscalateRole != "" && models.RoleMatchesStepApprover(step.EscalateRole, role)
}

// CanApprove : l'utilisateur peut-il décider sur cette étape ? onBehalfOf est renseigné quand il
// agit en tant que délégué. escalated indique que le délai de l'étape est dépassé : la personne
// ou le rôle d'escalade devient alors habilité.
func (c ApproverContext) CanApprove(step *models.WorkflowStep, escalated bool) (ok bool, onBehalfOf *uint) {
	if directlyApprover(step, c.UserID, c.Role) {
		return true, nil
	}
	if escalated && escalationTarget(step, c.UserID, c.Role) {
		return true, nil
	}
	for _, d := range c.Delegators {
		if directlyApprover(step, d.UserID, d.Role) || (escalated && escalationTarget(step, d.UserID, d.Role)) {
			id := d.UserID
			return true, &id
		}
	}
	return false, nil
}

// ---------------------------------------------------------------- séparation des tâches

// CheckSeparation applique le principe des quatre yeux. actors contient la personne qui décide et,
// s'il y a délégation, le titulaire de l'habilitation. priorDeciders associe chaque personne qui a
// déjà décidé dans le tour courant à l'étape concernée.
func CheckSeparation(enforce bool, initiatorID, currentStepID uint, actors []uint, priorDeciders map[uint]uint) error {
	if !enforce {
		return nil
	}
	for _, id := range actors {
		if id == initiatorID {
			return ErrSelfApproval
		}
		if stepID, ok := priorDeciders[id]; ok && stepID != currentStepID {
			return ErrSameApproverTwice
		}
	}
	return nil
}

// ---------------------------------------------------------------- délais, rappels, escalade

// StepStart renvoie le début effectif de l'étape courante.
func StepStart(inst *models.WorkflowInstance) time.Time {
	if inst.StepStartedAt != nil {
		return *inst.StepStartedAt
	}
	return inst.StartedAt
}

// StepDueAt : échéance de l'étape (nil si aucun délai).
func StepDueAt(step *models.WorkflowStep, inst *models.WorkflowInstance) *time.Time {
	if step == nil || step.SLAHours <= 0 {
		return nil
	}
	d := StepStart(inst).Add(time.Duration(step.SLAHours) * time.Hour)
	return &d
}

// IsOverdue : le délai de l'étape est dépassé.
func IsOverdue(step *models.WorkflowStep, inst *models.WorkflowInstance, now time.Time) bool {
	due := StepDueAt(step, inst)
	return due != nil && now.After(*due)
}

// EscalationDue : le délai est dépassé et l'escalade n'a pas encore eu lieu.
func EscalationDue(step *models.WorkflowStep, inst *models.WorkflowInstance, now time.Time) bool {
	return inst.EscalatedAt == nil && IsOverdue(step, inst, now)
}

// ReminderInterval : intervalle entre deux rappels.
func ReminderInterval(step *models.WorkflowStep) time.Duration {
	h := DefaultReminderHours
	if step != nil && step.ReminderHours > 0 {
		h = step.ReminderHours
	}
	return time.Duration(h) * time.Hour
}

// ReminderDue : un rappel est dû si l'intervalle est écoulé depuis le début de l'étape et depuis
// le dernier rappel.
func ReminderDue(step *models.WorkflowStep, inst *models.WorkflowInstance, now time.Time) bool {
	iv := ReminderInterval(step)
	if now.Before(StepStart(inst).Add(iv)) {
		return false
	}
	return inst.LastReminderAt == nil || !now.Before(inst.LastReminderAt.Add(iv))
}
