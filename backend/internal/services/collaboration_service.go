package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"strings"
	"unicode/utf8"

	"archiflow/backend/internal/authz"
	"archiflow/backend/internal/config"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
)

var (
	ErrShareForbidden    = errors.New("share_forbidden")
	ErrShareUserNotFound = errors.New("share_user_not_found")
	ErrShareSelf         = errors.New("share_self")
	ErrShareNoTarget     = errors.New("share_no_target")
	ErrShareMACDenied    = errors.New("share_mac_denied")
)

var knownSharePerms = map[string]struct{}{
	models.PermRead:     {},
	models.PermDownload: {},
	models.PermWrite:    {},
	models.PermComment:  {},
	models.PermShare:    {},
}

func sanitizeSharePerms(requested []string) []string {
	out := make([]string, 0, len(requested))
	seen := map[string]struct{}{}
	for _, p := range requested {
		p = strings.TrimSpace(p)
		if _, ok := knownSharePerms[p]; !ok {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

func intersectPerms(requested, granted []string) []string {
	if len(requested) == 0 {
		return nil
	}
	grantSet := make(map[string]struct{}, len(granted))
	for _, g := range granted {
		grantSet[g] = struct{}{}
	}
	out := make([]string, 0, len(requested))
	for _, r := range requested {
		if _, ok := grantSet[r]; ok {
			out = append(out, r)
		}
	}
	return out
}

type CollaborationService struct {
	collab       *repository.CollaborationRepository
	docRepo      *repository.DocumentRepository
	userRepo     repository.UserRepository
	workflowRepo *repository.WorkflowRepository
	bucket       string
	realtime     *NotificationRealtime
	notifier     *NotificationService
}

func NewCollaborationService(
	collab *repository.CollaborationRepository,
	docRepo *repository.DocumentRepository,
	userRepo repository.UserRepository,
	workflowRepo *repository.WorkflowRepository,
	bucket string,
	rt *NotificationRealtime,
) *CollaborationService {
	return &CollaborationService{
		collab:       collab,
		docRepo:      docRepo,
		userRepo:     userRepo,
		workflowRepo: workflowRepo,
		bucket:       bucket,
		realtime:     rt,
	}
}

func encodePerms(perms []string) string {
	b, _ := json.Marshal(perms)
	return string(b)
}

func decodePerms(raw string) []string {
	var perms []string
	_ = json.Unmarshal([]byte(raw), &perms)
	return perms
}

func (s *CollaborationService) CanAccess(docID, userID uint, role string) (bool, []string, error) {
	doc, err := s.docRepo.FindByID(docID)
	if err != nil {
		return false, nil, err
	}

	// MAC / ABAC département (avant RBAC classique). Exception ciblée : l'approbateur habilité sur
	// l'étape en cours d'une validation (direct, délégué ou cible d'escalade) doit pouvoir lire ce
	// qu'il valide, y compris un document confidentiel — en lecture seule et tant que la validation
	// court. Sans cela, l'étape de contrôle de confidentialité serait impossible à exécuter.
	if authz.MACDeny(doc, userID, role, s.userRepo) {
		if doc.Status == models.DocumentStatusValidation && s.workflowRepo != nil {
			if ok, err := s.workflowRepo.UserMayAccessDocumentForWorkflow(docID, userID, role); err == nil && ok {
				return true, []string{models.PermRead, models.PermDownload, models.PermComment}, nil
			}
		}
		return false, nil, nil
	}

	if doc.OwnerID == userID {
		return true, []string{models.PermRead, models.PermDownload, models.PermWrite, models.PermComment, models.PermShare}, nil
	}
	if models.RoleIsAdmin(role) {
		return true, []string{models.PermRead, models.PermDownload, models.PermWrite, models.PermComment, models.PermShare}, nil
	}
	// Archiviste : lecture org + peut classer (metadonnees) sans editer le contenu binaire.
	if role == models.RoleArchivist {
		return true, []string{models.PermRead, models.PermDownload, models.PermComment}, nil
	}
	// Pendant une validation, les approbateurs lisent, téléchargent et peuvent écrire dans la discussion
	// (poser une question au demandeur) ; ils ne modifient rien.
	if doc.Status == models.DocumentStatusValidation {
		if role == models.RoleValidator || role == models.RoleManager {
			return true, []string{models.PermRead, models.PermDownload, models.PermComment}, nil
		}
		if s.workflowRepo != nil {
			ok, err := s.workflowRepo.UserMayAccessDocumentForWorkflow(docID, userID, role)
			if err != nil {
				return false, nil, err
			}
			if ok {
				return true, []string{models.PermRead, models.PermDownload, models.PermComment}, nil
			}
		}
	}
	share, err := s.collab.FindShare(docID, userID)
	if err != nil {
		return false, nil, nil
	}
	return true, decodePerms(share.Permissions), nil
}

func (s *CollaborationService) requirePerm(perms []string, need string) bool {
	for _, p := range perms {
		if p == need {
			return true
		}
	}
	return false
}

func (s *CollaborationService) ShareDocument(docID, sharedByID uint, sharerRole string, targetEmail string, targetUserID uint, perms []string, message string) error {
	return s.shareDocument(docID, sharedByID, sharerRole, targetEmail, targetUserID, perms, message, false)
}

// InviteToEdit invite quelqu'un à co-éditer : droits de lecture, commentaire et modification, et un
// lien direct vers l'éditeur plein écran dans la notification.
func (s *CollaborationService) InviteToEdit(docID, sharedByID uint, sharerRole string, targetEmail string, targetUserID uint, message string) error {
	perms := []string{models.PermRead, models.PermDownload, models.PermComment, models.PermWrite}
	return s.shareDocument(docID, sharedByID, sharerRole, targetEmail, targetUserID, perms, message, true)
}

func (s *CollaborationService) shareDocument(docID, sharedByID uint, sharerRole string, targetEmail string, targetUserID uint, perms []string, message string, invite bool) error {
	targetEmail = strings.TrimSpace(targetEmail)
	if targetUserID == 0 && targetEmail == "" {
		return ErrShareNoTarget
	}

	doc, err := s.docRepo.FindByID(docID)
	if err != nil {
		return err
	}

	var sharerGranted []string
	if doc.OwnerID == sharedByID || models.RoleIsAdmin(sharerRole) {
		sharerGranted = []string{models.PermRead, models.PermDownload, models.PermWrite, models.PermComment, models.PermShare}
	} else {
		share, shareErr := s.collab.FindShare(docID, sharedByID)
		if shareErr != nil {
			return ErrShareForbidden
		}
		sharerGranted = decodePerms(share.Permissions)
		if !s.requirePerm(sharerGranted, models.PermShare) {
			return ErrShareForbidden
		}
	}

	var target *models.User
	if targetUserID > 0 {
		target, err = s.userRepo.GetByID(targetUserID)
	} else {
		target, err = s.userRepo.GetByEmail(targetEmail)
	}
	if err != nil {
		return ErrShareUserNotFound
	}
	if target.ID == sharedByID {
		return ErrShareSelf
	}
	// Ne pas créer un partage que le destinataire ne pourra jamais ouvrir (MAC).
	if authz.MACDeny(doc, target.ID, target.Role, s.userRepo) {
		return ErrShareMACDenied
	}
	if len(perms) == 0 {
		perms = []string{models.PermRead, models.PermDownload}
	}
	perms = intersectPerms(sanitizeSharePerms(perms), sharerGranted)
	if len(perms) == 0 || !s.requirePerm(perms, models.PermRead) {
		return ErrShareForbidden
	}
	if invite && !s.requirePerm(perms, models.PermWrite) {
		return ErrShareForbidden // le partageur n'a pas lui-même le droit de modifier
	}
	share := &models.DocumentShare{
		DocumentID:   docID,
		SharedWithID: target.ID,
		SharedByID:   sharedByID,
		Permissions:  encodePerms(perms),
		Active:       true,
		Message:      message,
	}
	if err := s.collab.UpsertShare(share); err != nil {
		return err
	}
	notice := fmt.Sprintf("« %s » a été partagé avec vous", doc.Title)
	if sharer, err := s.userRepo.GetByID(sharedByID); err == nil {
		notice = fmt.Sprintf("%s a partagé « %s » avec vous", sharer.Email, doc.Title)
	}
	if note := strings.TrimSpace(message); note != "" {
		notice += " — " + note
	}
	if invite {
		who := "On"
		if sharer, err := s.userRepo.GetByID(sharedByID); err == nil {
			who = sharer.Email
		}
		notice = fmt.Sprintf("%s vous invite à co-éditer « %s »", who, doc.Title)
		if note := strings.TrimSpace(message); note != "" {
			notice += " — " + note
		}
		_ = s.notifyUser(target.ID, "SHARE", "Invitation à co-éditer", notice, fmt.Sprintf("/documents/%d/editer", docID))
		return nil
	}
	_ = s.notifyUser(target.ID, "SHARE", "Document partagé", notice, fmt.Sprintf("/documents/%d", docID))
	return nil
}

func (s *CollaborationService) ListSharedWithMe(userID uint) ([]map[string]any, error) {
	shares, err := s.collab.ListSharesForUser(userID)
	if err != nil {
		return nil, err
	}
	user, _ := s.userRepo.GetByID(userID)
	role := models.RoleUser
	if user != nil && user.Role != "" {
		role = user.Role
	}
	out := make([]map[string]any, 0, len(shares))
	for _, sh := range shares {
		doc := sh.Document
		if doc == nil {
			continue
		}
		if authz.MACDeny(doc, userID, role, s.userRepo) {
			continue
		}
		perms := decodePerms(sh.Permissions)
		canWrite := s.requirePerm(perms, models.PermWrite)
		out = append(out, map[string]any{
			"id":              doc.ID,
			"titre":           doc.Title,
			"description":     doc.Description,
			"taille":          doc.Size,
			"taille_formatee": FormatFileSize(doc.Size),
			"mime_type":       doc.MimeType,
			"file_name":       doc.FileName,
			"previewable":     IsPreviewable(doc.MimeType, doc.FileName),
			"editable":        IsEditableDocument(doc.MimeType, doc.FileName),
			"office_editable": IsOfficeDocument(doc.MimeType, doc.FileName),
			"status":          doc.Status,
			"is_locked":       doc.LockedByID != nil,
			"can_write":       canWrite,
			"date_creation":   doc.CreatedAt,
			"permissions":     perms,
			"date_partage":    sh.CreatedAt,
			"proprietaire_id": doc.OwnerID,
		})
	}
	return out, nil
}

func (s *CollaborationService) ListComments(docID, userID uint, role string) ([]models.DocumentComment, error) {
	ok, perms, _ := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermRead) {
		return nil, errors.New("forbidden")
	}
	return s.collab.ListComments(docID)
}

const maxCommentRunes = 4000

func (s *CollaborationService) AddComment(docID, userID uint, role string, content string, parentID *uint) (*models.DocumentComment, error) {
	ok, perms, _ := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermComment) {
		return nil, errors.New("forbidden")
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, errors.New("commentaire vide")
	}
	if utf8.RuneCountInString(content) > maxCommentRunes {
		return nil, fmt.Errorf("commentaire trop long (max %d caractères)", maxCommentRunes)
	}
	if parentID != nil && *parentID > 0 {
		parent, err := s.collab.GetComment(*parentID)
		if err != nil || parent.DocumentID != docID {
			return nil, errors.New("commentaire parent introuvable")
		}
		// Une seule profondeur de fil : répondre à une réponse rattache au parent racine.
		if parent.ParentID != nil {
			parentID = parent.ParentID
		}
	} else {
		parentID = nil
	}
	c := &models.DocumentComment{
		DocumentID: docID,
		Content:    content,
		AuthorID:   userID,
		ParentID:   parentID,
	}
	if err := s.collab.CreateComment(c); err != nil {
		return nil, err
	}
	created, err := s.collab.GetComment(c.ID)
	if err != nil {
		return nil, err
	}
	s.notifyCommentRecipients(docID, userID, created)
	return created, nil
}

func (s *CollaborationService) notifyCommentRecipients(docID, authorID uint, comment *models.DocumentComment) {
	doc, err := s.docRepo.FindByID(docID)
	if err != nil || doc == nil {
		return
	}
	preview := comment.Content
	if utf8.RuneCountInString(preview) > 160 {
		preview = string([]rune(preview)[:157]) + "…"
	}
	authorLabel := fmt.Sprintf("utilisateur #%d", authorID)
	if comment.Author != nil && comment.Author.Email != "" {
		authorLabel = comment.Author.Email
	}
	title := "Nouveau commentaire"
	if comment.ParentID != nil {
		title = "Réponse à un commentaire"
	}
	msg := fmt.Sprintf("%s sur « %s » : %s", authorLabel, doc.Title, preview)
	link := fmt.Sprintf("/documents/%d?tab=activite", docID)

	seen := map[uint]struct{}{authorID: {}}
	notify := func(uid uint) {
		if uid == 0 {
			return
		}
		if _, ok := seen[uid]; ok {
			return
		}
		seen[uid] = struct{}{}
		u, err := s.userRepo.GetByID(uid)
		role := models.RoleUser
		if err == nil && u != nil && u.Role != "" {
			role = u.Role
		}
		if authz.MACDeny(doc, uid, role, s.userRepo) {
			return
		}
		_ = s.notifyUser(uid, "COMMENT", title, msg, link)
	}

	notify(doc.OwnerID)
	if comment.ParentID != nil {
		if parent, err := s.collab.GetComment(*comment.ParentID); err == nil {
			notify(parent.AuthorID)
		}
	}
	if shares, err := s.collab.ListSharesForDocument(docID); err == nil {
		for _, sh := range shares {
			if !s.requirePerm(decodePerms(sh.Permissions), models.PermComment) &&
				!s.requirePerm(decodePerms(sh.Permissions), models.PermRead) {
				continue
			}
			notify(sh.SharedWithID)
		}
	}
}

func (s *CollaborationService) DeleteComment(docID, commentID, userID uint, role string) error {
	c, err := s.collab.GetComment(commentID)
	if err != nil {
		return err
	}
	if c.DocumentID != docID {
		return errors.New("forbidden")
	}
	ok, perms, _ := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermRead) {
		return errors.New("forbidden")
	}
	if !models.RoleIsAdmin(role) && c.AuthorID != userID {
		return errors.New("forbidden")
	}
	if c.Kind != "" {
		return errors.New("une décision de validation ne peut pas être supprimée de la discussion")
	}
	// Supprimer aussi les réponses du fil si on efface la racine.
	if c.ParentID == nil {
		_ = s.collab.DeleteCommentReplies(c.ID)
	}
	return s.collab.DeleteComment(commentID)
}

func (s *CollaborationService) ListVersions(docID, userID uint, role string) ([]models.DocumentVersion, error) {
	ok, perms, _ := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermRead) {
		return nil, errors.New("forbidden")
	}
	return s.collab.ListVersions(docID)
}

func (s *CollaborationService) UploadVersion(ctx context.Context, docID, userID uint, role string, file *multipart.FileHeader, comment string) (*models.DocumentVersion, error) {
	ok, perms, err := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermWrite) {
		return nil, errors.New("forbidden")
	}
	doc, err := s.docRepo.FindByID(docID)
	if err != nil {
		return nil, err
	}
	if doc.Status == models.DocumentStatusValidation {
		return nil, errors.New("document en validation : annulez le workflow avant une nouvelle version")
	}

	f, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if IsUploadExtensionBlocked(file.Filename) {
		return nil, errors.New("type de fichier interdit pour securite")
	}
	ct := file.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	if comment == "" {
		comment = "Nouvelle version (upload)"
	}
	// Lecture en flux : la taille d'une version n'est pas limitée par la mémoire.
	return s.publishDocumentContent(ctx, doc, docID, userID, f, file.Size, file.Filename, ct, comment)
}

func (s *CollaborationService) OpenVersionContent(
	ctx context.Context,
	docID, versionID, userID uint,
	role string,
) (io.ReadCloser, string, string, error) {
	ok, perms, err := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermRead) {
		return nil, "", "", errors.New("forbidden")
	}
	ver, err := s.collab.GetVersion(versionID)
	if err != nil || ver.DocumentID != docID {
		return nil, "", "", errors.New("version not found")
	}
	bucket := strings.TrimSpace(ver.MinioBucket)
	key := strings.TrimSpace(ver.MinioObjectName)
	if bucket == "" || key == "" {
		return nil, "", "", ErrStorageMissing
	}
	if _, _, err := config.StatObject(ctx, bucket, key); err != nil {
		if isMinioNotFound(err) {
			return nil, "", "", ErrStorageMissing
		}
		return nil, "", "", fmt.Errorf("stockage: %w", err)
	}
	reader, err := config.GetObjectStream(ctx, bucket, key)
	if err != nil {
		if isMinioNotFound(err) {
			return nil, "", "", ErrStorageMissing
		}
		return nil, "", "", err
	}
	mime := ver.MimeType
	if mime == "" {
		mime = "application/octet-stream"
	}
	return reader, mime, ver.FileName, nil
}

func (s *CollaborationService) ListTags() ([]models.Tag, error) {
	return s.collab.ListTags()
}

func (s *CollaborationService) AddTagToDocument(docID, userID uint, role string, tagName, color string) ([]models.Tag, error) {
	ok, perms, err := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermWrite) {
		return nil, errors.New("forbidden")
	}
	tag, err := s.collab.FindOrCreateTag(tagName, color)
	if err != nil {
		return nil, err
	}
	if err := s.collab.LinkTag(docID, tag.ID); err != nil {
		return nil, err
	}
	return s.collab.ListDocumentTags(docID)
}

func (s *CollaborationService) RemoveTag(docID, tagID, userID uint, role string) error {
	ok, perms, _ := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermWrite) {
		return errors.New("forbidden")
	}
	return s.collab.UnlinkTag(docID, tagID)
}

func (s *CollaborationService) GetDocumentTags(docID, userID uint, role string) ([]models.Tag, error) {
	ok, perms, _ := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermRead) {
		return nil, errors.New("forbidden")
	}
	return s.collab.ListDocumentTags(docID)
}

func (s *CollaborationService) ListNotifications(userID uint) ([]models.Notification, error) {
	return s.collab.ListNotifications(userID, 50)
}

func (s *CollaborationService) MarkRead(id, userID uint) error {
	if err := s.collab.MarkNotificationRead(id, userID); err != nil {
		return err
	}
	if s.realtime != nil {
		s.realtime.Publish(userID)
	}
	return nil
}

func (s *CollaborationService) MarkAllRead(userID uint) error {
	if err := s.collab.MarkAllNotificationsRead(userID); err != nil {
		return err
	}
	if s.realtime != nil {
		s.realtime.Publish(userID)
	}
	return nil
}

func (s *CollaborationService) UnreadCount(userID uint) (int64, error) {
	return s.collab.CountUnread(userID)
}

func (s *CollaborationService) UnreadShareCount(userID uint) (int64, error) {
	return s.collab.CountUnreadByType(userID, "SHARE")
}

func (s *CollaborationService) PollNotificationsSince(userID, sinceID uint) ([]models.Notification, int64, error) {
	rows, err := s.collab.ListNotificationsSince(userID, sinceID, 30)
	if err != nil {
		return nil, 0, err
	}
	unread, err := s.collab.CountUnread(userID)
	return rows, unread, err
}

// SetNotifier fait passer les notifications par le service commun (application et e-mail).
func (s *CollaborationService) SetNotifier(n *NotificationService) { s.notifier = n }

func (s *CollaborationService) notifyUser(userID uint, typ, title, message, link string) error {
	if s.notifier != nil {
		return s.notifier.Send(userID, typ, title, message, link)
	}
	n := &models.Notification{
		UserID:  userID,
		Type:    typ,
		Title:   title,
		Message: message,
		Link:    link,
	}
	if err := s.collab.CreateNotification(n); err != nil {
		return err
	}
	if s.realtime != nil {
		s.realtime.Publish(userID, *n)
	}
	return nil
}

// DiscussionContext indique si l'utilisateur peut écrire dans la discussion et avec combien d'autres
// personnes le document est partagé (hors propriétaire).
func (s *CollaborationService) DiscussionContext(docID, userID uint, role string) (canComment bool, sharedWith int) {
	if ok, perms, _ := s.CanAccess(docID, userID, role); ok {
		canComment = s.requirePerm(perms, models.PermComment)
	}
	shares, err := s.collab.ListSharesForDocument(docID)
	if err != nil {
		return canComment, 0
	}
	seen := map[uint]bool{}
	for _, sh := range shares {
		if sh.SharedWithID != 0 {
			seen[sh.SharedWithID] = true
		}
	}
	return canComment, len(seen)
}
