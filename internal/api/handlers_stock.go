package api

import (
	"net/http"
	"strconv"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/barcode"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func (h *Handler) handleStockOverview(w http.ResponseWriter, r *http.Request) {
	if CheckETag(w, r, "stock-overview-"+r.URL.RawQuery, h.app.Events.Version()) {
		return
	}
	items, err := h.app.Stock.GetOverview(r.Context(), stock.OverviewFilter{
		LocationID:        QueryInt64Ptr(r, "location_id"),
		ProductGroupID:    QueryInt64Ptr(r, "product_group_id"),
		IncludeOutOfStock: QueryBool(r, "include_out_of_stock", false),
		DueSoonDays:       QueryInt(r, "due_soon_days", 0),
		Query:             r.URL.Query().Get("q"),
	})
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items, "data_version": h.app.Events.Version()})
}

func (h *Handler) handleStockVolatile(w http.ResponseWriter, r *http.Request) {
	if CheckETag(w, r, "stock-volatile-"+r.URL.RawQuery, h.app.Events.Version()) {
		return
	}
	vol, err := h.app.Stock.GetVolatile(r.Context(), QueryInt(r, "due_soon_days", 0))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, vol)
}

func (h *Handler) handleStockAnalytics(w http.ResponseWriter, r *http.Request) {
	if CheckETag(w, r, "stock-analytics-"+r.URL.RawQuery, h.app.Events.Version()) {
		return
	}
	var fromDate, toDate plaindate.PlainDate
	if raw := r.URL.Query().Get("from"); raw != "" {
		parsed, err := plaindate.Parse(raw)
		if err != nil {
			WriteError(w, r, domain.InvalidInput("invalid from date: expected YYYY-MM-DD"))
			return
		}
		fromDate = parsed
	}
	if raw := r.URL.Query().Get("to"); raw != "" {
		parsed, err := plaindate.Parse(raw)
		if err != nil {
			WriteError(w, r, domain.InvalidInput("invalid to date: expected YYYY-MM-DD"))
			return
		}
		toDate = parsed
	}
	stats, err := h.app.Stock.GetAnalytics(r.Context(), stock.AnalyticsFilter{
		Period:      r.URL.Query().Get("period"),
		From:        fromDate,
		To:          toDate,
		DueSoonDays: QueryInt(r, "due_soon_days", 0),
	})
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, stats)
}

func (h *Handler) handleStockProductDetails(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	det, err := h.app.Stock.GetProductDetails(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, det)
}

func (h *Handler) handleStockProductLots(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	lots, err := h.app.Stock.ListProductLots(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": lots})
}

func (h *Handler) handleStockPriceHistory(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	pts, err := h.app.Stock.GetPriceHistory(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": pts})
}

func (h *Handler) handleStockPurchase(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in stock.PurchaseInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	in.ProductID = id
	in.UserID = UserIDPtr(r.Context())
	res, err := h.app.Stock.Purchase(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

func (h *Handler) handleStockConsume(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in stock.ConsumeInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	in.ProductID = id
	in.UserID = UserIDPtr(r.Context())
	res, err := h.app.Stock.Consume(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleStockOpen(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in stock.OpenInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	in.ProductID = id
	in.UserID = UserIDPtr(r.Context())
	res, err := h.app.Stock.Open(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleStockTransfer(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in stock.TransferInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	in.ProductID = id
	in.UserID = UserIDPtr(r.Context())
	res, err := h.app.Stock.Transfer(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleStockInventory(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in stock.InventoryInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	in.ProductID = id
	in.UserID = UserIDPtr(r.Context())
	res, err := h.app.Stock.Inventory(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleGetLot(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "lotId")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	lot, err := h.app.Stock.GetLot(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, lot)
}

func (h *Handler) handleEditLot(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "lotId")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in stock.EditLotInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	in.UserID = UserIDPtr(r.Context())
	lot, res, err := h.app.Stock.EditLot(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"lot": lot, "transaction_id": res.TransactionID})
}

func (h *Handler) handleCompactLots(w http.ResponseWriter, r *http.Request) {
	merged, err := h.app.Stock.CompactLots(r.Context(), QueryInt64Ptr(r, "product_id"))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"merged_lots": merged})
}

func (h *Handler) handleListLedger(w http.ResponseWriter, r *http.Request) {
	cursor, _ := strconv.ParseInt(r.URL.Query().Get("cursor"), 10, 64)
	items, nextCursor, err := h.app.Stock.ListLedger(r.Context(), stock.LedgerFilter{
		ProductID:     QueryInt64Ptr(r, "product_id"),
		TransactionID: r.URL.Query().Get("transaction_id"),
		IncludeUndone: QueryBool(r, "include_undone", false),
		BeforeID:      cursor,
		Limit:         QueryInt(r, "limit", 50),
	})
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := map[string]any{"items": items}
	if nextCursor > 0 {
		resp["next_cursor"] = strconv.FormatInt(nextCursor, 10)
	}
	WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleUndoTransaction(w http.ResponseWriter, r *http.Request) {
	txID := r.PathValue("txId")
	n, err := h.app.Stock.UndoTransaction(r.Context(), txID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"transaction_id": txID, "undone_entries": n})
}

func (h *Handler) handleUndoLedgerEntry(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "entryId")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	n, err := h.app.Stock.UndoEntry(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"entry_id": id, "undone_entries": n})
}

// --- Barcodes & SVG Grocycodes ---
func (h *Handler) handleResolveBarcode(w http.ResponseWriter, r *http.Request) {
	res, err := h.app.Barcode.Resolve(r.Context(), r.PathValue("code"))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleLookupBarcode(w http.ResponseWriter, r *http.Request) {
	res, err := h.app.Barcode.LookupExternal(r.Context(), r.PathValue("code"))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleGrocycodeSVG(w http.ResponseWriter, r *http.Request) {
	typ := r.PathValue("type")
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	lotUID := r.URL.Query().Get("lot")
	code, err := barcode.FormatGrocycode(typ, id, lotUID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	label := r.URL.Query().Get("label")
	if label == "" {
		if typ == barcode.TypeProduct {
			if p, err := h.app.Catalog.GetProduct(r.Context(), id); err == nil {
				label = p.Name
			}
		} else if typ == barcode.TypeRecipe {
			if rec, err := h.app.Recipes.Get(r.Context(), id); err == nil {
				label = rec.Name
			}
		}
	}
	svg, err := barcode.RenderCode128SVG(code, label)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	// #nosec G705 -- RenderCode128SVG escapes all text with html.EscapeString and response is sandboxed
	_, _ = w.Write([]byte(svg))
}
