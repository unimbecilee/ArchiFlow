package services

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrAutomationInvalid  = errors.New("règle invalide")
	ErrAutomationNotFound = errors.New("règle introuvable")
	// ErrAutomationScanPending : l'analyse antivirus n'est pas terminée, la tâche doit être rejouée.
	ErrAutomationScanPending = errors.New("analyse antivirus en cours")
)

// AutomationService règles d'automatisation déclenchées à l'arrivée d'un document.
type AutomationService struct {
	db        *gorm.DB
	folders   *repository.FolderRepository
	collab    *repository.CollaborationRepository
	workflows *WorkflowService
}

func NewAutomationService(db *gorm.DB, folders *repository.FolderRepository, collab *repository.CollaborationRepository, workflows *WorkflowService) *AutomationService {
	return &AutomationService{db: db, folders: folders, collab: collab, workflows: workflows}
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func validClassification(c string) bool {
	return c == "" || c == models.ClassificationPublic || c == models.ClassificationInternal || c == models.ClassificationConfidential
}

// normalize nettoie une règle et vérifie ses références.
func (s *AutomationService) normalize(r *models.AutomationRule) error {
	r.Name = strings.TrimSpace(r.Name)
	if len([]rune(r.Name)) < 2 || len([]rune(r.Name)) > 150 {
		return fmt.Errorf("%w : le nom doit faire 2 à 150 caractères", ErrAutomationInvalid)
	}
	r.Trigger = models.AutomationTriggerDocumentCreated
	if !validClassification(r.Classification) || !validClassification(r.SetClassification) {
		return fmt.Errorf("%w : classification inconnue", ErrAutomationInvalid)
	}
	exts := make([]string, 0)
	for _, e := range splitList(r.FileExtensions) {
		e = strings.ToLower(strings.TrimPrefix(e, "."))
		exts = append(exts, e)
	}
	r.FileExtensions = strings.Join(exts, ",")
	tags := splitList(r.AddTags)
	for _, t := range tags {
		if len([]rune(t)) > 100 {
			return fmt.Errorf("%w : étiquette trop longue", ErrAutomationInvalid)
		}
	}
	r.AddTags = strings.Join(tags, ",")
	r.NameContains = strings.TrimSpace(r.NameContains)
	r.MimePrefix = strings.TrimSpace(r.MimePrefix)
	if r.FolderID != nil {
		if _, err := s.folders.FindByID(*r.FolderID); err != nil {
			return fmt.Errorf("%w : dossier introuvable", ErrAutomationInvalid)
		}
	} else {
		r.IncludeSubfolders = false
	}
	if r.StartWorkflowID != nil {
		var wf models.Workflow
		if err := s.db.First(&wf, *r.StartWorkflowID).Error; err != nil || !wf.IsActive {
			return fmt.Errorf("%w : circuit introuvable ou inactif", ErrAutomationInvalid)
		}
	}
	if r.SetClassification == "" && r.AddTags == "" && r.StartWorkflowID == nil {
		return fmt.Errorf("%w : choisissez au moins une action", ErrAutomationInvalid)
	}
	if r.Priority <= 0 {
		r.Priority = 100
	}
	return nil
}

func (s *AutomationService) List(ctx context.Context) ([]models.AutomationRule, error) {
	var rows []models.AutomationRule
	err := s.db.WithContext(ctx).Order("priority ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (s *AutomationService) Create(ctx context.Context, r *models.AutomationRule) error {
	r.ID = 0
	if err := s.normalize(r); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Create(r).Error
}

func (s *AutomationService) Update(ctx context.Context, id uint, in *models.AutomationRule) (*models.AutomationRule, error) {
	var cur models.AutomationRule
	if err := s.db.WithContext(ctx).First(&cur, id).Error; err != nil {
		return nil, ErrAutomationNotFound
	}
	in.ID, in.CreatedByID, in.CreatedAt = cur.ID, cur.CreatedByID, cur.CreatedAt
	if err := s.normalize(in); err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Save(in).Error; err != nil {
		return nil, err
	}
	return in, nil
}

func (s *AutomationService) Delete(ctx context.Context, id uint) error {
	res := s.db.WithContext(ctx).Delete(&models.AutomationRule{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrAutomationNotFound
	}
	return nil
}

func (s *AutomationService) Runs(ctx context.Context, ruleID uint, limit int) ([]models.AutomationRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []models.AutomationRun
	err := s.db.WithContext(ctx).Where("rule_id = ?", ruleID).Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// inFolder indique si le dossier du document est le dossier visé (ou l'un de ses descendants).
func (s *AutomationService) inFolder(docFolder *uint, target uint, subfolders bool) bool {
	cur := docFolder
	for depth := 0; cur != nil && depth < 64; depth++ {
		if *cur == target {
			return true
		}
		if !subfolders {
			return false
		}
		f, err := s.folders.FindByID(*cur)
		if err != nil || f == nil {
			return false
		}
		cur = f.ParentID
	}
	return false
}

// Matches vrai si le document remplit toutes les conditions renseignées de la règle.
func (s *AutomationService) Matches(r *models.AutomationRule, d *models.Document) bool {
	if r.FolderID != nil && !s.inFolder(d.FolderID, *r.FolderID, r.IncludeSubfolders) {
		return false
	}
	if r.Classification != "" && !strings.EqualFold(r.Classification, d.Classification) {
		return false
	}
	if exts := splitList(r.FileExtensions); len(exts) > 0 {
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(d.FileName), "."))
		found := false
		for _, e := range exts {
			if e == ext {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if r.NameContains != "" {
		needle := strings.ToLower(r.NameContains)
		if !strings.Contains(strings.ToLower(d.Title), needle) && !strings.Contains(strings.ToLower(d.FileName), needle) {
			return false
		}
	}
	if r.MimePrefix != "" && !strings.HasPrefix(strings.ToLower(d.MimeType), strings.ToLower(r.MimePrefix)) {
		return false
	}
	return true
}

// claim réserve le couple règle/document ; faux si la règle a déjà été appliquée.
func (s *AutomationService) claim(ctx context.Context, ruleID, docID uint) bool {
	run := models.AutomationRun{RuleID: ruleID, DocumentID: docID, Status: "pending"}
	res := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&run)
	return res.Error == nil && res.RowsAffected == 1
}

func (s *AutomationService) finish(ctx context.Context, ruleID, docID uint, status, detail string) {
	s.db.WithContext(ctx).Model(&models.AutomationRun{}).
		Where("rule_id = ? AND document_id = ?", ruleID, docID).
		Updates(map[string]any{"status": status, "detail": detail})
}

// Evaluate applique, dans l'ordre de priorité, les règles actives qui correspondent au document.
// Renvoie ErrAutomationScanPending tant que l'antivirus n'a pas rendu son verdict.
func (s *AutomationService) Evaluate(ctx context.Context, docID uint) error {
	var doc models.Document
	if err := s.db.WithContext(ctx).Where("is_deleted = ?", false).First(&doc, docID).Error; err != nil {
		return nil // document supprimé entre-temps : rien à faire
	}
	if doc.ScanStatus == models.ScanStatusInfected {
		return nil
	}
	if doc.ScanStatus == models.ScanStatusPending {
		return ErrAutomationScanPending
	}
	var rules []models.AutomationRule
	if err := s.db.WithContext(ctx).Where("enabled = ? AND trigger = ?", true, models.AutomationTriggerDocumentCreated).
		Order("priority ASC, id ASC").Find(&rules).Error; err != nil {
		return err
	}
	for i := range rules {
		r := &rules[i]
		if !s.Matches(r, &doc) || !s.claim(ctx, r.ID, doc.ID) {
			continue
		}
		detail, err := s.apply(ctx, r, &doc)
		if err != nil {
			s.finish(ctx, r.ID, doc.ID, models.AutomationRunError, detail+err.Error())
			continue
		}
		s.finish(ctx, r.ID, doc.ID, models.AutomationRunOK, detail)
	}
	return nil
}

func (s *AutomationService) apply(ctx context.Context, r *models.AutomationRule, doc *models.Document) (string, error) {
	var done []string
	if r.SetClassification != "" && r.SetClassification != doc.Classification {
		if err := s.db.WithContext(ctx).Model(&models.Document{}).Where("id = ?", doc.ID).
			Update("classification", r.SetClassification).Error; err != nil {
			return strings.Join(done, " ; "), fmt.Errorf("classification : %w", err)
		}
		doc.Classification = r.SetClassification
		done = append(done, "classé "+r.SetClassification)
	}
	for _, name := range splitList(r.AddTags) {
		tag, err := s.collab.FindOrCreateTag(name, "")
		if err == nil {
			err = s.collab.LinkTag(doc.ID, tag.ID)
		}
		if err != nil {
			return strings.Join(done, " ; "), fmt.Errorf("étiquette « %s » : %w", name, err)
		}
		done = append(done, "étiquette "+name)
	}
	if r.StartWorkflowID != nil && s.workflows != nil {
		if _, err := s.workflows.StartInstance(*r.StartWorkflowID, doc.ID, doc.OwnerID, r.WorkflowComment); err != nil {
			return strings.Join(done, " ; ") + " ; ", fmt.Errorf("circuit : %w", err)
		}
		done = append(done, "circuit lancé")
	}
	return strings.Join(done, " ; "), nil
}
