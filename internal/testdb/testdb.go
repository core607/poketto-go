// Package testdb gives PostgreSQL integration tests their own disposable schemas.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Open skips the test when no database was explicitly supplied.
func Open(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	testURL := os.Getenv("POKETTO_TEST_DATABASE_URL")
	if testURL == "" {
		t.Skip("POKETTO_TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	config, err := pgxpool.ParseConfig(testURL)
	requireOK(t, "parse the test database configuration", err)
	config.MinConns = 0
	config.MinIdleConns = 0
	config.MaxConns = 4
	admin, err := pgxpool.NewWithConfig(ctx, config)
	requireOK(t, "open the test database", err)
	t.Cleanup(admin.Close)

	var nonce [16]byte
	rand.Read(nonce[:])
	schema := "poketto_test_" + hex.EncodeToString(nonce[:])
	identifier := pgx.Identifier{schema}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+identifier)
	requireOK(t, "create an isolated test schema", err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := admin.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE")
		requireOK(t, "remove the isolated test schema", err)
	})

	config = config.Copy()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	requireOK(t, "open the isolated schema pool", err)
	t.Cleanup(pool.Close)
	return ctx, pool
}

func requireOK(t *testing.T, operation string, err error) {
	t.Helper()
	if err == nil {
		return
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		t.Fatalf("%s failed: SQLSTATE %s", operation, pgErr.Code)
	}
	t.Fatalf("%s failed: %T", operation, err)
}
