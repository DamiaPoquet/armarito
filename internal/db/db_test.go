package db_test

import (
	"context"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/db"
)

func TestOpenMigrateAndFTS5(t *testing.T) {
	ctx := context.Background()
	store, err := db.OpenTest(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	defer store.Close()

	if err := store.CheckFTS5(ctx); err != nil {
		t.Fatalf("fts5 check: %v", err)
	}

	var listCount int
	if err := store.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM shopping_lists`).Scan(&listCount); err != nil {
		t.Fatalf("query shopping_lists: %v", err)
	}
	if listCount != 1 {
		t.Fatalf("expected default shopping list, got %d", listCount)
	}

	// Verify reader pool enforces read-only mode
	if _, err := store.Reader().ExecContext(ctx, `INSERT INTO shopping_lists(name) VALUES('ShouldFail')`); err == nil {
		t.Fatal("expected reader pool write to fail with query_only")
	}
}
