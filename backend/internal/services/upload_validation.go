package services

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"archiflow/backend/internal/config"
)

const (
	// MAX_CONTENT_LENGTH — classic multipart ceiling (Flask-style name for scanners / ops).
	MAX_CONTENT_LENGTH = 20 * 1024 * 1024
	MaxUploadBytes     = MAX_CONTENT_LENGTH // alias
)

// MaxUploadBytesConfigured returns classic multipart max size.
// Honors MAX_CONTENT_LENGTH or MAX_UPLOAD_BYTES env (bytes).
func MaxUploadBytesConfigured() int64 {
	for _, key := range []string{"MAX_CONTENT_LENGTH", "MAX_UPLOAD_BYTES"} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			continue
		}
		n, err := strconv.ParseInt(raw, 10, 64)
		if err == nil && n > 0 {
			return n
		}
	}
	return MAX_CONTENT_LENGTH
}

// Tous les types de fichiers sont acceptés pour les utilisateurs authentifiés.
// La protection repose sur l'antivirus et sur le mode de restitution : un contenu actif
// (HTML, SVG, script) n'est jamais exécuté par le navigateur (voir utils.SafeInlineContentType).
// Un administrateur peut interdire des extensions via UPLOAD_BLOCKED_EXTENSIONS=".exe,.bat".

// dangerousDepositExt : refusées sur les dépôts anonymes (liens publics).
var dangerousDepositExt = map[string]struct{}{
	".exe": {}, ".bat": {}, ".cmd": {}, ".com": {},
	".msi": {}, ".dll": {}, ".scr": {},
	".vbs": {}, ".jar": {},
	".html": {}, ".htm": {}, ".svg": {},
	".php": {}, ".phtml": {}, ".asp": {}, ".aspx": {},
}

// IsUploadExtensionBlocked applique la liste d'interdiction configurable (vide par défaut).
func IsUploadExtensionBlocked(fileName string) bool {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext == "" {
		return false
	}
	for _, raw := range strings.Split(os.Getenv("UPLOAD_BLOCKED_EXTENSIONS"), ",") {
		item := strings.ToLower(strings.TrimSpace(raw))
		if item == "" {
			continue
		}
		if !strings.HasPrefix(item, ".") {
			item = "." + item
		}
		if item == ext {
			return true
		}
	}
	return false
}

// ValidateAnonymousDeposit restreint les fichiers déposés sans authentification.
func ValidateAnonymousDeposit(fileName string) error {
	_, dangerous := dangerousDepositExt[strings.ToLower(filepath.Ext(fileName))]
	if dangerous || IsUploadExtensionBlocked(fileName) {
		return fmt.Errorf("type de fichier interdit pour securite")
	}
	return nil
}

// ValidateMultipartFile checks size (MAX_CONTENT_LENGTH) and detects the MIME type of multipart uploads.
func ValidateMultipartFile(fh *multipart.FileHeader) (contentType string, raw []byte, err error) {
	if fh == nil {
		return "", nil, fmt.Errorf("file is required")
	}
	// Flask-equivalent: reject when Content-Length / declared size exceeds MAX_CONTENT_LENGTH.
	if fh.Size > MAX_CONTENT_LENGTH {
		return "", nil, fmt.Errorf("file exceeds MAX_CONTENT_LENGTH=%d", MAX_CONTENT_LENGTH)
	}
	limit := MaxUploadBytesConfigured()
	if limit > 0 && limit < MAX_CONTENT_LENGTH {
		if fh.Size > limit {
			return "", nil, fmt.Errorf("file exceeds MAX_CONTENT_LENGTH=%d", limit)
		}
	} else {
		limit = MAX_CONTENT_LENGTH
	}
	if IsUploadExtensionBlocked(fh.Filename) {
		return "", nil, fmt.Errorf("type de fichier interdit pour securite")
	}

	file, err := fh.Open()
	if err != nil {
		return "", nil, err
	}
	defer file.Close()

	raw, err = io.ReadAll(io.LimitReader(file, MAX_CONTENT_LENGTH+1))
	if err != nil {
		return "", nil, err
	}
	if int64(len(raw)) > MAX_CONTENT_LENGTH || int64(len(raw)) > limit {
		return "", nil, fmt.Errorf("file exceeds MAX_CONTENT_LENGTH=%d", MAX_CONTENT_LENGTH)
	}

	contentType = fh.Header.Get("Content-Type")
	detectedType := http.DetectContentType(raw)
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = detectedType
	}
	if contentType == "" || len(contentType) > 255 {
		contentType = "application/octet-stream"
	}
	return contentType, raw, nil
}

// ValidateResumableUploadMeta checks name and size without reading file bytes.
func ValidateResumableUploadMeta(fileName, contentType string, fileSize int64) error {
	if strings.TrimSpace(fileName) == "" {
		return fmt.Errorf("file name is required")
	}
	if IsUploadExtensionBlocked(fileName) {
		return fmt.Errorf("type de fichier interdit pour securite")
	}
	if fileSize <= 0 {
		return fmt.Errorf("fichier vide")
	}
	max := config.MaxResumableUploadBytes()
	if fileSize > max {
		return fmt.Errorf("fichier trop volumineux (max %d Go)", max/(1<<30))
	}
	return nil
}
