package services

import (
	"os"
	"testing"
	"time"

	"archiflow/backend/internal/models"
)

func TestAssertScanAllowsContent(t *testing.T) {
	s := &DocumentService{}
	old := time.Now().Add(-1 * time.Hour)
	fresh := time.Now()

	cases := []struct {
		name   string
		status string
		created time.Time
		required string
		ok     bool
	}{
		{"empty", "", old, "", true},
		{"clean", models.ScanStatusClean, old, "", true},
		{"skipped", models.ScanStatusSkipped, old, "", true},
		{"infected", models.ScanStatusInfected, old, "", false},
		{"pending-stale", models.ScanStatusPending, old, "", true},
		{"pending-fresh", models.ScanStatusPending, fresh, "", false},
		{"pending-required", models.ScanStatusPending, old, "true", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prev := os.Getenv("ANTIVIRUS_REQUIRED")
			_ = os.Setenv("ANTIVIRUS_REQUIRED", tc.required)
			defer os.Setenv("ANTIVIRUS_REQUIRED", prev)

			err := s.assertScanAllowsContent(&models.Document{
				ScanStatus: tc.status,
				CreatedAt:  tc.created,
			})
			if tc.ok && err != nil {
				t.Fatalf("unexpected err %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
