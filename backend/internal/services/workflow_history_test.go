package services_test

import (
	"testing"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/services"
)

func TestWorkflowHistoryUnifiedAndScoped(t *testing.T) {
	e := newEnv(t)
	admin, mgr, owner, stranger := e.user(models.RoleAdmin), e.user(models.RoleManager), e.user(models.RoleUser), e.user(models.RoleUser)
	d := e.doc(owner, models.ClassificationInternal)
	inst, _ := e.svc.StartValidation(d.ID, owner.ID, "À valider")
	e.svc.RecordConsultation(d.ID, mgr.ID, mgr.Role, models.ConsultationPreview)
	if err := e.svc.ReturnForCorrection(inst.ID, mgr.ID, mgr.Role, "Annexe manquante", true); err != nil {
		t.Fatal(err)
	}
	e.newVersion(d, 2)
	if err := e.svc.Resubmit(inst.ID, owner.ID, "corrigé"); err != nil {
		t.Fatal(err)
	}
	if err := e.decide(inst, mgr, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}
	if err := e.decide(inst, admin, models.ApprovalDecisionApprove); err != nil {
		t.Fatal(err)
	}

	rows, total, err := e.svc.History(owner.ID, owner.Role, services.HistoryFilter{DocumentID: d.ID}, 100, 0)
	if err != nil || total != len(rows) || total == 0 {
		t.Fatalf("historique du demandeur : %v total=%d", err, total)
	}
	// Ordre : du plus récent au plus ancien.
	for i := 1; i < len(rows); i++ {
		if rows[i].At.After(rows[i-1].At) {
			t.Fatal("l'historique doit être trié du plus récent au plus ancien")
		}
	}
	var returned, consult, approved *services.HistoryEntry
	for i := range rows {
		r := &rows[i]
		switch {
		case r.Type == models.WorkflowEventDecision && r.Decision == models.ApprovalDecisionReturn:
			returned = r
		case r.Type == "CONSULTATION":
			consult = r
		case r.Type == models.WorkflowEventDecision && r.Decision == models.ApprovalDecisionApprove && r.Actor != nil && r.Actor.ID == admin.ID:
			approved = r
		}
	}
	if returned == nil || returned.Comment != "Annexe manquante" || returned.Actor == nil || returned.Actor.ID != mgr.ID ||
		returned.StepName == "" || !returned.Attested || returned.DocumentTitle == "" || returned.WorkflowName == "" {
		t.Fatalf("la décision de renvoi doit porter qui, quoi, étape, commentaire, preuve : %+v", returned)
	}
	if consult == nil || consult.ConsultedKind != models.ConsultationPreview || consult.Actor.ID != mgr.ID {
		t.Fatalf("la consultation du document doit apparaître : %+v", consult)
	}
	if approved == nil || approved.Round != 2 || approved.DocumentVersion == 0 {
		t.Fatalf("l'approbation finale (tour 2, version validée) manque : %+v", approved)
	}

	// Filtres.
	dec, _, _ := e.svc.History(admin.ID, admin.Role, services.HistoryFilter{Category: services.HistoryCatDecision}, 100, 0)
	for _, r := range dec {
		if r.Category != services.HistoryCatDecision {
			t.Fatal("filtre par catégorie non respecté")
		}
	}
	rej, _, _ := e.svc.History(admin.ID, admin.Role, services.HistoryFilter{Decision: models.ApprovalDecisionReturn}, 100, 0)
	if len(rej) != 1 {
		t.Fatalf("filtre par décision : %d", len(rej))
	}
	byMgr, _, _ := e.svc.History(admin.ID, admin.Role, services.HistoryFilter{ActorID: mgr.ID}, 100, 0)
	for _, r := range byMgr {
		if r.Actor == nil || r.Actor.ID != mgr.ID {
			t.Fatal("filtre par personne non respecté")
		}
	}
	found, _, _ := e.svc.History(admin.ID, admin.Role, services.HistoryFilter{Query: "annexe"}, 100, 0)
	if len(found) == 0 {
		t.Fatal("la recherche dans les commentaires ne trouve rien")
	}
	page, total2, _ := e.svc.History(admin.ID, admin.Role, services.HistoryFilter{}, 2, 1)
	if len(page) != 2 || total2 < 3 {
		t.Fatalf("pagination : %d/%d", len(page), total2)
	}

	// Portée : un tiers sans lien ne voit rien ; le responsable voit ce à quoi il a participé.
	none, n, _ := e.svc.History(stranger.ID, stranger.Role, services.HistoryFilter{}, 100, 0)
	if n != 0 || len(none) != 0 {
		t.Fatalf("un tiers ne doit rien voir : %d", n)
	}
	mine, nm, _ := e.svc.History(mgr.ID, mgr.Role, services.HistoryFilter{}, 100, 0)
	if nm == 0 {
		t.Fatal("un approbateur doit voir l'historique des validations où il a décidé")
	}
	_ = mine
}
