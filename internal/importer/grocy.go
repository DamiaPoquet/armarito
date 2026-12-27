package importer

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/mattn/go-sqlite3"

	"github.com/DamiaPoquet/armarito/internal/db"
)

// Options configures an upstream grocy.db import.
type Options struct {
	SourceDB string
	TargetDB string
	MediaSrc string // Optional Grocy data/storage dir containing productpictures/ & recipepictures/
	MediaDst string // Optional Armarito media dir
	DryRun   bool
}

// Report summarizes counts imported and skipped from grocy.db.
type Report struct {
	DryRun            bool           `json:"dry_run"`
	Counts            map[string]int `json:"counts"`
	SkippedShadowRecs int            `json:"skipped_shadow_recipes"`
	ConvertedNeverExp int            `json:"converted_never_expires_dates"`
	SkippedTables     []string       `json:"skipped_non_kitchen_tables"`
	CopiedMediaFiles  int            `json:"copied_media_files"`
	Warnings          []string       `json:"warnings,omitempty"`
}

// ImportGrocy reads an existing Grocy database without modifying it and copies your
// pantry items, stock, shopping lists, recipes, and meal plans into Armarito.
func ImportGrocy(ctx context.Context, opts Options) (Report, error) {
	rep := Report{
		DryRun: opts.DryRun,
		Counts: map[string]int{},
	}
	if strings.TrimSpace(opts.SourceDB) == "" {
		return rep, fmt.Errorf("source grocy.db path is required")
	}
	if _, err := os.Stat(opts.SourceDB); err != nil {
		return rep, fmt.Errorf("stat source db: %w", err)
	}

	escaped := (&url.URL{Path: opts.SourceDB}).EscapedPath()
	src, err := sql.Open("sqlite3", "file:"+escaped+"?mode=ro&immutable=1")
	if err != nil {
		return rep, fmt.Errorf("open grocy.db read-only: %w", err)
	}
	defer src.Close()
	if err := src.PingContext(ctx); err != nil {
		return rep, fmt.Errorf("ping grocy.db: %w", err)
	}

	// Detect existing tables in grocy.db
	srcTables := map[string]bool{}
	tRows, err := src.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		return rep, err
	}
	for tRows.Next() {
		var name string
		if err := tRows.Scan(&name); err == nil {
			srcTables[name] = true
		}
	}
	_ = tRows.Close()

	for _, nonKitchen := range []string{"chores", "chores_log", "tasks", "task_categories", "batteries", "battery_charge_cycles", "equipment", "userfields", "userentities", "userobjects"} {
		if srcTables[nonKitchen] {
			rep.SkippedTables = append(rep.SkippedTables, nonKitchen)
		}
	}

	if opts.DryRun {
		countTable := func(tbl, where string) int {
			if !srcTables[tbl] {
				return 0
			}
			// #nosec G202 -- table and filter strings are hardcoded constants in this importer
			q := "SELECT COUNT(*) FROM " + tbl
			if where != "" {
				q += " WHERE " + where
			}
			var n int
			_ = src.QueryRowContext(ctx, q).Scan(&n)
			return n
		}
		rep.Counts["locations"] = countTable("locations", "")
		rep.Counts["product_groups"] = countTable("product_groups", "")
		rep.Counts["shopping_locations"] = countTable("shopping_locations", "")
		rep.Counts["quantity_units"] = countTable("quantity_units", "")
		rep.Counts["products"] = countTable("products", "")
		rep.Counts["quantity_unit_conversions"] = countTable("quantity_unit_conversions", "")
		rep.Counts["product_barcodes"] = countTable("product_barcodes", "")
		rep.Counts["stock_lots"] = countTable("stock", "")
		rep.Counts["stock_ledger"] = countTable("stock_log", "")
		rep.Counts["shopping_lists"] = countTable("shopping_lists", "")
		rep.Counts["shopping_list_items"] = countTable("shopping_list", "")
		if srcTables["recipes"] {
			if hasColumn(ctx, src, "recipes", "type") {
				rep.Counts["recipes"] = countTable("recipes", "type = 'normal'")
				rep.SkippedShadowRecs = countTable("recipes", "type != 'normal'")
			} else {
				rep.Counts["recipes"] = countTable("recipes", "")
			}
		}
		rep.Counts["recipe_ingredients"] = countTable("recipes_pos", "")
		rep.Counts["recipe_nestings"] = countTable("recipes_nestings", "")
		rep.Counts["meal_plan_sections"] = countTable("meal_plan_sections", "")
		rep.Counts["meal_plan_entries"] = countTable("meal_plan", "")
		return rep, nil
	}

	targetStore, err := db.Open(ctx, opts.TargetDB)
	if err != nil {
		return rep, fmt.Errorf("open target db: %w", err)
	}
	defer targetStore.Close()

	err = targetStore.WithTx(ctx, func(tx *sql.Tx) error {
		// Defer link checks until all tables finish importing so original IDs are preserved.
		if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
			return err
		}

		// Clear seeded default shopping_lists & meal_plan_sections if source provides them.
		if srcTables["shopping_lists"] {
			_, _ = tx.ExecContext(ctx, `DELETE FROM shopping_lists`)
		}
		if srcTables["meal_plan_sections"] {
			_, _ = tx.ExecContext(ctx, `DELETE FROM meal_plan_sections`)
		}

		// 1. locations
		if srcTables["locations"] {
			hasFreezer := hasColumn(ctx, src, "locations", "is_freezer")
			hasActive := hasColumn(ctx, src, "locations", "active")
			q := `SELECT id, name, COALESCE(description, '')`
			if hasFreezer {
				q += `, COALESCE(is_freezer, 0)`
			} else {
				q += `, 0`
			}
			if hasActive {
				q += `, COALESCE(active, 1)`
			} else {
				q += `, 1`
			}
			q += ` FROM locations`
			rows, err := src.QueryContext(ctx, q)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var name, desc string
				var freezer, active int
				if err := rows.Scan(&id, &name, &desc, &freezer, &active); err != nil {
					_ = rows.Close()
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO locations (id, name, description, is_freezer, active) VALUES (?, ?, ?, ?, ?)`,
					id, name, desc, clamp01(freezer), clamp01(active)); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["locations"]++
			}
			_ = rows.Close()
		}

		// 2. product_groups
		if srcTables["product_groups"] {
			rows, err := src.QueryContext(ctx, `SELECT id, name, COALESCE(description, '') FROM product_groups`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var name, desc string
				if err := rows.Scan(&id, &name, &desc); err != nil {
					_ = rows.Close()
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO product_groups (id, name, description) VALUES (?, ?, ?)`, id, name, desc); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["product_groups"]++
			}
			_ = rows.Close()
		}

		// 3. shopping_locations
		if srcTables["shopping_locations"] {
			rows, err := src.QueryContext(ctx, `SELECT id, name, COALESCE(description, '') FROM shopping_locations`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var name, desc string
				if err := rows.Scan(&id, &name, &desc); err != nil {
					_ = rows.Close()
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO shopping_locations (id, name, description) VALUES (?, ?, ?)`, id, name, desc); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["shopping_locations"]++
			}
			_ = rows.Close()
		}

		// 4. quantity_units
		if srcTables["quantity_units"] {
			rows, err := src.QueryContext(ctx, `SELECT id, name, COALESCE(name_plural, name), COALESCE(description, '') FROM quantity_units`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var name, plural, desc string
				if err := rows.Scan(&id, &name, &plural, &desc); err != nil {
					_ = rows.Close()
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO quantity_units (id, name, name_plural, description) VALUES (?, ?, ?, ?)`, id, name, plural, desc); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["quantity_units"]++
			}
			_ = rows.Close()
		}

		// 5. products
		if srcTables["products"] {
			col := func(name, def string) string {
				if hasColumn(ctx, src, "products", name) {
					return "COALESCE(" + name + ", " + def + ")"
				}
				return def
			}
			colNull := func(name string) string {
				if hasColumn(ctx, src, "products", name) {
					return name
				}
				return "NULL"
			}
			// #nosec G201 -- column expressions come solely from hardcoded column names checked against PRAGMA table_info
			q := fmt.Sprintf(`
				SELECT id, name, %s, %s, %s, %s,
				       location_id, %s, %s, %s,
				       qu_id_stock, qu_id_purchase, %s, %s,
				       %s, %s, %s,
				       %s, %s, %s, %s,
				       %s, %s, %s, %s, %s, %s,
				       %s, %s, %s, %s, %s, %s
				FROM products
			`,
				col("description", "''"), col("active", "1"), colNull("parent_product_id"), colNull("product_group_id"),
				colNull("default_consume_location_id"), col("move_on_open", "0"), colNull("shopping_location_id"),
				col("qu_id_consume", "qu_id_stock"), col("qu_id_price", "qu_id_purchase"),
				col("min_stock_amount", "0"), col("cumulate_min_stock_amount_of_sub_products", "0"), col("due_type", "1"),
				col("default_best_before_days", "0"), col("default_best_before_days_after_open", "0"),
				col("default_best_before_days_after_freezing", "0"), col("default_best_before_days_after_thawing", "0"),
				col("should_not_be_frozen", "0"), col("treat_opened_as_out_of_stock", "1"), col("disable_open", "0"), col("no_own_stock", "0"),
				col("hide_on_stock_overview", "0"), col("not_check_stock_fulfillment_for_recipes", "0"),
				col("enable_tare_weight_handling", "0"), col("tare_weight", "0"), col("calories", "0"),
				col("quick_consume_amount", "1"), col("quick_open_amount", "1"), colNull("picture_file_name"),
			)
			rows, err := src.QueryContext(ctx, q)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, locID, quStock, quPurch, quConsume, quPrice int64
				var parentID, groupID, defConsumeLoc, shopLoc sql.NullInt64
				var name, desc string
				var pic sql.NullString
				var active, moveOnOpen, cumulate, dueTypeInt, defDays, openDays, freezeDays, thawDays int
				var noFreeze, treatOpen, disableOpen, noOwn, hideOv, notCheckRec, enableTare int
				var minStock, tareW, cals, qConsume, qOpen float64
				if err := rows.Scan(
					&id, &name, &desc, &active, &parentID, &groupID,
					&locID, &defConsumeLoc, &moveOnOpen, &shopLoc,
					&quStock, &quPurch, &quConsume, &quPrice,
					&minStock, &cumulate, &dueTypeInt,
					&defDays, &openDays, &freezeDays, &thawDays,
					&noFreeze, &treatOpen, &disableOpen, &noOwn, &hideOv, &notCheckRec,
					&enableTare, &tareW, &cals, &qConsume, &qOpen, &pic,
				); err != nil {
					_ = rows.Close()
					return err
				}
				dueType := "best_before"
				if dueTypeInt == 2 {
					dueType = "expiration"
				}
				if qConsume <= 0 {
					qConsume = 1
				}
				if qOpen <= 0 {
					qOpen = 1
				}
				if minStock < 0 {
					minStock = 0
				}
				if tareW < 0 {
					tareW = 0
				}
				if cals < 0 {
					cals = 0
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT OR REPLACE INTO products (
						id, name, description, active, parent_product_id, product_group_id,
						location_id, default_consume_location_id, move_on_open, shopping_location_id,
						qu_id_stock, qu_id_purchase, qu_id_consume, qu_id_price,
						min_stock_amount, cumulate_min_stock_of_children, due_type,
						default_best_before_days, default_best_before_days_after_open,
						default_best_before_days_after_freezing, default_best_before_days_after_thawing,
						should_not_be_frozen, treat_opened_as_out_of_stock, disable_open, no_own_stock,
						hide_on_stock_overview, not_check_stock_fulfillment_for_recipes,
						enable_tare_weight, tare_weight, calories, quick_consume_amount, quick_open_amount, picture_file_name
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				`,
					id, name, desc, clamp01(active), nullPos(parentID), nullPos(groupID),
					locID, nullPos(defConsumeLoc), clamp01(moveOnOpen), nullPos(shopLoc),
					quStock, quPurch, quConsume, quPrice,
					minStock, clamp01(cumulate), dueType,
					defDays, openDays, freezeDays, thawDays,
					clamp01(noFreeze), clamp01(treatOpen), clamp01(disableOpen), clamp01(noOwn),
					clamp01(hideOv), clamp01(notCheckRec),
					clamp01(enableTare), tareW, cals, qConsume, qOpen, nullStr(pic),
				); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["products"]++
			}
			_ = rows.Close()
		}

		// 6. quantity_unit_conversions
		if srcTables["quantity_unit_conversions"] {
			rows, err := src.QueryContext(ctx, `SELECT id, from_qu_id, to_qu_id, factor, product_id FROM quantity_unit_conversions WHERE factor > 0`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, fromQU, toQU int64
				var factor float64
				var pid sql.NullInt64
				if err := rows.Scan(&id, &fromQU, &toQU, &factor, &pid); err != nil {
					_ = rows.Close()
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO quantity_unit_conversions (id, from_qu_id, to_qu_id, factor, product_id) VALUES (?, ?, ?, ?, ?)`,
					id, fromQU, toQU, factor, nullPos(pid)); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["quantity_unit_conversions"]++
			}
			_ = rows.Close()
		}

		// 7. product_barcodes
		if srcTables["product_barcodes"] {
			rows, err := src.QueryContext(ctx, `SELECT id, product_id, barcode, qu_id, amount, shopping_location_id, last_price, COALESCE(note, '') FROM product_barcodes`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, pid int64
				var code, note string
				var quID, slID sql.NullInt64
				var amt, lastP sql.NullFloat64
				if err := rows.Scan(&id, &pid, &code, &quID, &amt, &slID, &lastP, &note); err != nil {
					_ = rows.Close()
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO product_barcodes (id, product_id, barcode, qu_id, amount, shopping_location_id, last_price_micros, note) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					id, pid, code, nullPos(quID), nullPosFloat(amt), nullPos(slID), floatToMicros(lastP), note); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["product_barcodes"]++
			}
			_ = rows.Close()
		}

		// 8. recipes (skip Grocy's internal meal-plan helper recipes)
		validRecipes := map[int64]bool{}
		if srcTables["recipes"] {
			hasType := hasColumn(ctx, src, "recipes", "type")
			q := `SELECT id, name, COALESCE(description, ''), COALESCE(base_servings, 1), COALESCE(desired_servings, 1), COALESCE(not_check_shoppinglist, 0), product_id, picture_file_name`
			if hasType {
				q += `, COALESCE(type, 'normal')`
			} else {
				q += `, 'normal'`
			}
			q += ` FROM recipes`
			rows, err := src.QueryContext(ctx, q)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var name, desc, rType string
				var base, desired float64
				var notCheck int
				var prodID sql.NullInt64
				var pic sql.NullString
				if err := rows.Scan(&id, &name, &desc, &base, &desired, &notCheck, &prodID, &pic, &rType); err != nil {
					_ = rows.Close()
					return err
				}
				if rType != "normal" {
					rep.SkippedShadowRecs++
					continue
				}
				if base <= 0 {
					base = 1
				}
				if desired <= 0 {
					desired = base
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT OR REPLACE INTO recipes (id, name, description, base_servings, desired_servings, not_check_shopping_list, produces_product_id, picture_file_name)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				`, id, name, desc, base, desired, clamp01(notCheck), nullPos(prodID), nullStr(pic)); err != nil {
					_ = rows.Close()
					return err
				}
				validRecipes[id] = true
				rep.Counts["recipes"]++
			}
			_ = rows.Close()
		}

		// 9. recipes_pos -> recipe_ingredients
		if srcTables["recipes_pos"] {
			rows, err := src.QueryContext(ctx, `
				SELECT id, recipe_id, product_id, amount, qu_id, COALESCE(ingredient_group, ''), COALESCE(note, ''),
				       COALESCE(variable_amount, ''), COALESCE(only_check_single_unit_in_stock, 0),
				       COALESCE(not_check_stock_fulfillment, 0), COALESCE(price_factor, 1), COALESCE(round_up, 0)
				FROM recipes_pos WHERE amount > 0
			`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, recID, prodID, quID int64
				var amt, pf float64
				var grp, note, varAmt string
				var onlySingle, notCheck, roundUp int
				if err := rows.Scan(&id, &recID, &prodID, &amt, &quID, &grp, &note, &varAmt, &onlySingle, &notCheck, &pf, &roundUp); err != nil {
					_ = rows.Close()
					return err
				}
				if !validRecipes[recID] {
					continue
				}
				if pf < 0 {
					pf = 1
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT OR REPLACE INTO recipe_ingredients (
						id, recipe_id, product_id, amount, qu_id, ingredient_group, note, variable_amount,
						only_check_single_unit_in_stock, not_check_stock_fulfillment, price_factor, round_up
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				`, id, recID, prodID, amt, quID, grp, note, varAmt, clamp01(onlySingle), clamp01(notCheck), pf, clamp01(roundUp)); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["recipe_ingredients"]++
			}
			_ = rows.Close()
		}

		// 10. recipes_nestings -> recipe_nestings
		if srcTables["recipes_nestings"] {
			rows, err := src.QueryContext(ctx, `SELECT id, recipe_id, includes_recipe_id, COALESCE(servings, 1) FROM recipes_nestings`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, recID, incID int64
				var serv float64
				if err := rows.Scan(&id, &recID, &incID, &serv); err != nil {
					_ = rows.Close()
					return err
				}
				if !validRecipes[recID] || !validRecipes[incID] || recID == incID {
					continue
				}
				if serv <= 0 {
					serv = 1
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO recipe_nestings (id, recipe_id, includes_recipe_id, servings) VALUES (?, ?, ?, ?)`, id, recID, incID, serv); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["recipe_nestings"]++
			}
			_ = rows.Close()
		}

		// 11. stock -> stock_lots (converting '2999-12-31' -> NULL!)
		if srcTables["stock"] {
			rows, err := src.QueryContext(ctx, `
				SELECT id, stock_id, product_id, location_id, shopping_location_id, amount,
				       best_before_date, COALESCE(purchased_date, date('now')), price, COALESCE(open, 0), opened_date, COALESCE(note, '')
				FROM stock WHERE amount > 0
			`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, pid, locID int64
				var slID sql.NullInt64
				var lotUID, purch, note string
				var due, openedDate sql.NullString
				var amt float64
				var price sql.NullFloat64
				var opened int
				if err := rows.Scan(&id, &lotUID, &pid, &locID, &slID, &amt, &due, &purch, &price, &opened, &openedDate, &note); err != nil {
					_ = rows.Close()
					return err
				}
				cleanDue, wasNever := cleanGrocyDate(due)
				if wasNever {
					rep.ConvertedNeverExp++
				}
				cleanOpen, _ := cleanGrocyDate(openedDate)
				if _, err := tx.ExecContext(ctx, `
					INSERT OR REPLACE INTO stock_lots (
						id, lot_uid, product_id, location_id, shopping_location_id, amount,
						best_before_date, purchased_date, price_micros, opened, opened_date, note
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				`, id, lotUID, pid, locID, nullPos(slID), amt, cleanDue, trimDate(purch), floatToMicros(price), clamp01(opened), cleanOpen, note); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["stock_lots"]++
			}
			_ = rows.Close()
		}

		// 12. stock_log -> stock_ledger
		if srcTables["stock_log"] {
			rows, err := src.QueryContext(ctx, `
				SELECT id, COALESCE(transaction_id, ''), correlation_id, COALESCE(stock_id, ''), product_id,
				       location_id, shopping_location_id, recipe_id, transaction_type, amount,
				       best_before_date, purchased_date, used_date, opened_date, price,
				       COALESCE(spoiled, 0), COALESCE(note, ''), COALESCE(undone, 0), undone_timestamp
				FROM stock_log
			`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, pid int64
				var txID, lotUID, txType, note string
				var corID, due, purch, used, opened, undoneAt sql.NullString
				var locID, slID, recID sql.NullInt64
				var amt float64
				var price sql.NullFloat64
				var spoiled, undone int
				if err := rows.Scan(&id, &txID, &corID, &lotUID, &pid, &locID, &slID, &recID, &txType, &amt, &due, &purch, &used, &opened, &price, &spoiled, &note, &undone, &undoneAt); err != nil {
					_ = rows.Close()
					return err
				}
				mappedType := mapGrocyTxType(txType)
				cleanDue, wasNever := cleanGrocyDate(due)
				if wasNever {
					rep.ConvertedNeverExp++
				}
				var validRecID any
				if recID.Valid && validRecipes[recID.Int64] {
					validRecID = recID.Int64
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT OR REPLACE INTO stock_ledger (
						id, transaction_id, correlation_id, lot_uid, product_id, location_id, shopping_location_id,
						recipe_id, transaction_type, amount, best_before_date, purchased_date, used_date, opened_date,
						price_micros, spoiled, note, undone, undone_at
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				`, id, txID, nullStr(corID), lotUID, pid, nullPos(locID), nullPos(slID),
					validRecID, mappedType, amt, cleanDue, cleanSimpleDate(purch), cleanSimpleDate(used), cleanSimpleDate(opened),
					floatToMicros(price), clamp01(spoiled), note, clamp01(undone), nullStr(undoneAt)); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["stock_ledger"]++
			}
			_ = rows.Close()
		}

		// 13. shopping_lists & shopping_list
		if srcTables["shopping_lists"] {
			rows, err := src.QueryContext(ctx, `SELECT id, name, COALESCE(description, '') FROM shopping_lists`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var name, desc string
				if err := rows.Scan(&id, &name, &desc); err != nil {
					_ = rows.Close()
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO shopping_lists (id, name, description) VALUES (?, ?, ?)`, id, name, desc); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["shopping_lists"]++
			}
			_ = rows.Close()
		}
		if srcTables["shopping_list"] {
			rows, err := src.QueryContext(ctx, `SELECT id, COALESCE(shopping_list_id, 1), product_id, COALESCE(amount, 1), qu_id, COALESCE(note, ''), COALESCE(done, 0) FROM shopping_list`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, listID int64
				var pid, quID sql.NullInt64
				var amt float64
				var note string
				var done int
				if err := rows.Scan(&id, &listID, &pid, &amt, &quID, &note, &done); err != nil {
					_ = rows.Close()
					return err
				}
				if amt <= 0 {
					amt = 1
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO shopping_list_items (id, shopping_list_id, product_id, amount, qu_id, note, done) VALUES (?, ?, ?, ?, ?, ?, ?)`,
					id, listID, nullPos(pid), amt, nullPos(quID), note, clamp01(done)); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["shopping_list_items"]++
			}
			_ = rows.Close()
		}

		// 14. meal_plan_sections & meal_plan
		if srcTables["meal_plan_sections"] {
			rows, err := src.QueryContext(ctx, `SELECT id, name, COALESCE(sort_number, 0), COALESCE(time_info, '') FROM meal_plan_sections`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var name, timeInfo string
				var sortNum int
				if err := rows.Scan(&id, &name, &sortNum, &timeInfo); err != nil {
					_ = rows.Close()
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO meal_plan_sections (id, name, sort_order, time_info) VALUES (?, ?, ?, ?)`, id, name, sortNum, timeInfo); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["meal_plan_sections"]++
			}
			_ = rows.Close()
		}
		if srcTables["meal_plan"] {
			rows, err := src.QueryContext(ctx, `
				SELECT id, day, section_id, type, recipe_id, recipe_servings, product_id, product_amount, product_qu_id, COALESCE(note, ''), COALESCE(done, 0)
				FROM meal_plan
			`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var day, typ, note string
				var secID, recID, pid, pQU sql.NullInt64
				var recServ, pAmt sql.NullFloat64
				var done int
				if err := rows.Scan(&id, &day, &secID, &typ, &recID, &recServ, &pid, &pAmt, &pQU, &note, &done); err != nil {
					_ = rows.Close()
					return err
				}
				if typ != "recipe" && typ != "product" && typ != "note" {
					continue
				}
				if typ == "recipe" && (!recID.Valid || !validRecipes[recID.Int64]) {
					continue
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT OR REPLACE INTO meal_plan_entries (id, day, section_id, entry_type, recipe_id, recipe_servings, product_id, product_amount, product_qu_id, note, done)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				`, id, trimDate(day), nullPos(secID), typ, nullPos(recID), nullPosFloat(recServ), nullPos(pid), nullPosFloat(pAmt), nullPos(pQU), note, clamp01(done)); err != nil {
					_ = rows.Close()
					return err
				}
				rep.Counts["meal_plan_entries"]++
			}
			_ = rows.Close()
		}

		// Rebuild search indexes so imported products and recipes are searchable right away.
		_, _ = tx.ExecContext(ctx, `INSERT INTO products_fts(products_fts) VALUES('rebuild')`)
		_, _ = tx.ExecContext(ctx, `INSERT INTO recipes_fts(recipes_fts) VALUES('rebuild')`)
		return nil
	})
	if err != nil {
		return rep, fmt.Errorf("import transaction failed: %w", err)
	}

	// Optional media directory copy
	if opts.MediaSrc != "" && opts.MediaDst != "" {
		pairs := [][2]string{
			{"productpictures", "products"},
			{"recipepictures", "recipes"},
		}
		for _, pair := range pairs {
			srcDir := filepath.Join(opts.MediaSrc, pair[0])
			dstDir := filepath.Join(opts.MediaDst, pair[1])
			entries, err := os.ReadDir(srcDir)
			if err != nil {
				continue
			}
			if err := os.MkdirAll(dstDir, 0o750); err != nil {
				continue
			}
			srcRoot, err := os.OpenRoot(srcDir)
			if err != nil {
				continue
			}
			dstRoot, err := os.OpenRoot(dstDir)
			if err != nil {
				_ = srcRoot.Close()
				continue
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				if copyFileInRoots(srcRoot, dstRoot, e.Name()) == nil {
					rep.CopiedMediaFiles++
				}
			}
			_ = dstRoot.Close()
			_ = srcRoot.Close()
		}
	}

	return rep, nil
}

func hasColumn(ctx context.Context, dbConn *sql.DB, table, col string) bool {
	rows, err := dbConn.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			if strings.EqualFold(name, col) {
				return true
			}
		}
	}
	return false
}

func mapGrocyTxType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "purchase":
		return "purchase"
	case "consume":
		return "consume"
	case "product-opened", "open":
		return "open"
	case "transfer_from", "transfer-from":
		return "transfer_from"
	case "transfer_to", "transfer-to":
		return "transfer_to"
	case "inventory-correction", "inventory_correction":
		return "inventory_correction"
	case "self-production", "self_production":
		return "self_production"
	case "stock-edit-old", "edit_old":
		return "edit_old"
	case "stock-edit-new", "edit_new":
		return "edit_new"
	default:
		return "inventory_correction"
	}
}

func cleanGrocyDate(s sql.NullString) (any, bool) {
	if !s.Valid {
		return nil, false
	}
	d := trimDate(s.String)
	if d == "" {
		return nil, false
	}
	if d == "2999-12-31" {
		return nil, true
	}
	return d, false
}

func cleanSimpleDate(s sql.NullString) any {
	if !s.Valid {
		return nil
	}
	d := trimDate(s.String)
	if d == "" {
		return nil
	}
	return d
}

func trimDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func floatToMicros(v sql.NullFloat64) any {
	if !v.Valid {
		return nil
	}
	return int64(math.Round(v.Float64 * 1_000_000))
}

func nullPos(v sql.NullInt64) any {
	if !v.Valid || v.Int64 <= 0 {
		return nil
	}
	return v.Int64
}

func nullPosFloat(v sql.NullFloat64) any {
	if !v.Valid || v.Float64 <= 0 {
		return nil
	}
	return v.Float64
}

func nullStr(v sql.NullString) any {
	if !v.Valid || strings.TrimSpace(v.String) == "" {
		return nil
	}
	return strings.TrimSpace(v.String)
}

func clamp01(v int) int {
	if v != 0 {
		return 1
	}
	return 0
}

func copyFileInRoots(srcRoot, dstRoot *os.Root, name string) error {
	in, err := srcRoot.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := dstRoot.Create(name)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
