package services

import (
	"context"
	"errors"

	"archiflow/backend/internal/models"
)

// UploadedObject décrit un fichier déjà assemblé dans le stockage objet.
type UploadedObject struct {
	Bucket, Key, FileName, MimeType, SHA256, Comment string
	Size                                             int64
}

// VersionPublisher rattache un envoi multipart à un document existant.
type VersionPublisher interface {
	AssertCanAddVersion(docID, userID uint, role string) error
	PublishUploadedVersion(ctx context.Context, docID, userID uint, obj UploadedObject) error
}

type versionPublisher struct {
	collab *CollaborationService
	policy *PolicyService
	edits  *EditSessionService
}

// SetEditSessions branche le verrou d'édition collaborative.
func (p *versionPublisher) SetEditSessions(e *EditSessionService) { p.edits = e }

func NewVersionPublisher(collab *CollaborationService, policy *PolicyService) VersionPublisher {
	return &versionPublisher{collab: collab, policy: policy}
}

// AssertCanAddVersion applique les mêmes règles que l'ajout de version classique.
func (p *versionPublisher) AssertCanAddVersion(docID, userID uint, role string) error {
	if p.policy != nil {
		if err := p.policy.EnsureCan(userID, role, docID, ActionWrite); err != nil {
			return errors.New("acces refuse (role, partage ou politique de securite)")
		}
	}
	ok, perms, err := p.collab.CanAccess(docID, userID, role)
	if err != nil || !ok || !p.collab.requirePerm(perms, models.PermWrite) {
		return errors.New("forbidden")
	}
	if err := p.edits.Check(context.Background(), docID, userID); err != nil {
		return err
	}
	doc, err := p.collab.docRepo.FindByID(docID)
	if err != nil {
		return err
	}
	if doc.Status == models.DocumentStatusValidation {
		return errors.New("document en validation : annulez le workflow avant une nouvelle version")
	}
	return nil
}

func (p *versionPublisher) PublishUploadedVersion(ctx context.Context, docID, userID uint, obj UploadedObject) error {
	doc, err := p.collab.docRepo.FindByID(docID)
	if err != nil {
		return err
	}
	if obj.Comment == "" {
		obj.Comment = "Nouvelle version (upload)"
	}
	_, err = p.collab.registerVersion(ctx, doc, userID, obj)
	return err
}
