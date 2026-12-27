package stock

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

// UndoTransaction atomically reverses every non-undone ledger entry belonging to transactionID.
func (s *Service) UndoTransaction(ctx context.Context, transactionID string) (int, error) {
	txID := strings.TrimSpace(transactionID)
	if txID == "" {
		return 0, domain.InvalidInput("transaction_id is required")
	}
	var undoneCount int
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		entries, err := loadActiveLedgerByTxID(ctx, tx, txID)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return domain.NotFound("stock_transaction", txID)
		}
		if err := undoEntriesTx(ctx, tx, entries, txID); err != nil {
			return err
		}
		undoneCount = len(entries)
		return nil
	})
	if err == nil {
		s.publish("stock.changed", map[string]any{"transaction_id": txID, "op": "undo_transaction", "undone": undoneCount})
	}
	return undoneCount, err
}

// UndoEntry reverses a single ledger entry (and any correlated sibling entries sharing correlation_id).
func (s *Service) UndoEntry(ctx context.Context, entryID int64) (int, error) {
	var undoneCount int
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		entry, err := loadLedgerByIDTx(ctx, tx, entryID)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFound("stock_ledger_entry", entryID)
		}
		if err != nil {
			return err
		}
		if entry.Undone {
			return domain.Conflict("already_undone", "Already Undone", "this stock ledger entry has already been undone")
		}
		var entries []domain.StockLedgerEntry
		if entry.CorrelationID != nil && *entry.CorrelationID != "" {
			entries, err = loadActiveLedgerByCorID(ctx, tx, *entry.CorrelationID)
			if err != nil {
				return err
			}
		} else {
			entries = []domain.StockLedgerEntry{entry}
		}
		if err := undoEntriesTx(ctx, tx, entries, ""); err != nil {
			return err
		}
		undoneCount = len(entries)
		return nil
	})
	if err == nil {
		s.publish("stock.changed", map[string]any{"entry_id": entryID, "op": "undo_entry", "undone": undoneCount})
	}
	return undoneCount, err
}

func undoEntriesTx(ctx context.Context, tx *sql.Tx, entries []domain.StockLedgerEntry, sameTxID string) error {
	// Collect set of IDs being undone together so intra-transaction siblings don't trigger subsequent-booking errors.
	undoIDs := make(map[int64]bool, len(entries))
	maxIDByLot := make(map[string]int64)
	for _, e := range entries {
		undoIDs[e.ID] = true
		if e.ID > maxIDByLot[e.LotUID] {
			maxIDByLot[e.LotUID] = e.ID
		}
	}

	// Verify no subsequent non-undone ledger rows exist on any affected lot_uid outside this undo batch.
	for lotUID, maxID := range maxIDByLot {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM stock_ledger WHERE lot_uid = ? AND id > ? AND undone = 0`, lotUID, maxID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var laterID int64
			if err := rows.Scan(&laterID); err != nil {
				_ = rows.Close()
				return err
			}
			if !undoIDs[laterID] {
				_ = rows.Close()
				return domain.SubsequentBookings(lotUID)
			}
		}
		_ = rows.Close()
	}

	// Index entries by correlation_id so paired ops (edit_old/edit_new, open+edit_old) restore accurately.
	byCor := map[string][]domain.StockLedgerEntry{}
	for _, e := range entries {
		if e.CorrelationID != nil && *e.CorrelationID != "" {
			byCor[*e.CorrelationID] = append(byCor[*e.CorrelationID], e)
		}
	}

	// Process entries in reverse chronological order (entries already ordered id DESC).
	handledCor := map[string]bool{}
	for _, e := range entries {
		if e.CorrelationID != nil && *e.CorrelationID != "" {
			corID := *e.CorrelationID
			if handledCor[corID] {
				continue
			}
			handledCor[corID] = true
			if err := undoCorrelatedGroupTx(ctx, tx, byCor[corID]); err != nil {
				return err
			}
			continue
		}

		if err := undoSingleEntryTx(ctx, tx, e); err != nil {
			return err
		}
	}

	// Mark all entries in batch undone.
	for _, e := range entries {
		if _, err := tx.ExecContext(ctx, `UPDATE stock_ledger SET undone = 1, undone_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, e.ID); err != nil {
			return err
		}
	}
	_ = sameTxID
	return nil
}

func undoCorrelatedGroupTx(ctx context.Context, tx *sql.Tx, group []domain.StockLedgerEntry) error {
	// Identify group pattern:
	// 1. Transfer: transfer_from + transfer_to
	// 2. EditLot: edit_old + edit_new
	// 3. Open (with optional edit_old for due/loc restore)
	var editOld, editNew, openEntry, tfFrom, tfTo *domain.StockLedgerEntry
	for i := range group {
		e := &group[i]
		switch e.TransactionType {
		case domain.TxEditOld:
			editOld = e
		case domain.TxEditNew:
			editNew = e
		case domain.TxOpen:
			openEntry = e
		case domain.TxTransferFrom:
			tfFrom = e
		case domain.TxTransferTo:
			tfTo = e
		}
	}

	// Pattern 1: Transfer undo
	if tfFrom != nil && tfTo != nil {
		if err := subtractOrDeleteLotTx(ctx, tx, tfTo.LotUID, tfTo.LocationID, tfTo.Amount); err != nil {
			return err
		}
		return restoreOrAddLotTx(ctx, tx, tfFrom.LotUID, tfFrom.ProductID, tfFrom.LocationID, tfFrom.ShoppingLocationID, -tfFrom.Amount, tfFrom.BestBeforeDate, tfFrom.PurchasedDate, tfFrom.PriceMicros, tfFrom.OpenedDate != nil, tfFrom.OpenedDate, tfFrom.Note)
	}

	// Pattern 2: Open undo (possibly accompanied by edit_old if due date or location changed on open)
	if openEntry != nil {
		origLoc := openEntry.LocationID
		origDue := openEntry.BestBeforeDate
		origNote := openEntry.Note
		if editOld != nil {
			origLoc = editOld.LocationID
			origDue = editOld.BestBeforeDate
			origNote = editOld.Note
		}
		// Restore lot to unopened state with original due date & location.
		_, err := tx.ExecContext(ctx, `
			UPDATE stock_lots
			SET opened = 0, opened_date = NULL, best_before_date = ?, location_id = COALESCE(?, location_id), note = ?
			WHERE lot_uid = ?
		`, nullableDate(origDue), origLoc, origNote, openEntry.LotUID)
		return err
	}

	// Pattern 3: EditLot undo
	if editOld != nil && editNew != nil {
		_, err := tx.ExecContext(ctx, `
			UPDATE stock_lots
			SET amount = ?, best_before_date = ?, location_id = COALESCE(?, location_id),
			    shopping_location_id = ?, price_micros = ?, opened = ?, opened_date = ?, note = ?
			WHERE lot_uid = ?
		`, editOld.Amount, nullableDate(editOld.BestBeforeDate), editOld.LocationID, editOld.ShoppingLocationID,
			nullableMicros(editOld.PriceMicros), boolToInt(editOld.OpenedDate != nil), nullableDate(editOld.OpenedDate), editOld.Note, editOld.LotUID)
		return err
	}

	// Fallback: reverse each entry individually.
	for _, e := range group {
		if err := undoSingleEntryTx(ctx, tx, e); err != nil {
			return err
		}
	}
	return nil
}

func undoSingleEntryTx(ctx context.Context, tx *sql.Tx, e domain.StockLedgerEntry) error {
	switch e.TransactionType {
	case domain.TxPurchase, domain.TxSelfProduction:
		return subtractOrDeleteLotTx(ctx, tx, e.LotUID, e.LocationID, e.Amount)
	case domain.TxConsume:
		return restoreOrAddLotTx(ctx, tx, e.LotUID, e.ProductID, e.LocationID, e.ShoppingLocationID, -e.Amount, e.BestBeforeDate, e.PurchasedDate, e.PriceMicros, e.OpenedDate != nil, e.OpenedDate, e.Note)
	case domain.TxInventoryCorrection:
		if e.Amount > 0 {
			return subtractOrDeleteLotTx(ctx, tx, e.LotUID, e.LocationID, e.Amount)
		}
		return restoreOrAddLotTx(ctx, tx, e.LotUID, e.ProductID, e.LocationID, e.ShoppingLocationID, -e.Amount, e.BestBeforeDate, e.PurchasedDate, e.PriceMicros, e.OpenedDate != nil, e.OpenedDate, e.Note)
	case domain.TxOpen:
		_, err := tx.ExecContext(ctx, `UPDATE stock_lots SET opened = 0, opened_date = NULL WHERE lot_uid = ?`, e.LotUID)
		return err
	default:
		return nil
	}
}

func subtractOrDeleteLotTx(ctx context.Context, tx *sql.Tx, lotUID string, locID *int64, amount float64) error {
	var id int64
	var cur float64
	var err error
	if locID != nil {
		err = tx.QueryRowContext(ctx, `SELECT id, amount FROM stock_lots WHERE lot_uid = ? AND location_id = ? ORDER BY id DESC LIMIT 1`, lotUID, *locID).Scan(&id, &cur)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT id, amount FROM stock_lots WHERE lot_uid = ? ORDER BY id DESC LIMIT 1`, lotUID).Scan(&id, &cur)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	left := cur - amount
	if left <= eps {
		_, err = tx.ExecContext(ctx, `DELETE FROM stock_lots WHERE id = ?`, id)
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE stock_lots SET amount = ? WHERE id = ?`, left, id)
	return err
}

func restoreOrAddLotTx(
	ctx context.Context,
	tx *sql.Tx,
	lotUID string,
	productID int64,
	locID *int64,
	shopLocID *int64,
	amount float64,
	due, purchased *plaindate.PlainDate,
	priceMicros *money.Micros,
	opened bool,
	openedDate *plaindate.PlainDate,
	note string,
) error {
	targetLoc := int64(0)
	if locID != nil {
		targetLoc = *locID
	} else {
		_ = tx.QueryRowContext(ctx, `SELECT location_id FROM products WHERE id = ?`, productID).Scan(&targetLoc)
	}

	// If an existing lot row with same lot_uid & location_id & opened state exists, top it back up.
	var existingID int64
	var existingAmt float64
	err := tx.QueryRowContext(ctx, `
		SELECT id, amount FROM stock_lots
		WHERE lot_uid = ? AND location_id = ? AND opened = ?
		ORDER BY id ASC LIMIT 1
	`, lotUID, targetLoc, boolToInt(opened)).Scan(&existingID, &existingAmt)
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE stock_lots SET amount = ? WHERE id = ?`, existingAmt+amount, existingID)
		return err
	}

	purchStr := ""
	if purchased != nil && !purchased.IsZero() {
		purchStr = purchased.String()
	} else {
		purchStr = plaindate.Today().String()
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO stock_lots (
			lot_uid, product_id, location_id, shopping_location_id,
			amount, best_before_date, purchased_date, price_micros, opened, opened_date, note
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, lotUID, productID, targetLoc, shopLocID, amount, nullableDate(due), purchStr, nullableMicros(priceMicros), boolToInt(opened), nullableDate(openedDate), note)
	return err
}

func loadActiveLedgerByTxID(ctx context.Context, tx *sql.Tx, txID string) ([]domain.StockLedgerEntry, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, transaction_id, correlation_id, lot_uid, product_id, location_id, shopping_location_id,
		       recipe_id, user_id, transaction_type, amount, best_before_date, purchased_date,
		       used_date, opened_date, price_micros, spoiled, note, undone, undone_at, created_at
		FROM stock_ledger
		WHERE transaction_id = ? AND undone = 0
		ORDER BY id DESC
	`, txID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.StockLedgerEntry
	for rows.Next() {
		e, err := scanLedgerRow(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func loadActiveLedgerByCorID(ctx context.Context, tx *sql.Tx, corID string) ([]domain.StockLedgerEntry, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, transaction_id, correlation_id, lot_uid, product_id, location_id, shopping_location_id,
		       recipe_id, user_id, transaction_type, amount, best_before_date, purchased_date,
		       used_date, opened_date, price_micros, spoiled, note, undone, undone_at, created_at
		FROM stock_ledger
		WHERE correlation_id = ? AND undone = 0
		ORDER BY id DESC
	`, corID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.StockLedgerEntry
	for rows.Next() {
		e, err := scanLedgerRow(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
