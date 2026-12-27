package api

import (
	"net/http"

	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
)

func (h *Handler) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit := QueryInt(r, "limit", 20)
	res, err := h.app.Catalog.Search(r.Context(), q, limit)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

// --- Locations ---
func (h *Handler) handleListLocations(w http.ResponseWriter, r *http.Request) {
	if CheckETag(w, r, "locations", h.app.Events.Version()) {
		return
	}
	items, err := h.app.Catalog.ListLocations(r.Context(), QueryBool(r, "include_inactive", false))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleCreateLocation(w http.ResponseWriter, r *http.Request) {
	var in catalog.LocationInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	loc, err := h.app.Catalog.CreateLocation(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, loc)
}

func (h *Handler) handleUpdateLocation(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in catalog.LocationInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	loc, err := h.app.Catalog.UpdateLocation(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, loc)
}

func (h *Handler) handleDeleteLocation(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Catalog.DeleteLocation(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Product Groups ---
func (h *Handler) handleListProductGroups(w http.ResponseWriter, r *http.Request) {
	items, err := h.app.Catalog.ListProductGroups(r.Context(), QueryBool(r, "include_inactive", false))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleCreateProductGroup(w http.ResponseWriter, r *http.Request) {
	var in catalog.ProductGroupInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	g, err := h.app.Catalog.CreateProductGroup(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, g)
}

func (h *Handler) handleUpdateProductGroup(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in catalog.ProductGroupInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	g, err := h.app.Catalog.UpdateProductGroup(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, g)
}

func (h *Handler) handleDeleteProductGroup(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Catalog.DeleteProductGroup(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Shopping Locations ---
func (h *Handler) handleListShoppingLocations(w http.ResponseWriter, r *http.Request) {
	items, err := h.app.Catalog.ListShoppingLocations(r.Context(), QueryBool(r, "include_inactive", false))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleCreateShoppingLocation(w http.ResponseWriter, r *http.Request) {
	var in catalog.ShoppingLocationInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	sl, err := h.app.Catalog.CreateShoppingLocation(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, sl)
}

func (h *Handler) handleUpdateShoppingLocation(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in catalog.ShoppingLocationInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	sl, err := h.app.Catalog.UpdateShoppingLocation(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, sl)
}

func (h *Handler) handleDeleteShoppingLocation(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Catalog.DeleteShoppingLocation(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Quantity Units & Conversions ---
func (h *Handler) handleListQuantityUnits(w http.ResponseWriter, r *http.Request) {
	items, err := h.app.Catalog.ListQuantityUnits(r.Context(), QueryBool(r, "include_inactive", false))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleCreateQuantityUnit(w http.ResponseWriter, r *http.Request) {
	var in catalog.QuantityUnitInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	u, err := h.app.Catalog.CreateQuantityUnit(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, u)
}

func (h *Handler) handleUpdateQuantityUnit(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in catalog.QuantityUnitInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	u, err := h.app.Catalog.UpdateQuantityUnit(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, u)
}

func (h *Handler) handleDeleteQuantityUnit(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Catalog.DeleteQuantityUnit(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleListUnitConversions(w http.ResponseWriter, r *http.Request) {
	items, err := h.app.Catalog.ListUnitConversions(r.Context(), QueryInt64Ptr(r, "product_id"))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleCreateUnitConversion(w http.ResponseWriter, r *http.Request) {
	var in catalog.UnitConversionInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	c, err := h.app.Catalog.CreateUnitConversion(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, c)
}

func (h *Handler) handleDeleteUnitConversion(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Catalog.DeleteUnitConversion(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Products & Barcodes ---
func (h *Handler) handleListProducts(w http.ResponseWriter, r *http.Request) {
	if CheckETag(w, r, "products", h.app.Events.Version()) {
		return
	}
	items, err := h.app.Catalog.ListProducts(r.Context(), QueryBool(r, "include_inactive", false))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleGetProduct(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	p, err := h.app.Catalog.GetProduct(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, p)
}

func (h *Handler) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in catalog.ProductInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	p, err := h.app.Catalog.CreateProduct(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, p)
}

func (h *Handler) handleUpdateProduct(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in catalog.ProductInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	p, err := h.app.Catalog.UpdateProduct(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, p)
}

func (h *Handler) handleDeleteProduct(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Catalog.DeleteProduct(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleCopyProduct(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	p, err := h.app.Catalog.CopyProduct(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, p)
}

func (h *Handler) handleMergeProducts(w http.ResponseWriter, r *http.Request) {
	keepID, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var body struct {
		RemoveProductID int64 `json:"remove_product_id"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Stock.MergeProducts(r.Context(), keepID, body.RemoveProductID); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleListProductBarcodes(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items, err := h.app.Catalog.ListProductBarcodes(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleCreateProductBarcode(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in catalog.BarcodeInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	b, err := h.app.Catalog.CreateBarcode(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, b)
}

func (h *Handler) handleDeleteBarcode(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Catalog.DeleteBarcode(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
