// Package testdb provides isolated PostgreSQL databases for integration tests.
package testdb

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.uber.org/zap"

	"github.com/bigredeye/notmanytask/internal/database"
)

func Open(t testing.TB) *database.DataBase {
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
	db, err := database.OpenDataBase(zap.NewNop(), dsn)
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
