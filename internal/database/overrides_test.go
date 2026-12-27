package database_test

import (
	"testing"

	"github.com/bigredeye/notmanytask/internal/models"
	"github.com/bigredeye/notmanytask/internal/testdb"
)

func TestOverrideAfterReset(t *testing.T) {
	db := testdb.Open(t)
	if err := db.AddOverride("alice", "task", 7, models.PipelineStatusFailed); err != nil {
		t.Fatal(err)
	}
	before, err := db.ListUserOverrides("alice")
	if err != nil || len(before) != 1 || before[0].Score != 7 {
		t.Fatalf("initial override: got %v, err %v", before, err)
	}
	if err := db.RemoveOverride("alice", "task"); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.ListUserOverrides("alice"); err != nil || len(rows) != 0 {
		t.Fatalf("after reset: got %v, err %v", rows, err)
	}
	if err := db.AddOverride("alice", "task", 0, models.PipelineStatusSuccess); err != nil {
		t.Fatal(err)
	}
	after, err := db.ListUserOverrides("alice")
	if err != nil || len(after) != 1 {
		t.Fatalf("after setting zero: got %v, err %v", after, err)
	}
	if got := after[0]; got.ID != before[0].ID || got.Score != 0 || got.Status != models.PipelineStatusSuccess {
		t.Fatalf("expected row %d restored with score 0 and status success, got %+v", before[0].ID, got)
	}
}

func TestOverrideScoreMigration(t *testing.T) {
	db := testdb.Open(t)
	// Reproduce the column type used by servers with integer-only grades.
	if err := db.Exec("ALTER TABLE overridden_scores ALTER COLUMN score TYPE bigint").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO overridden_scores (gitlab_login, task, score, status)
        VALUES ('alice', 'project', 3250, 'success')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.OverriddenScore{}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddOverride("bob", "exam", 9.81, models.PipelineStatusSuccess); err != nil {
		t.Fatal(err)
	}
	// A second startup must preserve both old overrides and new grades.
	if err := db.AutoMigrate(&models.OverriddenScore{}); err != nil {
		t.Fatal(err)
	}
	for login, want := range map[string]float64{"alice": 3250, "bob": 9.81} {
		rows, err := db.ListUserOverrides(login)
		if err != nil || len(rows) != 1 || rows[0].Score != want {
			t.Fatalf("after migration for %s: got %+v, err %v, want %g", login, rows, err, want)
		}
	}
}
