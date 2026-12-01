package handlers

import "testing"

func TestBlockedExtensionFollowsConfiguration(t *testing.T) {
	t.Setenv("UPLOAD_BLOCKED_EXTENSIONS", "")
	for _, name := range []string{"page.html", "badge.svg", "run.exe", "report.pdf"} {
		if blockedExtension(name) {
			t.Fatalf("%s: tout type doit être accepté par défaut", name)
		}
	}
	t.Setenv("UPLOAD_BLOCKED_EXTENSIONS", ".exe")
	if !blockedExtension("/inbox/RUN.EXE") || blockedExtension("report.pdf") {
		t.Fatal("liste configurable non appliquée")
	}
}
