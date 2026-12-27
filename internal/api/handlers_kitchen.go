package api

import (
	"net/http"

	"github.com/DamiaPoquet/armarito/internal/domain/mealplan"
	"github.com/DamiaPoquet/armarito/internal/domain/recipes"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

// ============================================================================
// SHOPPING LISTS
// ============================================================================

func (h *Handler) handleListShoppingLists(w http.ResponseWriter, r *http.Request) {
	items, err := h.app.Shopping.ListShoppingLists(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleCreateShoppingList(w http.ResponseWriter, r *http.Request) {
	var in shopping.ListInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	l, err := h.app.Shopping.CreateShoppingList(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, l)
}

func (h *Handler) handleUpdateShoppingList(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in shopping.ListInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	l, err := h.app.Shopping.UpdateShoppingList(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, l)
}

func (h *Handler) handleDeleteShoppingList(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Shopping.DeleteShoppingList(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleListShoppingItems(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	list, err := h.app.Shopping.GetShoppingList(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items, err := h.app.Shopping.ListItems(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"list": list, "items": items})
}

func (h *Handler) handleAddShoppingItem(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in shopping.ItemInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	it, err := h.app.Shopping.AddItem(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, it)
}

func (h *Handler) handleUpdateShoppingItem(w http.ResponseWriter, r *http.Request) {
	listID, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	itemID, err := PathInt64(r, "itemId")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in shopping.UpdateItemInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	it, err := h.app.Shopping.UpdateItem(r.Context(), listID, itemID, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, it)
}

func (h *Handler) handleDeleteShoppingItem(w http.ResponseWriter, r *http.Request) {
	listID, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	itemID, err := PathInt64(r, "itemId")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Shopping.DeleteItem(r.Context(), listID, itemID); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleShoppingAddMissing(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	n, err := h.app.Shopping.AddMissingProducts(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"added_count": n})
}

func (h *Handler) handleShoppingAddVolatile(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var body struct {
		IncludeDue     bool `json:"include_due"`
		IncludeOverdue bool `json:"include_overdue"`
		IncludeExpired bool `json:"include_expired"`
	}
	_ = DecodeJSON(r, &body)
	if !body.IncludeDue && !body.IncludeOverdue && !body.IncludeExpired {
		body.IncludeOverdue = true
		body.IncludeExpired = true
	}
	n, err := h.app.Shopping.AddVolatileProducts(r.Context(), id, body.IncludeDue, body.IncludeOverdue, body.IncludeExpired)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"added_count": n})
}

func (h *Handler) handleShoppingClear(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var body struct {
		DoneOnly bool `json:"done_only"`
	}
	_ = DecodeJSON(r, &body)
	removed, err := h.app.Shopping.Clear(r.Context(), id, body.DoneOnly)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"removed_count": removed})
}

func (h *Handler) handleShoppingPurchaseChecked(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	res, err := h.app.Shopping.PurchaseCheckedToStock(r.Context(), id, UserIDPtr(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

// ============================================================================
// RECIPES
// ============================================================================

func (h *Handler) handleListRecipes(w http.ResponseWriter, r *http.Request) {
	items, err := h.app.Recipes.List(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleGetRecipe(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	det, err := h.app.Recipes.GetDetails(r.Context(), id, QueryFloat64Ptr(r, "servings"))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, det)
}

func (h *Handler) handleCreateRecipe(w http.ResponseWriter, r *http.Request) {
	var in recipes.RecipeInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	rec, err := h.app.Recipes.Create(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, rec)
}

func (h *Handler) handleUpdateRecipe(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in recipes.RecipeInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	rec, err := h.app.Recipes.Update(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, rec)
}

func (h *Handler) handleDeleteRecipe(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Recipes.Delete(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleCopyRecipe(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	rec, err := h.app.Recipes.Copy(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, rec)
}

func (h *Handler) handleAddRecipeIngredient(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in recipes.IngredientInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	ing, err := h.app.Recipes.AddIngredient(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, ing)
}

func (h *Handler) handleUpdateRecipeIngredient(w http.ResponseWriter, r *http.Request) {
	recID, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	ingID, err := PathInt64(r, "ingId")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in recipes.IngredientInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	ing, err := h.app.Recipes.UpdateIngredient(r.Context(), recID, ingID, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, ing)
}

func (h *Handler) handleDeleteRecipeIngredient(w http.ResponseWriter, r *http.Request) {
	recID, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	ingID, err := PathInt64(r, "ingId")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Recipes.DeleteIngredient(r.Context(), recID, ingID); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleAddRecipeNesting(w http.ResponseWriter, r *http.Request) {
	recID, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var body struct {
		IncludesRecipeID int64   `json:"includes_recipe_id"`
		Servings         float64 `json:"servings"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		WriteError(w, r, err)
		return
	}
	n, err := h.app.Recipes.AddNesting(r.Context(), recID, body.IncludesRecipeID, body.Servings)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, n)
}

func (h *Handler) handleDeleteRecipeNesting(w http.ResponseWriter, r *http.Request) {
	recID, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	nestID, err := PathInt64(r, "nestingId")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.Recipes.DeleteNesting(r.Context(), recID, nestID); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleRecipesFulfillment(w http.ResponseWriter, r *http.Request) {
	items, err := h.app.Recipes.ComputeAllFulfillments(r.Context(), QueryBool(r, "prioritize_expiring", true))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleRecipeFulfillment(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	ful, err := h.app.Recipes.ComputeFulfillment(r.Context(), id, QueryFloat64Ptr(r, "servings"))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, ful)
}

func (h *Handler) handleCookRecipe(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var body struct {
		Servings *float64 `json:"servings"`
	}
	_ = DecodeJSON(r, &body)
	res, err := h.app.Recipes.Cook(r.Context(), id, body.Servings, UserIDPtr(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleRecipeAddMissing(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var body struct {
		ShoppingListID     int64    `json:"shopping_list_id"`
		Servings           *float64 `json:"servings"`
		ExcludedProductIDs []int64  `json:"excluded_product_ids"`
	}
	_ = DecodeJSON(r, &body)
	n, err := h.app.Recipes.AddMissingToShoppingList(r.Context(), id, body.ShoppingListID, body.Servings, body.ExcludedProductIDs)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"added_count": n})
}

// ============================================================================
// MEAL PLAN & CALENDAR
// ============================================================================

func (h *Handler) handleListMealPlanSections(w http.ResponseWriter, r *http.Request) {
	items, err := h.app.MealPlan.ListSections(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleCreateMealPlanSection(w http.ResponseWriter, r *http.Request) {
	var in mealplan.SectionInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	sec, err := h.app.MealPlan.CreateSection(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, sec)
}

func (h *Handler) handleUpdateMealPlanSection(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in mealplan.SectionInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	sec, err := h.app.MealPlan.UpdateSection(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, sec)
}

func (h *Handler) handleDeleteMealPlanSection(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.MealPlan.DeleteSection(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleGetMealPlan(w http.ResponseWriter, r *http.Request) {
	from, _ := plaindate.Parse(r.URL.Query().Get("from"))
	to, _ := plaindate.Parse(r.URL.Query().Get("to"))
	sum, err := h.app.MealPlan.GetRangeSummary(r.Context(), from, to)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, sum)
}

func (h *Handler) handleCreateMealPlanEntry(w http.ResponseWriter, r *http.Request) {
	var in mealplan.EntryInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	e, err := h.app.MealPlan.CreateEntry(r.Context(), in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusCreated, e)
}

func (h *Handler) handleUpdateMealPlanEntry(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in mealplan.EntryInput
	if err := DecodeJSON(r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	e, err := h.app.MealPlan.UpdateEntry(r.Context(), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, e)
}

func (h *Handler) handleDeleteMealPlanEntry(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.app.MealPlan.DeleteEntry(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleCookMealPlanEntry(w http.ResponseWriter, r *http.Request) {
	id, err := PathInt64(r, "id")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var body struct {
		Servings *float64 `json:"servings"`
	}
	if r.ContentLength != 0 {
		if err := DecodeJSON(r, &body); err != nil {
			WriteError(w, r, err)
			return
		}
	}
	txID, err := h.app.MealPlan.CookEntryWithServings(r.Context(), id, body.Servings, UserIDPtr(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"entry_id": id, "transaction_id": txID})
}

func (h *Handler) handleMealPlanAddMissing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From           plaindate.PlainDate `json:"from"`
		To             plaindate.PlainDate `json:"to"`
		ShoppingListID int64               `json:"shopping_list_id"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		WriteError(w, r, err)
		return
	}
	n, err := h.app.MealPlan.AddRangeMissingToShoppingList(r.Context(), body.From, body.To, body.ShoppingListID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"added_count": n})
}

func (h *Handler) handleGetCalendar(w http.ResponseWriter, r *http.Request) {
	from, _ := plaindate.Parse(r.URL.Query().Get("from"))
	to, _ := plaindate.Parse(r.URL.Query().Get("to"))
	evs, err := h.app.Calendar.ListEvents(r.Context(), from, to)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": evs})
}

func (h *Handler) handleGetCalendarICal(w http.ResponseWriter, r *http.Request) {
	// Authorize via secret share token, session/API key, or AuthDisabled.
	token := r.URL.Query().Get("token")
	expected, _ := h.app.Auth.EnsureCalendarToken(r.Context())
	if token == "" || token != expected {
		if _, err := AuthenticateRequest(h.app, r, "ical"); err != nil {
			WriteError(w, r, err)
			return
		}
	}
	from, _ := plaindate.Parse(r.URL.Query().Get("from"))
	to, _ := plaindate.Parse(r.URL.Query().Get("to"))
	ics, err := h.app.Calendar.GenerateICal(r.Context(), from, to, h.app.Config.BaseURL)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="armarito-kitchen.ics"`)
	w.WriteHeader(http.StatusOK)
	// #nosec G705 -- plain text iCalendar output served with text/calendar and X-Content-Type-Options: nosniff
	_, _ = w.Write([]byte(ics))
}
