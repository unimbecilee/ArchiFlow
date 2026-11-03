package services

import (
	"testing"

	"archiflow/backend/internal/models"
)

func TestSanitizeAndIntersectSharePerms(t *testing.T) {
	requested := []string{models.PermWrite, models.PermShare, "admin", models.PermWrite, "  "}
	clean := sanitizeSharePerms(requested)
	if len(clean) != 2 {
		t.Fatalf("sanitize got %#v", clean)
	}
	granted := []string{models.PermRead, models.PermDownload, models.PermShare}
	got := intersectPerms(clean, granted)
	if len(got) != 1 || got[0] != models.PermShare {
		t.Fatalf("intersect got %#v want [partage]", got)
	}
}

func TestIntersectRequiresReadFloor(t *testing.T) {
	got := intersectPerms(
		[]string{models.PermWrite},
		[]string{models.PermRead, models.PermDownload},
	)
	if len(got) != 0 {
		t.Fatalf("expected empty, got %#v", got)
	}
}

func TestCanManageLegalHold(t *testing.T) {
	if !CanManageLegalHold(10, 10, models.RoleUser) {
		t.Fatal("owner should manage")
	}
	if !CanManageLegalHold(10, 99, models.RoleAdmin) {
		t.Fatal("admin should manage")
	}
	if !CanManageLegalHold(10, 99, models.RoleArchivist) {
		t.Fatal("archivist should manage")
	}
	if CanManageLegalHold(10, 99, models.RoleUser) {
		t.Fatal("random user must not manage")
	}
}
