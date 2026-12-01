package utils

import (
	"net/http"
	"testing"
)

func TestSafeInlineContentType(t *testing.T) {
	for _, m := range []string{"text/html", "Text/HTML; charset=utf-8", "application/xhtml+xml", "application/javascript", "text/javascript", "text/xml", "application/xml"} {
		if got := SafeInlineContentType(m); got != "text/plain; charset=utf-8" {
			t.Fatalf("%s -> %s", m, got)
		}
	}
	for _, m := range []string{"application/pdf", "image/png", "image/svg+xml", "video/mp4", "text/plain"} {
		if got := SafeInlineContentType(m); got != m {
			t.Fatalf("%s -> %s", m, got)
		}
	}
	h := http.Header{}
	ApplyPreviewSecurityHeaders(h, "image/svg+xml")
	if h.Get("Content-Security-Policy") == "" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("en-têtes de sécurité manquants")
	}
}
