package workflowrules

import (
	"errors"
	"testing"
	"time"

	"archiflow/backend/internal/models"
)

func u(id uint) *uint { return &id }

func steps3() []models.WorkflowStep {
	return []models.WorkflowStep{
		{ID: 1, StepOrder: 1, Name: "Responsable"},
		{ID: 2, StepOrder: 2, Name: "Confidentialité", ConditionClassifications: "CONFIDENTIEL"},
		{ID: 3, StepOrder: 3, Name: "Admin"},
	}
}

func TestStepAppliesAndNext(t *testing.T) {
	internal := &models.Document{Classification: "INTERNE"}
	conf := &models.Document{Classification: "confidentiel"}
	st := steps3()
	next, skipped := NextApplicableStep(st, 1, internal)
	if next == nil || next.ID != 3 || len(skipped) != 1 || skipped[0].ID != 2 {
		t.Fatalf("interne : étape 2 doit être ignorée, got next=%v skipped=%v", next, skipped)
	}
	next, skipped = NextApplicableStep(st, 1, conf)
	if next == nil || next.ID != 2 || len(skipped) != 0 {
		t.Fatalf("confidentiel : étape 2 doit s'appliquer (casse ignorée), got %v", next)
	}
	if next, _ = NextApplicableStep(st, 3, conf); next != nil {
		t.Fatal("après la dernière étape il n'y a plus de suite")
	}
	// document sans classification = INTERNE
	if StepApplies(&st[1], &models.Document{}) {
		t.Fatal("classification vide = INTERNE : étape confidentielle ignorée")
	}
	dept := &models.WorkflowStep{ConditionDepartments: "Finance, RH"}
	if !StepApplies(dept, &models.Document{Department: "rh"}) || StepApplies(dept, &models.Document{Department: "IT"}) {
		t.Fatal("condition de département incorrecte")
	}
}

func TestResolveWorkflow(t *testing.T) {
	ws := []models.Workflow{
		{ID: 1, Name: "Validation Document", IsActive: true},
		{ID: 2, Name: "Express", IsActive: true, AutoClassifications: "PUBLIC", AutoPriority: 10},
		{ID: 3, Name: "Public renforcé", IsActive: true, AutoClassifications: "PUBLIC", AutoPriority: 20},
		{ID: 4, Name: "Inactif", IsActive: false, AutoClassifications: "PUBLIC", AutoPriority: 99},
	}
	if w := ResolveWorkflow(ws, &models.Document{Classification: "PUBLIC"}); w == nil || w.ID != 3 {
		t.Fatalf("la priorité la plus haute (actif) doit gagner, got %v", w)
	}
	if w := ResolveWorkflow(ws, &models.Document{Classification: "INTERNE"}); w != nil {
		t.Fatal("aucune règle pour INTERNE : le défaut s'applique côté service")
	}
}

func TestRequiredApprovals(t *testing.T) {
	three := []models.WorkflowApprover{{RoleName: "manager"}, {RoleName: "validator"}, {RoleName: "admin"}}
	cases := []struct {
		step models.WorkflowStep
		want int
	}{
		{models.WorkflowStep{ApprovalType: models.StepApprovalSimple, Approvers: three}, 1},
		{models.WorkflowStep{ApprovalType: models.StepApprovalMultiple, Approvers: three}, 3},
		{models.WorkflowStep{ApprovalType: models.StepApprovalMultiple, RequiredApprovals: 1, Approvers: three}, 3},
		{models.WorkflowStep{ApprovalType: models.StepApprovalParallel, RequiredApprovals: 2, Approvers: three}, 2},
		{models.WorkflowStep{ApprovalType: models.StepApprovalParallel, Approvers: three}, 3},
		{models.WorkflowStep{ApprovalType: models.StepApprovalParallel}, 1},
	}
	for i, c := range cases {
		if got := RequiredApprovals(&c.step); got != c.want {
			t.Fatalf("cas %d : got %d want %d", i, got, c.want)
		}
	}
	q := &models.WorkflowStep{ApprovalType: models.StepApprovalParallel, RequiredApprovals: 2}
	if StepSatisfied(q, 1) || !StepSatisfied(q, 2) {
		t.Fatal("quorum 2 : 1 insuffisant, 2 suffisant")
	}
}

func TestCanApproveAndDelegation(t *testing.T) {
	step := &models.WorkflowStep{
		Approvers:    []models.WorkflowApprover{{RoleName: models.RoleManager}, {UserID: u(42)}},
		EscalateRole: models.RoleValidator,
	}
	if ok, _ := (ApproverContext{UserID: 7, Role: models.RoleManager}).CanApprove(step, false); !ok {
		t.Fatal("manager par rôle")
	}
	if ok, _ := (ApproverContext{UserID: 42, Role: models.RoleUser}).CanApprove(step, false); !ok {
		t.Fatal("approbateur nommé")
	}
	if ok, _ := (ApproverContext{UserID: 9, Role: models.RoleUser}).CanApprove(step, false); ok {
		t.Fatal("un simple utilisateur ne décide pas")
	}
	// délégué : agit pour le manager 7
	del := ApproverContext{UserID: 9, Role: models.RoleUser, Delegators: []DelegatorRef{{UserID: 7, Role: models.RoleManager}}}
	ok, on := del.CanApprove(step, false)
	if !ok || on == nil || *on != 7 {
		t.Fatalf("délégation : got ok=%v on=%v", ok, on)
	}
	// délégation d'une personne qui n'est pas approbatrice : inutile
	bad := ApproverContext{UserID: 9, Role: models.RoleUser, Delegators: []DelegatorRef{{UserID: 5, Role: models.RoleUser}}}
	if ok, _ := bad.CanApprove(step, false); ok {
		t.Fatal("la délégation ne donne que les droits du délégant")
	}
	// escalade : le validateur n'est habilité qu'après dépassement du délai
	val := ApproverContext{UserID: 11, Role: models.RoleValidator}
	if ok, _ := val.CanApprove(step, false); ok {
		t.Fatal("pas encore escaladé")
	}
	if ok, _ := val.CanApprove(step, true); !ok {
		t.Fatal("escalade : le validateur devient habilité")
	}
}

func TestCheckSeparation(t *testing.T) {
	prior := map[uint]uint{5: 100} // la personne 5 a déjà décidé l'étape 100
	if err := CheckSeparation(true, 1, 200, []uint{1}, prior); !errors.Is(err, ErrSelfApproval) {
		t.Fatalf("auto-validation : %v", err)
	}
	if err := CheckSeparation(true, 1, 200, []uint{5}, prior); !errors.Is(err, ErrSameApproverTwice) {
		t.Fatalf("deux étapes : %v", err)
	}
	if err := CheckSeparation(true, 1, 100, []uint{5}, prior); err != nil {
		t.Fatalf("même étape (quorum) autorisée : %v", err)
	}
	if err := CheckSeparation(true, 1, 200, []uint{9, 5}, prior); !errors.Is(err, ErrSameApproverTwice) {
		t.Fatal("le délégant compte aussi")
	}
	if err := CheckSeparation(false, 1, 200, []uint{1, 5}, prior); err != nil {
		t.Fatalf("séparation désactivée : %v", err)
	}
}

func TestSLAReminderEscalation(t *testing.T) {
	start := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	inst := &models.WorkflowInstance{StartedAt: start}
	step := &models.WorkflowStep{SLAHours: 48, ReminderHours: 12}

	if EscalationDue(step, inst, start.Add(47*time.Hour)) {
		t.Fatal("avant l'échéance")
	}
	if !EscalationDue(step, inst, start.Add(49*time.Hour)) {
		t.Fatal("après l'échéance")
	}
	esc := start.Add(49 * time.Hour)
	inst.EscalatedAt = &esc
	if EscalationDue(step, inst, start.Add(60*time.Hour)) {
		t.Fatal("une seule escalade")
	}
	if !IsOverdue(step, inst, start.Add(60*time.Hour)) {
		t.Fatal("reste en retard")
	}
	if EscalationDue(&models.WorkflowStep{}, &models.WorkflowInstance{StartedAt: start}, start.Add(999*time.Hour)) {
		t.Fatal("sans SLA, jamais d'escalade")
	}

	// rappels
	inst2 := &models.WorkflowInstance{StartedAt: start}
	if ReminderDue(step, inst2, start.Add(11*time.Hour)) {
		t.Fatal("trop tôt pour le premier rappel")
	}
	if !ReminderDue(step, inst2, start.Add(12*time.Hour)) {
		t.Fatal("premier rappel dû à 12 h")
	}
	last := start.Add(12 * time.Hour)
	inst2.LastReminderAt = &last
	if ReminderDue(step, inst2, start.Add(20*time.Hour)) || !ReminderDue(step, inst2, start.Add(24*time.Hour)) {
		t.Fatal("intervalle entre rappels")
	}
	// début d'étape distinct du début d'instance
	ss := start.Add(100 * time.Hour)
	inst3 := &models.WorkflowInstance{StartedAt: start, StepStartedAt: &ss}
	if IsOverdue(step, inst3, ss.Add(10*time.Hour)) {
		t.Fatal("le délai court depuis le début de l'étape")
	}
	if ReminderInterval(&models.WorkflowStep{}) != 24*time.Hour {
		t.Fatal("rappel par défaut : 24 h")
	}
}
