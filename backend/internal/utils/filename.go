package utils

import (
	"mime"
	"net/http"
	"path"
	"strings"
)

// SafeFileExt returns a lowercase extension safe for object storage keys.
func SafeFileExt(original string) string {
	ext := strings.ToLower(path.Ext(path.Base(original)))
	if ext == "" || len(ext) > 12 {
		return ""
	}
	for _, r := range ext {
		if (r >= 'a' && r <= 'z') || r == '.' || (r >= '0' && r <= '9') {
			continue
		}
		return ""
	}
	if strings.Contains(ext, "..") {
		return ""
	}
	return ext
}

// SanitizeDisplayFilename strips path segments for Content-Disposition.
func SanitizeDisplayFilename(name string) string {
	name = path.Base(strings.TrimSpace(name))
	if name == "" || name == "." {
		return "document"
	}
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '"' || r == '\\' {
			return -1
		}
		return r
	}, name)
	if name == "" {
		return "document"
	}
	return name
}

// ContentDispositionAttachment builds a safe attachment header.
func ContentDispositionAttachment(filename string) string {
	fn := SanitizeDisplayFilename(filename)
	return mime.FormatMediaType("attachment", map[string]string{"filename": fn})
}

func ContentDispositionInline(filename string) string {
	fn := SanitizeDisplayFilename(filename)
	return mime.FormatMediaType("inline", map[string]string{"filename": fn})
}

// SafeInlineContentType neutralise les types que le navigateur exécuterait :
// ils sont restitués comme texte brut.
func SafeInlineContentType(mimeType string) string {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	if i := strings.Index(m, ";"); i >= 0 {
		m = strings.TrimSpace(m[:i])
	}
	if m == "image/svg+xml" {
		return m // affiché comme image, isolé par la CSP sandbox
	}
	if strings.Contains(m, "html") || strings.Contains(m, "javascript") ||
		strings.Contains(m, "ecmascript") || strings.HasSuffix(m, "/xml") || strings.HasSuffix(m, "+xml") {
		return "text/plain; charset=utf-8"
	}
	return mimeType
}

// ApplyPreviewSecurityHeaders mitigates XSS when serving user content inline.
// Les PDF sont exclus de la CSP sandbox, qui désactive la visionneuse intégrée.
func ApplyPreviewSecurityHeaders(h http.Header, mime string) {
	h.Set("X-Content-Type-Options", "nosniff")
	if !strings.HasPrefix(strings.ToLower(mime), "application/pdf") {
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'")
	}
}
