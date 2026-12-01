package services

import (
	"archiflow/backend/internal/jobqueue"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"archiflow/backend/internal/config"
	"archiflow/backend/internal/models"
)

const maxEditableBytes = 2 * 1024 * 1024

// IsEditableDocument indique si le fichier peut etre edite en ligne (texte / markdown / json).
func IsEditableDocument(mimeType, fileName string) bool {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	if strings.HasPrefix(m, "text/") {
		return true
	}
	switch m {
	case "application/json", "application/xml", "application/javascript":
		return true
	}
	ext := strings.ToLower(path.Ext(fileName))
	switch ext {
	case ".txt", ".md", ".markdown", ".json", ".csv", ".xml", ".yml", ".yaml", ".log":
		return true
	}
	return false
}

type DocumentEditableContent struct {
	Editable bool   `json:"editable"`
	Content  string `json:"content,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	FileName string `json:"file_name,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

func (s *CollaborationService) GetEditableContent(
	ctx context.Context,
	docID, userID uint,
	role string,
) (*DocumentEditableContent, error) {
	ok, perms, err := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermRead) {
		return nil, errors.New("forbidden")
	}
	doc, err := s.docRepo.FindByID(docID)
	if err != nil {
		return nil, err
	}
	if !IsEditableDocument(doc.MimeType, doc.FileName) {
		return &DocumentEditableContent{
			Editable: false,
			Reason:   "type de fichier non editable en ligne",
		}, nil
	}
	if doc.MinioObjectName == "" {
		return &DocumentEditableContent{Editable: false, Reason: "fichier absent"}, nil
	}
	if _, _, err := config.StatObject(ctx, doc.MinioBucket, doc.MinioObjectName); err != nil {
		if isMinioNotFound(err) {
			return &DocumentEditableContent{Editable: false, Reason: ErrStorageMissing.Error()}, nil
		}
		return nil, err
	}
	reader, err := config.GetObjectStream(ctx, doc.MinioBucket, doc.MinioObjectName)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, maxEditableBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxEditableBytes {
		return &DocumentEditableContent{
			Editable: false,
			Reason:   fmt.Sprintf("fichier trop volumineux pour edition en ligne (max %d Mo)", maxEditableBytes/(1024*1024)),
		}, nil
	}
	return &DocumentEditableContent{
		Editable: true,
		Content:  string(data),
		MimeType: doc.MimeType,
		FileName: doc.FileName,
	}, nil
}

func (s *CollaborationService) SaveTextEdit(
	ctx context.Context,
	docID, userID uint,
	role string,
	content, comment string,
) (*models.DocumentVersion, error) {
	ok, perms, err := s.CanAccess(docID, userID, role)
	if !ok || !s.requirePerm(perms, models.PermWrite) {
		return nil, errors.New("forbidden")
	}
	doc, err := s.docRepo.FindByID(docID)
	if err != nil {
		return nil, err
	}
	if doc.Status == models.DocumentStatusValidation {
		return nil, errors.New("document en validation : annulez le workflow avant modification")
	}
	if doc.LockedByID != nil && *doc.LockedByID != userID && !models.RoleIsAdmin(role) {
		return nil, errors.New("document verrouille par un autre utilisateur")
	}
	if !IsEditableDocument(doc.MimeType, doc.FileName) {
		return nil, errors.New("type de fichier non editable")
	}
	data := []byte(content)
	if len(data) > maxEditableBytes {
		return nil, fmt.Errorf("contenu trop volumineux (max %d Mo)", maxEditableBytes/(1024*1024))
	}
	if comment == "" {
		comment = "Edition en ligne"
	} else {
		comment = "Edition en ligne : " + comment
	}
	return s.publishDocumentBytes(ctx, doc, docID, userID, data, doc.FileName, doc.MimeType, comment)
}

func (s *CollaborationService) publishDocumentBytes(
	ctx context.Context,
	doc *models.Document,
	docID, userID uint,
	data []byte,
	fileName, mimeType, comment string,
) (*models.DocumentVersion, error) {
	return s.publishDocumentContent(ctx, doc, docID, userID, bytes.NewReader(data), int64(len(data)), fileName, mimeType, comment)
}

func (s *CollaborationService) publishDocumentContent(
	ctx context.Context,
	doc *models.Document,
	docID, userID uint,
	content io.ReadSeeker,
	size int64,
	fileName, mimeType, comment string,
) (*models.DocumentVersion, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, content); err != nil {
		return nil, err
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	obj := UploadedObject{
		Bucket: s.bucket, Key: config.NewArchiveObjectName(fileName), FileName: fileName,
		MimeType: mimeType, SHA256: hex.EncodeToString(hash.Sum(nil)), Comment: comment, Size: size,
	}
	if _, err := config.UploadObject(ctx, obj.Bucket, obj.Key, content, size, mimeType); err != nil {
		return nil, err
	}
	return s.registerVersion(ctx, doc, userID, obj)
}

// registerVersion fait de l'objet stocké la version courante du document.
func (s *CollaborationService) registerVersion(
	ctx context.Context,
	doc *models.Document,
	userID uint,
	obj UploadedObject,
) (*models.DocumentVersion, error) {
	docID := doc.ID
	max, _ := s.collab.MaxVersionNumber(docID)
	snapNum := max
	if snapNum == 0 {
		snapNum = 1
	}
	// Instantané de la version initiale uniquement : les suivantes sont déjà enregistrées.
	if max == 0 && doc.MinioObjectName != "" {
		_ = s.collab.CreateVersion(&models.DocumentVersion{
			DocumentID:      docID,
			VersionNumber:   snapNum,
			FileName:        doc.FileName,
			MinioBucket:     doc.MinioBucket,
			MinioObjectName: doc.MinioObjectName,
			Size:            doc.Size,
			MimeType:        doc.MimeType,
			CreatedByID:     doc.ModifiedByID,
			Comment:         "Snapshot avant nouvelle version",
		})
	}
	newNum := snapNum + 1

	doc.FileName = obj.FileName
	doc.MinioBucket = obj.Bucket
	doc.MinioObjectName = obj.Key
	doc.ContentSHA256 = obj.SHA256
	if jobqueue.HasClient() {
		doc.ScanStatus = models.ScanStatusPending
	}
	doc.Size = obj.Size
	doc.MimeType = obj.MimeType
	doc.ModifiedByID = userID
	doc.CurrentVersionNumber = newNum
	if doc.Status == models.DocumentStatusRejected {
		doc.Status = models.DocumentStatusDraft
	}
	if err := s.docRepo.Update(doc); err != nil {
		return nil, err
	}
	jobqueue.EnqueueAfterUpload(ctx, doc)

	ver := &models.DocumentVersion{
		DocumentID:      docID,
		VersionNumber:   newNum,
		FileName:        obj.FileName,
		MinioBucket:     obj.Bucket,
		MinioObjectName: obj.Key,
		Size:            obj.Size,
		MimeType:        obj.MimeType,
		CreatedByID:     userID,
		Comment:         obj.Comment,
	}
	if err := s.collab.CreateVersion(ver); err != nil {
		return nil, err
	}
	return ver, nil
}

// replaceVersionContent remplace le contenu d'une version déjà créée par la session d'édition en
// cours (regroupement des sauvegardes). Renvoie false si la version n'est plus la version courante :
// l'appelant crée alors une nouvelle version.
func (s *CollaborationService) replaceVersionContent(
	ctx context.Context,
	doc *models.Document,
	userID, versionID uint,
	data []byte,
	fileName, mimeType, comment string,
) (bool, error) {
	ver, err := s.collab.GetVersion(versionID)
	if err != nil || ver.DocumentID != doc.ID || ver.VersionNumber != doc.CurrentVersionNumber {
		return false, nil
	}
	sum := sha256.Sum256(data)
	key := config.NewArchiveObjectName(fileName)
	if _, err := config.UploadObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)), mimeType); err != nil {
		return false, err
	}
	oldBucket, oldKey := ver.MinioBucket, ver.MinioObjectName

	ver.MinioBucket, ver.MinioObjectName = s.bucket, key
	ver.Size, ver.MimeType, ver.FileName = int64(len(data)), mimeType, fileName
	ver.CreatedByID, ver.Comment = userID, comment
	doc.FileName, doc.MinioBucket, doc.MinioObjectName = fileName, s.bucket, key
	doc.Size, doc.MimeType, doc.ModifiedByID = int64(len(data)), mimeType, userID
	doc.ContentSHA256 = hex.EncodeToString(sum[:])
	if jobqueue.HasClient() {
		doc.ScanStatus = models.ScanStatusPending
	}
	if err := s.docRepo.Update(doc); err != nil {
		_ = config.RemoveObject(ctx, s.bucket, key)
		return false, err
	}
	if err := s.collab.UpdateVersion(ver); err != nil {
		return false, err
	}
	// L'ancien fichier de la session n'est plus référencé par rien : on le supprime.
	if oldKey != "" && oldKey != key {
		_ = config.RemoveObject(ctx, oldBucket, oldKey)
	}
	jobqueue.EnqueueAfterUpload(ctx, doc)
	return true, nil
}

var (
	ErrVersionNotFound   = errors.New("version introuvable")
	ErrVersionIsCurrent  = errors.New("c'est déjà la version courante")
	ErrRestoreNotAllowed = errors.New("restauration impossible dans l'état actuel du document")
)

// RestoreVersion crée une nouvelle version courante à partir du contenu d'une ancienne : l'historique
// reste intact (rien n'est écrasé) et l'ancienne version peut ensuite être modifiée normalement.
func (s *CollaborationService) RestoreVersion(ctx context.Context, docID, versionID, userID uint, role string) (*models.DocumentVersion, error) {
	ok, perms, err := s.CanAccess(docID, userID, role)
	if err != nil || !ok || !s.requirePerm(perms, models.PermWrite) || !models.CapabilitiesForRole(role).WriteDocuments {
		return nil, errors.New("forbidden")
	}
	doc, err := s.docRepo.FindByID(docID)
	if err != nil {
		return nil, err
	}
	if doc.Status == models.DocumentStatusValidation || (doc.LockedByID != nil && *doc.LockedByID != userID && !models.RoleIsAdmin(role)) {
		return nil, ErrRestoreNotAllowed
	}
	ver, err := s.collab.GetVersion(versionID)
	if err != nil || ver.DocumentID != docID || ver.MinioObjectName == "" {
		return nil, ErrVersionNotFound
	}
	if ver.VersionNumber == doc.CurrentVersionNumber {
		return nil, ErrVersionIsCurrent
	}
	// Empreinte du contenu restauré (relue depuis le stockage).
	rc, err := config.GetObjectStream(ctx, ver.MinioBucket, ver.MinioObjectName)
	if err != nil {
		return nil, ErrStorageMissing
	}
	h := sha256.New()
	n, err := io.Copy(h, rc)
	rc.Close()
	if err != nil {
		return nil, ErrStorageMissing
	}
	key := config.NewArchiveObjectName(ver.FileName)
	if err := config.CopyObject(ctx, ver.MinioBucket, ver.MinioObjectName, s.bucket, key); err != nil {
		return nil, err
	}
	obj := UploadedObject{
		Bucket: s.bucket, Key: key, FileName: ver.FileName, MimeType: ver.MimeType,
		SHA256: hex.EncodeToString(h.Sum(nil)), Size: n,
		Comment: fmt.Sprintf("Restauration de la version %d", ver.VersionNumber),
	}
	nv, err := s.registerVersion(ctx, doc, userID, obj)
	if err != nil {
		_ = config.RemoveObject(ctx, s.bucket, key)
		return nil, err
	}
	return nv, nil
}
