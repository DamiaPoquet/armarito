package api

import (
	_ "embed"
	"net/http"

	"github.com/DamiaPoquet/armarito/internal/app"
)

//go:embed openapi.json
var openAPISpec []byte

// Handler serves Armarito's web API under /api/v1.
type Handler struct {
	app *app.App
	mux *http.ServeMux
}

// NewHandler sets up all /api/v1 routes along with sign-in, retry protection, and compression.
func NewHandler(a *app.App) http.Handler {
	h := &Handler{
		app: a,
		mux: http.NewServeMux(),
	}
	h.registerRoutes()
	var chain http.Handler = h.mux
	chain = IdempotencyMiddleware(a, chain)
	chain = APIAuthMiddleware(a, chain)
	chain = GzipMiddleware(chain)
	chain = SecurityHeadersMiddleware(chain)
	chain = RequestIDMiddleware(chain)
	chain = RecoverMiddleware(chain)
	return chain
}

func (h *Handler) registerRoutes() {
	m := h.mux

	// System, OpenAPI & SSE
	m.HandleFunc("GET /api/v1/healthz", h.handleHealthz)
	m.HandleFunc("GET /api/v1/system/info", h.handleSystemInfo)
	m.HandleFunc("GET /api/v1/events", h.handleEventsSSE)
	m.HandleFunc("GET /api/v1/settings", h.handleGetSettings)
	m.HandleFunc("PATCH /api/v1/settings", h.handlePatchSettings)
	m.HandleFunc("GET /api/v1/openapi.json", h.handleOpenAPI)
	m.HandleFunc("GET /api/v1/docs", h.handleDocsHTML)

	// Auth, Users, API Keys
	m.HandleFunc("POST /api/v1/auth/setup", h.handleAuthSetup)
	m.HandleFunc("POST /api/v1/auth/login", h.handleLogin)
	m.HandleFunc("POST /api/v1/auth/logout", h.handleLogout)
	m.HandleFunc("GET /api/v1/auth/me", h.handleMe)
	m.HandleFunc("GET /api/v1/users", h.handleListUsers)
	m.HandleFunc("POST /api/v1/users", h.handleCreateUser)
	m.HandleFunc("PATCH /api/v1/users/{id}", h.handleUpdateUser)
	m.HandleFunc("DELETE /api/v1/users/{id}", h.handleDeleteUser)
	m.HandleFunc("GET /api/v1/api-keys", h.handleListAPIKeys)
	m.HandleFunc("POST /api/v1/api-keys", h.handleCreateAPIKey)
	m.HandleFunc("DELETE /api/v1/api-keys/{id}", h.handleDeleteAPIKey)

	// Master Catalog & FTS5 Search
	m.HandleFunc("GET /api/v1/search", h.handleSearch)
	m.HandleFunc("GET /api/v1/locations", h.handleListLocations)
	m.HandleFunc("POST /api/v1/locations", h.handleCreateLocation)
	m.HandleFunc("PATCH /api/v1/locations/{id}", h.handleUpdateLocation)
	m.HandleFunc("DELETE /api/v1/locations/{id}", h.handleDeleteLocation)

	m.HandleFunc("GET /api/v1/product-groups", h.handleListProductGroups)
	m.HandleFunc("POST /api/v1/product-groups", h.handleCreateProductGroup)
	m.HandleFunc("PATCH /api/v1/product-groups/{id}", h.handleUpdateProductGroup)
	m.HandleFunc("DELETE /api/v1/product-groups/{id}", h.handleDeleteProductGroup)

	m.HandleFunc("GET /api/v1/shopping-locations", h.handleListShoppingLocations)
	m.HandleFunc("POST /api/v1/shopping-locations", h.handleCreateShoppingLocation)
	m.HandleFunc("PATCH /api/v1/shopping-locations/{id}", h.handleUpdateShoppingLocation)
	m.HandleFunc("DELETE /api/v1/shopping-locations/{id}", h.handleDeleteShoppingLocation)

	m.HandleFunc("GET /api/v1/quantity-units", h.handleListQuantityUnits)
	m.HandleFunc("POST /api/v1/quantity-units", h.handleCreateQuantityUnit)
	m.HandleFunc("PATCH /api/v1/quantity-units/{id}", h.handleUpdateQuantityUnit)
	m.HandleFunc("DELETE /api/v1/quantity-units/{id}", h.handleDeleteQuantityUnit)

	m.HandleFunc("GET /api/v1/unit-conversions", h.handleListUnitConversions)
	m.HandleFunc("POST /api/v1/unit-conversions", h.handleCreateUnitConversion)
	m.HandleFunc("DELETE /api/v1/unit-conversions/{id}", h.handleDeleteUnitConversion)

	m.HandleFunc("GET /api/v1/products", h.handleListProducts)
	m.HandleFunc("POST /api/v1/products", h.handleCreateProduct)
	m.HandleFunc("GET /api/v1/products/{id}", h.handleGetProduct)
	m.HandleFunc("PATCH /api/v1/products/{id}", h.handleUpdateProduct)
	m.HandleFunc("DELETE /api/v1/products/{id}", h.handleDeleteProduct)
	m.HandleFunc("POST /api/v1/products/{id}/copy", h.handleCopyProduct)
	m.HandleFunc("POST /api/v1/products/{id}/merge", h.handleMergeProducts)
	m.HandleFunc("GET /api/v1/products/{id}/barcodes", h.handleListProductBarcodes)
	m.HandleFunc("POST /api/v1/products/{id}/barcodes", h.handleCreateProductBarcode)
	m.HandleFunc("DELETE /api/v1/barcodes/{id}", h.handleDeleteBarcode)

	// Stock Engine
	m.HandleFunc("GET /api/v1/stock/overview", h.handleStockOverview)
	m.HandleFunc("GET /api/v1/stock/volatile", h.handleStockVolatile)
	m.HandleFunc("GET /api/v1/stock/analytics", h.handleStockAnalytics)
	m.HandleFunc("GET /api/v1/stock/products/{id}", h.handleStockProductDetails)
	m.HandleFunc("GET /api/v1/stock/products/{id}/lots", h.handleStockProductLots)
	m.HandleFunc("GET /api/v1/stock/products/{id}/price-history", h.handleStockPriceHistory)
	m.HandleFunc("POST /api/v1/stock/products/{id}/purchase", h.handleStockPurchase)
	m.HandleFunc("POST /api/v1/stock/products/{id}/consume", h.handleStockConsume)
	m.HandleFunc("POST /api/v1/stock/products/{id}/open", h.handleStockOpen)
	m.HandleFunc("POST /api/v1/stock/products/{id}/transfer", h.handleStockTransfer)
	m.HandleFunc("POST /api/v1/stock/products/{id}/inventory", h.handleStockInventory)
	m.HandleFunc("GET /api/v1/stock/lots/{lotId}", h.handleGetLot)
	m.HandleFunc("PATCH /api/v1/stock/lots/{lotId}", h.handleEditLot)
	m.HandleFunc("POST /api/v1/stock/compact", h.handleCompactLots)
	m.HandleFunc("GET /api/v1/stock/ledger", h.handleListLedger)
	m.HandleFunc("POST /api/v1/stock/transactions/{txId}/undo", h.handleUndoTransaction)
	m.HandleFunc("POST /api/v1/stock/ledger/{entryId}/undo", h.handleUndoLedgerEntry)

	// Barcodes, Labels & Media
	m.HandleFunc("GET /api/v1/barcodes/resolve/{code}", h.handleResolveBarcode)
	m.HandleFunc("GET /api/v1/barcodes/lookup/{code}", h.handleLookupBarcode)
	m.HandleFunc("GET /api/v1/labels/grocycode/{type}/{id}", h.handleGrocycodeSVG)
	m.HandleFunc("PUT /api/v1/media/{bucket}/{filename}", h.handlePutMedia)
	m.HandleFunc("GET /api/v1/media/{bucket}/{filename}", h.handleGetMedia)
	m.HandleFunc("DELETE /api/v1/media/{bucket}/{filename}", h.handleDeleteMedia)

	// Shopping Lists
	m.HandleFunc("GET /api/v1/shopping-lists", h.handleListShoppingLists)
	m.HandleFunc("POST /api/v1/shopping-lists", h.handleCreateShoppingList)
	m.HandleFunc("PATCH /api/v1/shopping-lists/{id}", h.handleUpdateShoppingList)
	m.HandleFunc("DELETE /api/v1/shopping-lists/{id}", h.handleDeleteShoppingList)
	m.HandleFunc("GET /api/v1/shopping-lists/{id}/items", h.handleListShoppingItems)
	m.HandleFunc("POST /api/v1/shopping-lists/{id}/items", h.handleAddShoppingItem)
	m.HandleFunc("PATCH /api/v1/shopping-lists/{id}/items/{itemId}", h.handleUpdateShoppingItem)
	m.HandleFunc("DELETE /api/v1/shopping-lists/{id}/items/{itemId}", h.handleDeleteShoppingItem)
	m.HandleFunc("POST /api/v1/shopping-lists/{id}/add-missing", h.handleShoppingAddMissing)
	m.HandleFunc("POST /api/v1/shopping-lists/{id}/add-volatile", h.handleShoppingAddVolatile)
	m.HandleFunc("POST /api/v1/shopping-lists/{id}/clear", h.handleShoppingClear)
	m.HandleFunc("POST /api/v1/shopping-lists/{id}/purchase-checked", h.handleShoppingPurchaseChecked)

	// Recipes
	m.HandleFunc("GET /api/v1/recipes", h.handleListRecipes)
	m.HandleFunc("POST /api/v1/recipes", h.handleCreateRecipe)
	m.HandleFunc("GET /api/v1/recipes/fulfillment", h.handleRecipesFulfillment)
	m.HandleFunc("GET /api/v1/recipes/{id}", h.handleGetRecipe)
	m.HandleFunc("PATCH /api/v1/recipes/{id}", h.handleUpdateRecipe)
	m.HandleFunc("DELETE /api/v1/recipes/{id}", h.handleDeleteRecipe)
	m.HandleFunc("POST /api/v1/recipes/{id}/copy", h.handleCopyRecipe)
	m.HandleFunc("POST /api/v1/recipes/{id}/ingredients", h.handleAddRecipeIngredient)
	m.HandleFunc("PATCH /api/v1/recipes/{id}/ingredients/{ingId}", h.handleUpdateRecipeIngredient)
	m.HandleFunc("DELETE /api/v1/recipes/{id}/ingredients/{ingId}", h.handleDeleteRecipeIngredient)
	m.HandleFunc("POST /api/v1/recipes/{id}/nestings", h.handleAddRecipeNesting)
	m.HandleFunc("DELETE /api/v1/recipes/{id}/nestings/{nestingId}", h.handleDeleteRecipeNesting)
	m.HandleFunc("GET /api/v1/recipes/{id}/fulfillment", h.handleRecipeFulfillment)
	m.HandleFunc("POST /api/v1/recipes/{id}/cook", h.handleCookRecipe)
	m.HandleFunc("POST /api/v1/recipes/{id}/add-missing-to-shopping-list", h.handleRecipeAddMissing)

	// Meal Plan & Calendar
	m.HandleFunc("GET /api/v1/meal-plan/sections", h.handleListMealPlanSections)
	m.HandleFunc("POST /api/v1/meal-plan/sections", h.handleCreateMealPlanSection)
	m.HandleFunc("PATCH /api/v1/meal-plan/sections/{id}", h.handleUpdateMealPlanSection)
	m.HandleFunc("DELETE /api/v1/meal-plan/sections/{id}", h.handleDeleteMealPlanSection)
	m.HandleFunc("GET /api/v1/meal-plan", h.handleGetMealPlan)
	m.HandleFunc("POST /api/v1/meal-plan/entries", h.handleCreateMealPlanEntry)
	m.HandleFunc("PATCH /api/v1/meal-plan/entries/{id}", h.handleUpdateMealPlanEntry)
	m.HandleFunc("DELETE /api/v1/meal-plan/entries/{id}", h.handleDeleteMealPlanEntry)
	m.HandleFunc("POST /api/v1/meal-plan/entries/{id}/cook", h.handleCookMealPlanEntry)
	m.HandleFunc("POST /api/v1/meal-plan/add-missing-to-shopping-list", h.handleMealPlanAddMissing)
	m.HandleFunc("GET /api/v1/calendar", h.handleGetCalendar)
	m.HandleFunc("GET /api/v1/calendar/ical", h.handleGetCalendarICal)
}

func (h *Handler) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(openAPISpec)
}

func (h *Handler) handleDocsHTML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(apiDocsHTML))
}

const apiDocsHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>Armarito API Reference</title>
<style>
  :root { color-scheme: light dark; font-family: system-ui, -apple-system, sans-serif; }
  body { max-width: 960px; margin: 2rem auto; padding: 0 1.25rem; line-height: 1.5; background: light-dark(#faf9f6, #141413); color: light-dark(#1c1917, #f5f5f4); }
  header { display: flex; justify-content: space-between; align-items: baseline; border-bottom: 1px solid light-dark(#e7e5e4, #292524); padding-bottom: 1rem; margin-bottom: 1.5rem; }
  .endpoint { border: 1px solid light-dark(#e7e5e4, #292524); border-radius: 10px; padding: .75rem 1rem; margin-bottom: .75rem; background: light-dark(#fff, #1c1917); }
  .method { display: inline-block; font-family: ui-monospace, monospace; font-weight: 700; font-size: .8rem; padding: .15rem .5rem; border-radius: 6px; margin-right: .5rem; }
  .GET { background: light-dark(#dcfce7, #14532d); color: light-dark(#166534, #bbf7d0); }
  .POST { background: light-dark(#dbeafe, #1e3a8a); color: light-dark(#1e40af, #bfdbfe); }
  .PATCH, .PUT { background: light-dark(#fef3c7, #78350f); color: light-dark(#92400e, #fde68a); }
  .DELETE { background: light-dark(#fee2e2, #7f1d1d); color: light-dark(#991b1b, #fecaca); }
  code { font-family: ui-monospace, monospace; font-size: .9rem; }
  input[type="search"] { width: 100%; padding: .6rem .9rem; border-radius: 8px; border: 1px solid light-dark(#d6d3d1, #44403c); margin-bottom: 1rem; font-size: .95rem; }
  .summary { color: light-dark(#57534e, #a8a29e); font-size: .9rem; margin-top: .25rem; }
</style>
</head>
<body>
<header>
  <div><h1>Armarito API</h1><p>Manage your pantry, recipes, shopping lists, and meal plan from other apps · AI assistant endpoint at <code>/mcp</code></p></div>
  <a href="./openapi.json">Download specification</a>
</header>
<input id="filter" type="search" placeholder="Search endpoints (e.g. stock, recipe, shopping, barcode)...">
<main id="list">Loading API reference...</main>
<script type="module">
  const spec = await fetch('./openapi.json').then(r => r.json());
  const list = document.getElementById('list');
  const filter = document.getElementById('filter');
  const entries = [];
  for (const [path, ops] of Object.entries(spec.paths || {})) {
    for (const [method, meta] of Object.entries(ops)) {
      entries.push({ method: method.toUpperCase(), path, summary: meta.summary || '', tag: (meta.tags || ['General'])[0] });
    }
  }
  const render = (q = '') => {
    const ql = q.toLowerCase();
    list.innerHTML = entries
      .filter(e => !ql || e.path.toLowerCase().includes(ql) || e.summary.toLowerCase().includes(ql) || e.tag.toLowerCase().includes(ql))
      .map(e => '<div class="endpoint"><span class="method ' + e.method + '">' + e.method + '</span><code>' + e.path + '</code><div class="summary">' + e.tag + ' — ' + e.summary + '</div></div>')
      .join('');
  };
  render();
  filter.addEventListener('input', () => render(filter.value));
</script>
</body>
</html>`
