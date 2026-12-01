package seed

import (
	"errors"
	"log"

	"archiflow/backend/internal/models"

	"gorm.io/gorm"
)

// stepDef / workflowDef décrivent un circuit système sous forme déclarative. SyncSystemWorkflows
// les applique de façon idempotente : création si absent, mise à jour sur place sinon (les
// identifiants d'étapes sont conservés, les instances en cours restent valides).
type stepDef struct {
	Name, Description        string
	Order                    int
	Type                     string
	Required                 int
	SLAHours, ReminderHours  int
	EscalateRole             string
	ConditionClassifications string
	Approvers                []string // rôles
}

type workflowDef struct {
	Name, Description   string
	OnApproved          string
	EnforceSeparation   bool
	AutoClassifications string
	AutoPriority        int
	Steps               []stepDef
}

// systemWorkflows : les circuits fournis avec la plateforme.
//
//   - « Validation Document » : circuit standard. Le responsable (ou validateur) contrôle d'abord ;
//     un document CONFIDENTIEL subit en plus un contrôle de sécurité par une seconde personne ;
//     l'administrateur donne la validation finale. Chaque étape a un délai, des rappels et une escalade.
//   - « Validation express » : choisi automatiquement pour les documents PUBLIC, une seule validation.
//   - « Archivage automatique » : après validation par l'administrateur, le document est archivé
//     sans autre intervention.
var systemWorkflows = []workflowDef{
	{
		Name:              models.WorkflowNameValidation,
		Description:       "Validation du responsable, contrôle de sécurité supplémentaire pour les documents confidentiels, puis validation finale de l'administrateur",
		OnApproved:        models.WorkflowActionNone,
		EnforceSeparation: true,
		Steps: []stepDef{
			{Name: "Responsable", Description: "Première validation", Order: 1, Type: models.StepApprovalSimple,
				SLAHours: 48, ReminderHours: 24, EscalateRole: models.RoleAdmin,
				Approvers: []string{models.RoleManager, models.RoleValidator, models.RoleAdmin}},
			{Name: "Contrôle de confidentialité", Description: "Seconde personne : uniquement pour les documents confidentiels", Order: 2, Type: models.StepApprovalSimple,
				SLAHours: 48, ReminderHours: 24, EscalateRole: models.RoleAdmin,
				ConditionClassifications: models.ClassificationConfidential,
				Approvers:                []string{models.RoleValidator, models.RoleManager}},
			{Name: "Administrateur", Description: "Validation finale", Order: 3, Type: models.StepApprovalSimple,
				SLAHours: 72, ReminderHours: 24,
				Approvers: []string{models.RoleAdmin}},
		},
	},
	{
		Name:                models.WorkflowNameExpress,
		Description:         "Une seule validation pour les documents publics (choisi automatiquement)",
		OnApproved:          models.WorkflowActionNone,
		EnforceSeparation:   true,
		AutoClassifications: models.ClassificationPublic,
		AutoPriority:        10,
		Steps: []stepDef{
			{Name: "Responsable", Description: "Validation unique", Order: 1, Type: models.StepApprovalSimple,
				SLAHours: 24, ReminderHours: 12, EscalateRole: models.RoleAdmin,
				Approvers: []string{models.RoleManager, models.RoleValidator, models.RoleAdmin}},
		},
	},
	{
		Name:              models.WorkflowNameArchive,
		Description:       "Archivage automatique du document dès que l'administrateur a validé",
		OnApproved:        models.WorkflowActionArchive,
		EnforceSeparation: false, // clôture administrative : l'administrateur peut archiver ses propres documents
		Steps: []stepDef{
			{Name: "Validation archivage", Description: "Validation de l'archivage", Order: 1, Type: models.StepApprovalSimple,
				SLAHours: 72, ReminderHours: 24,
				Approvers: []string{models.RoleAdmin}},
		},
	},
}

// SyncSystemWorkflows crée ou met à niveau les circuits système au démarrage. Les circuits créés par
// les administrateurs ne sont jamais touchés.
func SyncSystemWorkflows(db *gorm.DB) {
	for _, def := range systemWorkflows {
		if err := syncWorkflow(db, def); err != nil {
			log.Printf("seed workflow %q: %v", def.Name, err)
		}
	}
	log.Println("✅ System workflows synchronised")
}

func syncWorkflow(db *gorm.DB, def workflowDef) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var wf models.Workflow
		err := tx.Where("name = ?", def.Name).First(&wf).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			wf = models.Workflow{Name: def.Name, IsActive: true}
			if err := tx.Create(&wf).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err := tx.Model(&wf).Updates(map[string]any{
			"description":          def.Description,
			"is_active":            true,
			"on_approved":          def.OnApproved,
			"enforce_separation":   def.EnforceSeparation,
			"auto_classifications": def.AutoClassifications,
			"auto_priority":        def.AutoPriority,
		}).Error; err != nil {
			return err
		}

		// Étapes : rapprochement par nom, mise à jour sur place (les instances référencent les identifiants).
		var existing []models.WorkflowStep
		if err := tx.Where("workflow_id = ?", wf.ID).Find(&existing).Error; err != nil {
			return err
		}
		byName := make(map[string]*models.WorkflowStep, len(existing))
		for i := range existing {
			byName[existing[i].Name] = &existing[i]
		}
		// Évite toute collision d'ordre pendant la renumérotation.
		if len(existing) > 0 {
			if err := tx.Model(&models.WorkflowStep{}).Where("workflow_id = ?", wf.ID).
				Update("step_order", gorm.Expr("step_order + 1000")).Error; err != nil {
				return err
			}
		}
		for _, sd := range def.Steps {
			fields := map[string]any{
				"description":               sd.Description,
				"step_order":                sd.Order,
				"approval_type":             sd.Type,
				"required_approvals":        sd.Required,
				"sla_hours":                 sd.SLAHours,
				"reminder_hours":            sd.ReminderHours,
				"escalate_role":             sd.EscalateRole,
				"condition_classifications": sd.ConditionClassifications,
			}
			var stepID uint
			if st, ok := byName[sd.Name]; ok {
				if err := tx.Model(&models.WorkflowStep{}).Where("id = ?", st.ID).Updates(fields).Error; err != nil {
					return err
				}
				stepID = st.ID
				delete(byName, sd.Name)
			} else {
				ns := models.WorkflowStep{
					WorkflowID: wf.ID, Name: sd.Name, Description: sd.Description, StepOrder: sd.Order,
					ApprovalType: sd.Type, RequiredApprovals: sd.Required, SLAHours: sd.SLAHours,
					ReminderHours: sd.ReminderHours, EscalateRole: sd.EscalateRole,
					ConditionClassifications: sd.ConditionClassifications,
				}
				if err := tx.Create(&ns).Error; err != nil {
					return err
				}
				stepID = ns.ID
			}
			// Approbateurs : remplacés (aucune table ne les référence).
			if err := tx.Where("step_id = ?", stepID).Delete(&models.WorkflowApprover{}).Error; err != nil {
				return err
			}
			for _, role := range sd.Approvers {
				if err := tx.Create(&models.WorkflowApprover{StepID: stepID, RoleName: role}).Error; err != nil {
					return err
				}
			}
		}
		// Étapes de l'ancienne définition absentes de la nouvelle : conservées si des décisions s'y
		// réfèrent (historique), sinon supprimées ; leur ordre est repoussé après les étapes actuelles.
		for _, st := range byName {
			var used int64
			tx.Model(&models.WorkflowApproval{}).Where("step_id = ?", st.ID).Count(&used)
			var current int64
			tx.Model(&models.WorkflowInstance{}).Where("current_step_id = ?", st.ID).Count(&current)
			if used == 0 && current == 0 {
				_ = tx.Where("step_id = ?", st.ID).Delete(&models.WorkflowApprover{}).Error
				if err := tx.Delete(&models.WorkflowStep{}, st.ID).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
