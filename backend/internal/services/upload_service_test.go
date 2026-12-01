package services

import (
	"testing"

	"archiflow/backend/internal/config"
)

func TestTotalPartsCalculation(t *testing.T) {
	partSize := int64(64 << 20)
	cases := []struct {
		size int64
		want int
	}{
		{0, 1},
		{1, 1},
		{partSize, 1},
		{partSize + 1, 2},
		{50 * (1 << 30), config.TotalParts(50*(1<<30), partSize)},
	}
	for _, tc := range cases {
		got := config.TotalParts(tc.size, partSize)
		if got < 1 {
			t.Fatalf("size %d: got %d parts", tc.size, got)
		}
		if tc.size == 0 && got != 1 {
			t.Fatalf("empty size should be 1 part, got %d", got)
		}
	}
}

func TestValidateResumableUploadMeta(t *testing.T) {
	if err := ValidateResumableUploadMeta("doc.pdf", "application/pdf", 1024); err != nil {
		t.Fatalf("expected ok: %v", err)
	}
	if err := ValidateResumableUploadMeta("clip.mp4", "video/mp4", 1<<30); err != nil {
		t.Fatalf("video expected ok: %v", err)
	}
	for _, name := range []string{"outil.exe", "page.html", "logo.svg", "archive.iso", "sans_extension"} {
		if err := ValidateResumableUploadMeta(name, "text/html", 1024); err != nil {
			t.Fatalf("%s: tout type doit être accepté: %v", name, err)
		}
	}
	t.Setenv("UPLOAD_BLOCKED_EXTENSIONS", "exe, .BAT")
	if err := ValidateResumableUploadMeta("virus.EXE", "", 1024); err == nil {
		t.Fatal("expected configured extension to be blocked")
	}
	if err := ValidateResumableUploadMeta("run.bat", "", 1024); err == nil {
		t.Fatal("expected configured extension to be blocked")
	}
}

func TestValidateAnonymousDeposit(t *testing.T) {
	if err := ValidateAnonymousDeposit("facture.pdf"); err != nil {
		t.Fatalf("pdf attendu ok: %v", err)
	}
	if err := ValidateAnonymousDeposit("page.html"); err == nil {
		t.Fatal("dépôt anonyme html attendu refusé")
	}
}

func TestPartSizeStaysUnderS3Limit(t *testing.T) {
	for _, size := range []int64{1, 1 << 30, 50 << 30, 700 << 30, 5 << 40} {
		part := config.PartSizeForFile(size)
		if n := config.TotalParts(size, part); n > 10000 {
			t.Fatalf("size %d: %d parts", size, n)
		}
		if part < config.MinMultipartPartSize {
			t.Fatalf("size %d: part %d trop petite", size, part)
		}
	}
}
