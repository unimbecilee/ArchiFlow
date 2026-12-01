package services_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"archiflow/backend/internal/dto"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/seed"
	"archiflow/backend/internal/services"
	"archiflow/backend/internal/workflowrules"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Tests d'intégration du moteur de workflow sur une vraie base PostgreSQL.
// Ils sont ignorés sans WF_TEST_DATABASE_URL, par exemple :
//   docker run -d --rm -p 55432:5432 -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=wf postgres:16
//   WF_TEST_DATABASE_URL="postgres://postgres:pw@localhost:55432/wf?sslmode=disable" go test ./internal/services -run Workflow

type recordedNotif struct {
	userID uint
	typ    string
}

type recorder struct {
	mu   sync.Mutex
	sent []recordedNotif
}

func (r *recorder) Send(userID uint, typ, title, message, link string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, recordedNotif{userID, typ})
	return nil
}

func (r *recorder) SendMany(ids []uint, typ, title, message, link string) {
	for _, id := range ids {
		_ = r.Send(id, typ, title, message, link)
	}
}

func (r *recorder) count(typ string, userID uint) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, s := range r.sent {
		if s.typ == typ && (userID == 0 || s.userID == userID) {
			n++
		}
	}
	return n
}

type env struct {
	t     *testing.T
	db    *gorm.DB
	svc   *services.WorkflowService
	del   *services.WorkflowDelegationService
	repo  *repository.WorkflowRepository
	users repository.UserRepository
	rec   *recorder
	seq   int
}

func newEnv(t *testing.T) *env {
	url := os.Getenv("WF_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("WF_TEST_DATABASE_URL non défini")
	}
	db := openIsolated(t, url, "wf_services")
	if err := db.AutoMigrate(&models.User{}, &models.Folder{}, &models.Document{}, &models.DocumentVersion{},
		&models.Workflow{}, &models.WorkflowStep{}, &models.WorkflowApprover{}, &models.WorkflowInstance{},
		&models.WorkflowApproval{}, &models.WorkflowDelegation{}, &models.WorkflowEvent{}, &models.WorkflowConsultation{}, &models.DocumentComment{}); err != nil {
		t.Fatalf("migration : %v", err)
	}
	seed.SyncSystemWorkflows(db)
	repo := repository.NewWorkflowRepository(db)
	users := repository.NewUserRepository(db)
	rec := &recorder{}
	e := &env{t: t, db: db, repo: repo, users: users, rec: rec}
	e.svc = services.NewWorkflowServiceWithNotifier(repo, repository.NewDocumentRepository(db), repository.NewCollaborationRepository(db), users, rec, nil)
	e.del = services.NewWorkflowDelegationServiceWithNotifier(repo, users, rec, nil)
	return e
}

func (e *env) user(role string) *models.User {
	e.seq++
	u := &models.User{Email: fmt.Sprintf("%s%d@test.local", role, e.seq), PasswordHash: "x", Role: role, IsActive: true}
	if err := e.users.Create(u); err != nil {
		e.t.Fatal(err)
	}
	return u
}

func (e *env) doc(owner *models.User, classification string) *models.Document {
	d := &models.Document{Title: "Contrat", OwnerID: owner.ID, Status: models.DocumentStatusDraft, Classification: classification,
		CurrentVersionNumber: 1, ContentSHA256: "abc123"}
	if err := e.db.Create(d).Error; err != nil {
		e.t.Fatal(err)
	}
	e.db.Create(&models.DocumentVersion{DocumentID: d.ID, VersionNumber: 1})
	return d
}

func (e *env) newVersion(d *models.Document, n int) {
	e.db.Create(&models.DocumentVersion{DocumentID: d.ID, VersionNumber: n})
	e.db.Model(&models.Document{}).Where("id = ?", d.ID).Update("current_version_number", n)
}

// decide : consulte puis décide (cas nominal).
func (e *env) decide(inst *models.WorkflowInstance, u *models.User, decision string) error {
	e.svc.RecordConsultation(inst.DocumentID, u.ID, u.Role, models.ConsultationPreview)
	return e.svc.Decide(inst.ID, services.DecisionInput{Decision: decision, Comment: "ok", Attested: true, ActorID: u.ID, ActorRole: u.Role})
}

func (e *env) reload(id uint) *models.WorkflowInstance {
	inst, err := e.repo.GetInstance(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return inst
}

func (e *env) docStatus(id uint) string {
	var d models.Document
	e.db.First(&d, id)
	return d.Status
}

func (e *env) eventTypes(id uint) []string {
	ev, _ := e.repo.ListEvents(id)
	out := make([]string, 0, len(ev))
	for _, x := range ev {
		out = append(out, x.Type)
	}
	return out
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func mustErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("erreur attendue %v, obtenue %v", want, got)
	}
}

func TestWorkflowSyncIsIdempotentAndUpgradesExisting(t *testing.T) {
	e := newEnv(t)
	// Simule une base existante : ancien circuit à deux étapes sans les nouveaux champs.
	var wf models.Workflow
	e.db.Where("name = ?", models.WorkflowNameValidation).First(&wf)
	e.db.Exec("UPDATE workflow_steps SET step_order = 2, sla_hours = 0 WHERE workflow_id = ? AND name = 'Administrateur'", wf.ID)
	e.db.Exec("DELETE FROM workflow_approvers WHERE step_id IN (SELECT id FROM workflow_steps WHERE workflow_id = ? AND name = 'Contrôle de confidentialité')", wf.ID)
	e.db.Exec("DELETE FROM workflow_steps WHERE workflow_id = ? AND name = 'Contrôle de confidentialité'", wf.ID)
	var adminStepID uint
	e.db.Raw("SELECT id FROM workflow_steps WHERE workflow_id = ? AND name = 'Administrateur'", wf.ID).Scan(&adminStepID)

	seed.SyncSystemWorkflows(db(e))
	seed.SyncSystemWorkflows(db(e))

	steps, _ := e.repo.ListWorkflowSteps(wf.ID)
	if len(steps) != 3 {
		t.Fatalf("3 étapes attendues, got %d", len(steps))
	}
	if steps[2].Name != "Administrateur" || steps[2].ID != adminStepID || steps[2].SLAHours != 72 {
		t.Fatalf("l'étape existante doit être conservée (même ID) et mise à niveau : %+v", steps[2])
	}
	if steps[1].ConditionClassifications != models.ClassificationConfidential {
		t.Fatalf("étape conditionnelle absente : %+v", steps[1])
	}
	var n int64
	e.db.Model(&models.Workflow{}).Count(&n)
	if n != 3 {
		t.Fatalf("3 circuits système, got %d", n)
	}
}

func db(e *env) *gorm.DB { return e.db }

func TestWorkflowStandardInternalSkipsConfidentialStep(t *testing.T) {
	e := newEnv(t)
	admin, manager, owner := e.user(models.RoleAdmin), e.user(models.RoleManager), e.user(models.RoleUser)
	d := e.doc(owner, models.ClassificationInternal)

	inst, err := e.svc.StartValidation(d.ID, owner.ID, "svp")
	if err != nil {
		t.Fatal(err)
	}
	if inst.Workflow.Name != models.WorkflowNameValidation || inst.Round != 1 || inst.StepStartedAt == nil {
		t.Fatalf("circuit standard attendu : %+v", inst)
	}
	if e.docStatus(d.ID) != models.DocumentStatusValidation {
		t.Fatal("le document doit passer en validation")
	}
	// Sans consultation ni attestation : refusé.
	mustErr(t, e.svc.Decide(inst.ID, services.DecisionInput{Decision: models.ApprovalDecisionApprove, Attested: false, ActorID: manager.ID, ActorRole: manager.Role}), workflowrules.ErrAttestationRequired)
	mustErr(t, e.svc.Decide(inst.ID, services.DecisionInput{Decision: models.ApprovalDecisionApprove, Attested: true, ActorID: manager.ID, ActorRole: manager.Role}), workflowrules.ErrConsultationRequired)
	// Rejet sans commentaire : refusé.
	e.svc.RecordConsultation(d.ID, manager.ID, manager.Role, models.ConsultationDownload)
	mustErr(t, e.svc.Decide(inst.ID, services.DecisionInput{Decision: models.ApprovalDecisionReject, Attested: true, ActorID: manager.ID, ActorRole: manager.Role}), workflowrules.ErrCommentRequired)
	// Un simple utilisateur n'est pas approbateur ; la consultation d'un non-approbateur n'est pas retenue.
	other := e.user(models.RoleUser)
	e.svc.RecordConsultation(d.ID, other.ID, other.Role, models.ConsultationPreview)
	mustErr(t, e.svc.Decide(inst.ID, services.DecisionInput{Decision: models.ApprovalDecisionApprove, Attested: true, ActorID: other.ID, ActorRole: other.Role}), workflowrules.ErrNotApprover)

	if err := e.decide(inst, manager, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	cur := e.reload(inst.ID)
	if cur.CurrentStep == nil || cur.CurrentStep.Name != "Administrateur" {
		t.Fatalf("l'étape confidentialité doit être ignorée, étape courante : %+v", cur.CurrentStep)
	}
	if !contains(e.eventTypes(inst.ID), models.WorkflowEventStepSkipped) {
		t.Fatal("l'étape ignorée doit être tracée")
	}
	mustErr(t, e.decide(inst, manager, models.ApprovalDecisionApprove), workflowrules.ErrNotApprover)
	if err := e.decide(inst, admin, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if got := e.reload(inst.ID).Status; got != models.WorkflowInstanceApproved {
		t.Fatalf("approuvé attendu, got %s", got)
	}
	if e.docStatus(d.ID) != models.DocumentStatusApproved {
		t.Fatal("document approuvé attendu")
	}
	if e.rec.count(services.NotifTypeWorkflowApproved, owner.ID) != 1 {
		t.Fatal("le demandeur doit être notifié")
	}
	// La preuve est conservée sur la décision.
	appr, _ := e.repo.ListApprovals(inst.ID)
	if len(appr) != 2 || !appr[0].Attested || appr[0].ConsultedKind == "" || appr[0].DocumentVersion != 1 || appr[0].ContentSHA256 != "abc123" {
		t.Fatalf("preuve de décision incomplète : %+v", appr)
	}
}

func TestWorkflowConfidentialAddsSecondControllerAndSeparation(t *testing.T) {
	e := newEnv(t)
	admin, mgr1, val, owner := e.user(models.RoleAdmin), e.user(models.RoleManager), e.user(models.RoleValidator), e.user(models.RoleUser)
	d := e.doc(owner, models.ClassificationConfidential)
	inst, err := e.svc.StartValidation(d.ID, owner.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.decide(inst, mgr1, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if cur := e.reload(inst.ID).CurrentStep; cur == nil || cur.Name != "Contrôle de confidentialité" {
		t.Fatalf("étape confidentialité attendue, got %+v", cur)
	}
	// Quatre yeux : la personne qui a validé l'étape 1 ne peut pas valider l'étape 2.
	mustErr(t, e.decide(inst, mgr1, models.ApprovalDecisionApprove), workflowrules.ErrSameApproverTwice)
	if err := e.decide(inst, val, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	// L'admin a seulement ici l'étape finale.
	if err := e.decide(inst, admin, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if e.reload(inst.ID).Status != models.WorkflowInstanceApproved {
		t.Fatal("approuvé attendu")
	}
}

func TestWorkflowSeparationInitiatorAndStartChecks(t *testing.T) {
	e := newEnv(t)
	// Un seul admin qui est aussi le demandeur : le circuit ne peut pas aboutir → refus explicite au démarrage.
	admin := e.user(models.RoleAdmin)
	d := e.doc(admin, models.ClassificationInternal)
	if _, err := e.svc.StartValidation(d.ID, admin.ID, ""); err == nil {
		t.Fatal("démarrage doit échouer : aucun approbateur disponible hors demandeur")
	}
	// Avec un second administrateur et un responsable, le demandeur-admin ne peut toujours pas se valider.
	admin2, mgr := e.user(models.RoleAdmin), e.user(models.RoleManager)
	inst, err := e.svc.StartValidation(d.ID, admin.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	mustErr(t, e.decide(inst, admin, models.ApprovalDecisionApprove), workflowrules.ErrSelfApproval)
	if err := e.decide(inst, mgr, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if err := e.decide(inst, admin2, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowReturnForCorrectionAndResubmit(t *testing.T) {
	e := newEnv(t)
	admin, mgr, owner := e.user(models.RoleAdmin), e.user(models.RoleManager), e.user(models.RoleUser)
	d := e.doc(owner, models.ClassificationInternal)
	inst, _ := e.svc.StartValidation(d.ID, owner.ID, "")
	e.svc.RecordConsultation(d.ID, mgr.ID, mgr.Role, models.ConsultationPreview)
	mustErr(t, e.svc.ReturnForCorrection(inst.ID, mgr.ID, mgr.Role, "", true), workflowrules.ErrCommentRequired)
	if err := e.svc.ReturnForCorrection(inst.ID, mgr.ID, mgr.Role, "Annexe manquante", true); err != nil {
		t.Fatal(err)
	}
	cur := e.reload(inst.ID)
	if cur.Status != models.WorkflowInstanceReturned || cur.CurrentStepID != nil || cur.ReturnedAtVersion == nil {
		t.Fatalf("instance à corriger attendue : %+v", cur)
	}
	if e.docStatus(d.ID) != models.DocumentStatusDraft {
		t.Fatal("le document doit repasser en brouillon pour être corrigé")
	}
	if e.rec.count(services.NotifTypeWorkflowReturned, owner.ID) != 1 {
		t.Fatal("l'auteur doit être prévenu")
	}
	// Pas de reprise sans nouvelle version, ni par un tiers.
	if err := e.svc.Resubmit(inst.ID, owner.ID, ""); err == nil {
		t.Fatal("une nouvelle version est exigée")
	}
	e.newVersion(d, 2)
	if err := e.svc.Resubmit(inst.ID, mgr.ID, ""); err == nil {
		t.Fatal("seul le demandeur peut reprendre")
	}
	if err := e.svc.Resubmit(inst.ID, owner.ID, "corrigé"); err != nil {
		t.Fatal(err)
	}
	cur = e.reload(inst.ID)
	if cur.Status != models.WorkflowInstanceInProgress || cur.Round != 2 || cur.CurrentStep == nil || cur.CurrentStep.StepOrder != 1 {
		t.Fatalf("nouveau tour à la première étape attendu : %+v", cur)
	}
	// Au tour 2, le responsable peut décider de nouveau (nouvelle version, nouveau tour) — il lui faut consulter à nouveau.
	mustErr(t, e.svc.Decide(inst.ID, services.DecisionInput{Decision: models.ApprovalDecisionApprove, Attested: true, ActorID: mgr.ID, ActorRole: mgr.Role}), workflowrules.ErrConsultationRequired)
	if err := e.decide(inst, mgr, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if err := e.decide(inst, admin, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if e.reload(inst.ID).Status != models.WorkflowInstanceApproved {
		t.Fatal("approuvé attendu après reprise")
	}
	ev := e.eventTypes(inst.ID)
	if !contains(ev, models.WorkflowEventReturned) || !contains(ev, models.WorkflowEventResubmitted) {
		t.Fatalf("chronologie incomplète : %v", ev)
	}
}

func TestWorkflowRejectIsFinal(t *testing.T) {
	e := newEnv(t)
	mgr, owner := e.user(models.RoleManager), e.user(models.RoleUser)
	e.user(models.RoleAdmin)
	d := e.doc(owner, models.ClassificationInternal)
	inst, _ := e.svc.StartValidation(d.ID, owner.ID, "")
	e.svc.RecordConsultation(d.ID, mgr.ID, mgr.Role, models.ConsultationPreview)
	if err := e.svc.Reject(inst.ID, mgr.ID, mgr.Role, "Non conforme", true); err != nil {
		t.Fatal(err)
	}
	if e.reload(inst.ID).Status != models.WorkflowInstanceRejected || e.docStatus(d.ID) != models.DocumentStatusRejected {
		t.Fatal("rejet définitif attendu")
	}
	// Le motif du rejet apparaît dans la discussion, comme décision non supprimable.
	var cm models.DocumentComment
	if err := e.db.Where("document_id = ?", d.ID).First(&cm).Error; err != nil {
		t.Fatalf("motif absent de la discussion : %v", err)
	}
	if cm.Kind != "reject" || cm.Content != "Non conforme" || cm.AuthorID != mgr.ID {
		t.Fatalf("décision mal recopiée : %+v", cm)
	}
	collab := services.NewCollaborationService(repository.NewCollaborationRepository(e.db), repository.NewDocumentRepository(e.db), e.users, e.repo, "docs", nil)
	if err := collab.DeleteComment(d.ID, cm.ID, mgr.ID, mgr.Role); err == nil {
		t.Fatal("une décision de validation ne doit pas pouvoir être supprimée")
	}
}

func TestWorkflowQuorumParallel(t *testing.T) {
	e := newEnv(t)
	admin, m1, m2, m3, owner := e.user(models.RoleAdmin), e.user(models.RoleManager), e.user(models.RoleManager), e.user(models.RoleManager), e.user(models.RoleUser)
	wf, err := e.svc.AdminCreateWorkflow(admin.ID, dto.AdminCreateWorkflowRequest{
		Name: "Comité", Steps: []dto.AdminWorkflowStepInput{{
			Name: "Comité", StepOrder: 1, ApprovalType: models.StepApprovalParallel, RequiredApprovals: 2,
			Approvers: []dto.AdminWorkflowApproverInput{{RoleName: models.RoleManager}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := e.doc(owner, models.ClassificationInternal)
	inst, err := e.svc.StartInstance(wf.ID, d.ID, owner.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.decide(inst, m1, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if e.reload(inst.ID).Status != models.WorkflowInstanceInProgress {
		t.Fatal("quorum 2 : une approbation ne suffit pas")
	}
	mustErr(t, e.decide(inst, m1, models.ApprovalDecisionApprove), workflowrules.ErrAlreadyDecided)
	if err := e.decide(inst, m2, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if e.reload(inst.ID).Status != models.WorkflowInstanceApproved {
		t.Fatal("quorum atteint : approuvé")
	}
	_ = m3
}

func TestWorkflowDelegation(t *testing.T) {
	e := newEnv(t)
	admin, mgr, absentee, owner := e.user(models.RoleAdmin), e.user(models.RoleManager), e.user(models.RoleUser), e.user(models.RoleUser)
	d := e.doc(owner, models.ClassificationInternal)
	// Les rôles non approbateurs ne délèguent pas.
	if _, err := e.del.Create(owner.ID, owner.Role, mgr.ID, time.Now(), time.Now().Add(48*time.Hour), ""); err == nil {
		t.Fatal("un simple utilisateur ne délègue pas")
	}
	if _, err := e.del.Create(mgr.ID, mgr.Role, mgr.ID, time.Now(), time.Now().Add(48*time.Hour), ""); err == nil {
		t.Fatal("pas d'auto-délégation")
	}
	dg, err := e.del.Create(mgr.ID, mgr.Role, absentee.ID, time.Now().Add(-time.Hour), time.Now().Add(48*time.Hour), "congés")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.del.Create(absentee.ID, absentee.Role, mgr.ID, time.Now(), time.Now().Add(time.Hour), ""); err == nil {
		t.Fatal("un simple utilisateur ne délègue pas / boucle interdite")
	}
	inst, _ := e.svc.StartValidation(d.ID, owner.ID, "")
	// Le délégué voit la validation et peut décider « pour » le responsable.
	items, _ := e.svc.PendingApprovalItems(absentee.ID, absentee.Role)
	if len(items) != 1 || items[0].OnBehalfOf == nil || *items[0].OnBehalfOf != mgr.ID {
		t.Fatalf("le délégué doit voir la validation : %+v", items)
	}
	if err := e.decide(inst, absentee, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	appr, _ := e.repo.ListApprovals(inst.ID)
	if len(appr) != 1 || appr[0].OnBehalfOfID == nil || *appr[0].OnBehalfOfID != mgr.ID {
		t.Fatalf("la décision doit mentionner le délégant : %+v", appr)
	}
	if !contains(e.eventTypes(inst.ID), models.WorkflowEventDelegated) {
		t.Fatal("décision par délégation tracée")
	}
	// Le délégant, lui, a déjà « décidé » via son délégué : il ne peut pas décider l'étape 2 non plus.
	mustErr(t, e.decide(inst, mgr, models.ApprovalDecisionApprove), workflowrules.ErrNotApprover)
	// Révocation.
	if err := e.del.Revoke(dg.ID, absentee.ID, false); err == nil {
		t.Fatal("seul le délégant révoque")
	}
	if err := e.del.Revoke(dg.ID, mgr.ID, false); err != nil {
		t.Fatal(err)
	}
	items, _ = e.svc.PendingApprovalItems(absentee.ID, absentee.Role)
	if len(items) != 0 {
		t.Fatal("après révocation le délégué ne voit plus rien")
	}
	_ = admin
}

func TestWorkflowEscalationAndReminders(t *testing.T) {
	e := newEnv(t)
	admin, mgr, owner := e.user(models.RoleAdmin), e.user(models.RoleManager), e.user(models.RoleUser)
	d := e.doc(owner, models.ClassificationInternal)
	inst, _ := e.svc.StartValidation(d.ID, owner.ID, "")

	// Rien à faire tout de suite.
	if rep := e.svc.RunAutomation(); rep.Reminders != 0 || rep.Escalations != 0 {
		t.Fatalf("aucune action attendue : %+v", rep)
	}
	// 30 h plus tard : un rappel (intervalle 24 h) mais pas d'escalade (délai 48 h).
	past := time.Now().Add(-30 * time.Hour)
	e.repo.UpdateInstanceFields(inst.ID, map[string]any{"step_started_at": past})
	rep := e.svc.RunAutomation()
	if rep.Reminders != 1 || rep.Escalations != 0 {
		t.Fatalf("1 rappel attendu : %+v", rep)
	}
	if e.rec.count(services.NotifTypeWorkflowPending, mgr.ID) < 2 { // démarrage + rappel
		t.Fatal("le responsable doit être relancé")
	}
	// Idempotent : un second passage immédiat n'envoie rien de plus.
	if rep := e.svc.RunAutomation(); rep.Reminders != 0 || rep.Escalations != 0 {
		t.Fatalf("pas de doublon : %+v", rep)
	}
	// 50 h : escalade vers l'administrateur, une seule fois.
	e.repo.UpdateInstanceFields(inst.ID, map[string]any{"step_started_at": time.Now().Add(-50 * time.Hour), "last_reminder_at": time.Now()})
	rep = e.svc.RunAutomation()
	if rep.Escalations != 1 {
		t.Fatalf("1 escalade attendue : %+v", rep)
	}
	if e.rec.count(services.NotifTypeWorkflowEscalated, admin.ID) != 1 || e.rec.count(services.NotifTypeWorkflowEscalated, owner.ID) != 1 {
		t.Fatal("l'administrateur et le demandeur doivent être prévenus")
	}
	if rep := e.svc.RunAutomation(); rep.Escalations != 0 {
		t.Fatal("une seule escalade par étape")
	}
	cur := e.reload(inst.ID)
	if cur.EscalatedAt == nil {
		t.Fatal("escalade enregistrée")
	}
	due, overdue := e.svc.DueInfo(cur)
	if due == nil || !overdue {
		t.Fatal("échéance dépassée attendue")
	}
	if !contains(e.eventTypes(inst.ID), models.WorkflowEventEscalated) {
		t.Fatal("escalade tracée")
	}
	// Au passage à l'étape suivante, l'état d'escalade est remis à zéro.
	if err := e.decide(inst, mgr, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	next := e.reload(inst.ID)
	if next.EscalatedAt != nil || next.LastReminderAt != nil || next.CurrentStep.Name != "Administrateur" {
		t.Fatalf("nouvelle étape : délai remis à zéro attendu : %+v", next)
	}
}

func TestWorkflowAutoRoutingAndAutoArchive(t *testing.T) {
	e := newEnv(t)
	admin, mgr, owner := e.user(models.RoleAdmin), e.user(models.RoleManager), e.user(models.RoleUser)

	// Document public → circuit express (une seule validation).
	pub := e.doc(owner, models.ClassificationPublic)
	inst, err := e.svc.StartValidation(pub.ID, owner.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if inst.Workflow.Name != models.WorkflowNameExpress {
		t.Fatalf("circuit express attendu pour un document public, got %s", inst.Workflow.Name)
	}
	if err := e.decide(inst, mgr, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if e.reload(inst.ID).Status != models.WorkflowInstanceApproved {
		t.Fatal("une validation suffit en express")
	}

	// Archivage automatique : approuvé puis archivé sans action supplémentaire.
	wf, _ := e.repo.FindWorkflowByName(models.WorkflowNameArchive)
	doc := e.doc(mgr, models.ClassificationInternal)
	ai, err := e.svc.StartInstance(wf.ID, doc.ID, mgr.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.decide(ai, admin, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	var got models.Document
	e.db.First(&got, doc.ID)
	if !got.IsArchived || got.Status != "ARCHIVE" {
		t.Fatalf("le document doit être archivé automatiquement : %+v", got)
	}
	if !contains(e.eventTypes(ai.ID), models.WorkflowEventAutoAction) {
		t.Fatal("action automatique tracée")
	}
}

func TestWorkflowAdminCreateKeepsFalseFlags(t *testing.T) {
	e := newEnv(t)
	admin := e.user(models.RoleAdmin)
	off := false
	wf, err := e.svc.AdminCreateWorkflow(admin.ID, dto.AdminCreateWorkflowRequest{
		Name: "Souple", IsActive: &off, EnforceSeparation: &off, OnApproved: models.WorkflowActionArchive,
		Steps: []dto.AdminWorkflowStepInput{{Name: "S1", StepOrder: 1, ApprovalType: models.StepApprovalSimple,
			SLAHours: 24, ConditionClassifications: "confidentiel",
			Approvers: []dto.AdminWorkflowApproverInput{{RoleName: models.RoleManager}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if wf.IsActive || wf.EnforceSeparation || wf.OnApproved != models.WorkflowActionArchive {
		t.Fatalf("les false explicites doivent être conservés : %+v", wf)
	}
	if wf.Steps[0].ConditionClassifications != "CONFIDENTIEL" || wf.Steps[0].SLAHours != 24 {
		t.Fatalf("champs d'étape : %+v", wf.Steps[0])
	}
	// Validations d'administration.
	if _, err := e.svc.AdminCreateWorkflow(admin.ID, dto.AdminCreateWorkflowRequest{Name: "X",
		Steps: []dto.AdminWorkflowStepInput{{Name: "S", StepOrder: 1, ApprovalType: "SIMPLE", ConditionClassifications: "SECRET",
			Approvers: []dto.AdminWorkflowApproverInput{{RoleName: "manager"}}}}}); err == nil {
		t.Fatal("classification inconnue refusée")
	}
	// Circuit système : réglages protégés.
	sys, _ := e.repo.FindWorkflowByName(models.WorkflowNameValidation)
	flag := false
	if _, err := e.svc.AdminUpdateWorkflow(sys.ID, dto.AdminUpdateWorkflowRequest{EnforceSeparation: &flag}); err == nil {
		t.Fatal("les réglages d'un circuit système sont protégés")
	}
}

func TestWorkflowConcurrentDecisionsAreSerialised(t *testing.T) {
	e := newEnv(t)
	owner := e.user(models.RoleUser)
	admin := e.user(models.RoleAdmin)
	m1, m2 := e.user(models.RoleManager), e.user(models.RoleManager)
	// Étape « tous » : deux décisions simultanées ne doivent ni se perdre ni avancer deux fois.
	wf, err := e.svc.AdminCreateWorkflow(admin.ID, dto.AdminCreateWorkflowRequest{
		Name: "Unanimité", Steps: []dto.AdminWorkflowStepInput{
			{Name: "Tous", StepOrder: 1, ApprovalType: models.StepApprovalMultiple,
				Approvers: []dto.AdminWorkflowApproverInput{{UserID: &m1.ID}, {UserID: &m2.ID}}},
			{Name: "Final", StepOrder: 2, ApprovalType: models.StepApprovalSimple,
				Approvers: []dto.AdminWorkflowApproverInput{{RoleName: models.RoleAdmin}}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	d := e.doc(owner, models.ClassificationInternal)
	inst, err := e.svc.StartInstance(wf.ID, d.ID, owner.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	e.svc.RecordConsultation(d.ID, m1.ID, m1.Role, models.ConsultationPreview)
	e.svc.RecordConsultation(d.ID, m2.ID, m2.Role, models.ConsultationPreview)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, u := range []*models.User{m1, m2} {
		wg.Add(1)
		go func(i int, u *models.User) {
			defer wg.Done()
			errs[i] = e.svc.Decide(inst.ID, services.DecisionInput{Decision: models.ApprovalDecisionApprove, Attested: true, ActorID: u.ID, ActorRole: u.Role})
		}(i, u)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("les deux décisions doivent réussir : %v %v", errs[0], errs[1])
	}
	cur := e.reload(inst.ID)
	if cur.CurrentStep == nil || cur.CurrentStep.Name != "Final" {
		t.Fatalf("unanimité atteinte : étape finale attendue, got %+v", cur.CurrentStep)
	}
	n := 0
	for _, ty := range e.eventTypes(inst.ID) {
		if ty == models.WorkflowEventStepStarted {
			n++
		}
	}
	if n != 2 { // étape 1 au démarrage + étape 2 : jamais d'activation en double
		t.Fatalf("2 activations d'étape attendues, got %d", n)
	}
}

func TestWorkflowApproverCanReadConfidentialDocOnlyDuringTheirStep(t *testing.T) {
	e := newEnv(t)
	admin, val, mgr, owner := e.user(models.RoleAdmin), e.user(models.RoleValidator), e.user(models.RoleManager), e.user(models.RoleUser)
	wf, err := e.svc.AdminCreateWorkflow(admin.ID, dto.AdminCreateWorkflowRequest{
		Name: "Contrôle nominatif", Steps: []dto.AdminWorkflowStepInput{
			{Name: "Contrôleur", StepOrder: 1, ApprovalType: models.StepApprovalSimple, Approvers: []dto.AdminWorkflowApproverInput{{UserID: &val.ID}}},
			{Name: "Final", StepOrder: 2, ApprovalType: models.StepApprovalSimple, Approvers: []dto.AdminWorkflowApproverInput{{RoleName: models.RoleAdmin}}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	collab := services.NewCollaborationService(repository.NewCollaborationRepository(e.db), repository.NewDocumentRepository(e.db), e.users, e.repo, "docs", nil)
	d := e.doc(owner, models.ClassificationConfidential)

	if ok, _, _ := collab.CanAccess(d.ID, val.ID, val.Role); ok {
		t.Fatal("MAC : un document confidentiel d'autrui reste fermé hors validation")
	}
	inst, err := e.svc.StartInstance(wf.ID, d.ID, owner.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	ok, perms, _ := collab.CanAccess(d.ID, val.ID, val.Role)
	if !ok || len(perms) != 3 {
		t.Fatalf("l'approbateur de l'étape en cours lit et commente, sans modifier : ok=%v perms=%v", ok, perms)
	}
	for _, p := range perms {
		if p == models.PermWrite || p == models.PermShare {
			t.Fatalf("l'approbateur ne doit ni modifier ni partager : %v", perms)
		}
	}
	if ok, _, _ := collab.CanAccess(d.ID, mgr.ID, mgr.Role); ok {
		t.Fatal("un responsable non désigné reste exclu par le contrôle MAC")
	}
	if err := e.decide(inst, val, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if ok, _, _ := collab.CanAccess(d.ID, val.ID, val.Role); ok {
		t.Fatal("l'accès cesse quand l'étape de l'approbateur est passée")
	}
	if ok, _, _ := collab.CanAccess(d.ID, admin.ID, admin.Role); !ok {
		t.Fatal("l'administrateur garde l'accès")
	}
}

// openIsolated ouvre la base dans un schéma dédié au paquet de test : les paquets de test tournent en
// parallèle et ne doivent pas se supprimer mutuellement leurs tables.
func openIsolated(t *testing.T, url, schema string) *gorm.DB {
	t.Helper()
	admin, err := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connexion : %v", err)
	}
	if err := admin.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error; err != nil {
		t.Fatal(err)
	}
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	db, err := gorm.Open(postgres.Open(url+sep+"search_path="+schema), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connexion (schéma) : %v", err)
	}
	return db
}
