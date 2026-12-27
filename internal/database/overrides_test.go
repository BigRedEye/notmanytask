package database

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.uber.org/zap"

	"github.com/bigredeye/notmanytask/internal/models"
)

func testDatabase(t *testing.T) *DataBase {
	t.Helper()
	if testing.Short() {
		t.Skip("PostgreSQL integration test requires Docker")
	}

	ctx := context.Background()
	pg, err := postgres.Run(ctx, "postgres:16.15",
		postgres.WithPassword(uuid.NewString()),
		postgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, pg)
	if err != nil {
		t.Fatal(err)
	}
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	db, err := OpenDataBase(zap.NewNop(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	return db
}

func TestOverrideAfterReset(t *testing.T) {
	db := testDatabase(t)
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
