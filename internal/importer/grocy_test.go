package importer_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/importer"
)

func TestImportGrocySyntheticDB(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "grocy.db")
	dstPath := filepath.Join(dir, "armarito.db")

	// Build a minimal upstream grocy.db fixture including quirks: '2999-12-31', shadow recipes, chores table, hyphenated tx types.
	src, err := sql.Open("sqlite3", srcPath)
	if err != nil {
		t.Fatalf("open fixture grocy.db: %v", err)
	}
	ddl := `
		CREATE TABLE locations (id INTEGER PRIMARY KEY, name TEXT, description TEXT, is_freezer INTEGER, active INTEGER);
		CREATE TABLE product_groups (id INTEGER PRIMARY KEY, name TEXT, description TEXT);
		CREATE TABLE shopping_locations (id INTEGER PRIMARY KEY, name TEXT, description TEXT);
		CREATE TABLE quantity_units (id INTEGER PRIMARY KEY, name TEXT, name_plural TEXT, description TEXT);
		CREATE TABLE products (
			id INTEGER PRIMARY KEY, name TEXT, description TEXT, active INTEGER, parent_product_id INTEGER,
			product_group_id INTEGER, location_id INTEGER, qu_id_stock INTEGER, qu_id_purchase INTEGER,
			min_stock_amount REAL, due_type INTEGER, default_best_before_days INTEGER
		);
		CREATE TABLE quantity_unit_conversions (id INTEGER PRIMARY KEY, from_qu_id INTEGER, to_qu_id INTEGER, factor REAL, product_id INTEGER);
		CREATE TABLE product_barcodes (id INTEGER PRIMARY KEY, product_id INTEGER, barcode TEXT, qu_id INTEGER, amount REAL, shopping_location_id INTEGER, last_price REAL, note TEXT);
		CREATE TABLE stock (id INTEGER PRIMARY KEY, stock_id TEXT, product_id INTEGER, location_id INTEGER, shopping_location_id INTEGER, amount REAL, best_before_date TEXT, purchased_date TEXT, price REAL, open INTEGER, opened_date TEXT, note TEXT);
		CREATE TABLE stock_log (id INTEGER PRIMARY KEY, transaction_id TEXT, correlation_id TEXT, stock_id TEXT, product_id INTEGER, location_id INTEGER, shopping_location_id INTEGER, recipe_id INTEGER, transaction_type TEXT, amount REAL, best_before_date TEXT, purchased_date TEXT, used_date TEXT, opened_date TEXT, price REAL, spoiled INTEGER, note TEXT, undone INTEGER, undone_timestamp TEXT);
		CREATE TABLE shopping_lists (id INTEGER PRIMARY KEY, name TEXT, description TEXT);
		CREATE TABLE shopping_list (id INTEGER PRIMARY KEY, shopping_list_id INTEGER, product_id INTEGER, amount REAL, qu_id INTEGER, note TEXT, done INTEGER);
		CREATE TABLE recipes (id INTEGER PRIMARY KEY, name TEXT, description TEXT, base_servings REAL, desired_servings REAL, not_check_shoppinglist INTEGER, product_id INTEGER, picture_file_name TEXT, type TEXT);
		CREATE TABLE recipes_pos (id INTEGER PRIMARY KEY, recipe_id INTEGER, product_id INTEGER, amount REAL, qu_id INTEGER, ingredient_group TEXT, note TEXT, variable_amount TEXT, only_check_single_unit_in_stock INTEGER, not_check_stock_fulfillment INTEGER, price_factor REAL, round_up INTEGER);
		CREATE TABLE recipes_nestings (id INTEGER PRIMARY KEY, recipe_id INTEGER, includes_recipe_id INTEGER, servings REAL);
		CREATE TABLE meal_plan_sections (id INTEGER PRIMARY KEY, name TEXT, sort_number INTEGER, time_info TEXT);
		CREATE TABLE meal_plan (id INTEGER PRIMARY KEY, day TEXT, section_id INTEGER, type TEXT, recipe_id INTEGER, recipe_servings REAL, product_id INTEGER, product_amount REAL, product_qu_id INTEGER, note TEXT, done INTEGER);
		CREATE TABLE chores (id INTEGER PRIMARY KEY, name TEXT);

		INSERT INTO locations VALUES (5, 'Pantry', '', 0, 1);
		INSERT INTO product_groups VALUES (2, 'Dry Goods', '');
		INSERT INTO shopping_locations VALUES (3, 'Co-op', '');
		INSERT INTO quantity_units VALUES (1, 'Gram', 'Grams', ''), (2, 'Pack', 'Packs', '');
		INSERT INTO products VALUES (42, 'Sea Salt', 'Never expires', 1, NULL, 2, 5, 1, 2, 100, 1, -1);
		INSERT INTO quantity_unit_conversions VALUES (1, 2, 1, 500, 42);
		INSERT INTO product_barcodes VALUES (1, 42, '1234567890123', 2, 1, 3, 2.49, '');
		INSERT INTO stock VALUES (1, 'x_salt_1', 42, 5, 3, 500, '2999-12-31', '2026-01-01', 0.00498, 0, NULL, '');
		INSERT INTO stock_log VALUES (1, 'tx1', NULL, 'x_salt_1', 42, 5, 3, NULL, 'inventory-correction', 500, '2999-12-31', '2026-01-01', NULL, NULL, 0.00498, 0, '', 0, NULL);
		INSERT INTO shopping_lists VALUES (1, 'Groceries', '');
		INSERT INTO shopping_list VALUES (1, 1, 42, 1, 2, '', 0);
		INSERT INTO recipes VALUES (7, 'Salted Caramel', 'Melt sugar', 4, 4, 0, NULL, NULL, 'normal');
		INSERT INTO recipes VALUES (99, '2026-06-10', '', 1, 1, 0, NULL, NULL, 'mealplan-day');
		INSERT INTO recipes_pos VALUES (1, 7, 42, 5, 1, '', '', '', 0, 0, 1, 0);
		INSERT INTO meal_plan_sections VALUES (1, 'Dessert', 30, '20:00');
		INSERT INTO meal_plan VALUES (1, '2026-06-10', 1, 'recipe', 7, 4, NULL, NULL, NULL, '', 0);
		INSERT INTO chores VALUES (1, 'Take out trash');
	`
	if _, err := src.ExecContext(ctx, ddl); err != nil {
		t.Fatalf("seed grocy.db: %v", err)
	}
	_ = src.Close()

	// 1. Dry-run report
	dry, err := importer.ImportGrocy(ctx, importer.Options{SourceDB: srcPath, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run import: %v", err)
	}
	if dry.Counts["products"] != 1 || dry.Counts["recipes"] != 1 || dry.SkippedShadowRecs != 1 || len(dry.SkippedTables) != 1 {
		t.Fatalf("unexpected dry-run report: %+v", dry)
	}

	// 2. Real import
	rep, err := importer.ImportGrocy(ctx, importer.Options{SourceDB: srcPath, TargetDB: dstPath})
	if err != nil {
		t.Fatalf("real import: %v", err)
	}
	if rep.ConvertedNeverExp != 2 || rep.SkippedShadowRecs != 1 {
		t.Fatalf("unexpected import report: %+v", rep)
	}

	// 3. Verify preserved ID 42, NULL best_before_date, price_micros, and absence of shadow recipe 99
	dst, err := db.Open(ctx, dstPath)
	if err != nil {
		t.Fatalf("open imported armarito.db: %v", err)
	}
	defer dst.Close()

	var due sql.NullString
	var priceMicros int64
	if err := dst.Reader().QueryRowContext(ctx, `SELECT best_before_date, price_micros FROM stock_lots WHERE product_id = 42`).Scan(&due, &priceMicros); err != nil {
		t.Fatalf("query imported lot: %v", err)
	}
	if due.Valid {
		t.Fatalf("expected '2999-12-31' converted to NULL, got %q", due.String)
	}
	if priceMicros != 4980 {
		t.Fatalf("expected price_micros=4980, got %d", priceMicros)
	}
	var recCount int
	_ = dst.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM recipes`).Scan(&recCount)
	if recCount != 1 {
		t.Fatalf("expected 1 normal recipe (shadow recipe stripped), got %d", recCount)
	}
}
