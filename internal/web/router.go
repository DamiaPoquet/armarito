package web

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/DamiaPoquet/armarito/internal/api"
	"github.com/DamiaPoquet/armarito/internal/app"
	"github.com/DamiaPoquet/armarito/internal/config"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/i18n"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static/*
var staticFS embed.FS

// Handler serves Armarito's web pages and embedded stylesheets/scripts.
type Handler struct {
	app       *app.App
	mux       *http.ServeMux
	templates map[string]*template.Template
}

type stockStatus struct {
	Lang string
	Item domain.StockOverviewItem
}

var funcMap = template.FuncMap{
	"mealSection":    mealSection,
	"eventTitle":     eventTitle,
	"eventArt":       eventArt,
	"fmtMoney":       fmtMoney,
	"moneyNumber":    moneyNumber,
	"currencyPrefix": currencyPrefix,
	"currencySuffix": currencySuffix,
	"fmtUnitCost":    fmtUnitCost,
	"lotStatus":      lotStatus,
	"recipeSteps":    recipeSteps,
	"ledgerTime":     ledgerTime,
	"txSign":         txSign,
	"txTone":         txTone,
	"stockUnit":      stockUnitLabel,
	"status": func(lang string, item domain.StockOverviewItem) stockStatus {
		return stockStatus{lang, item}
	},
	"foodArt":      foodArt,
	"dishArt":      dishArt,
	"locationIcon": locationIcon,
	"shortDate":    shortDate,
	"compactDate":  shortDateCompact,
	"today":        plaindate.Today,
	"absFloat":     math.Abs,
	"initial": func(name string) string {
		for _, c := range strings.TrimSpace(name) {
			return strings.ToUpper(string(c))
		}
		return "A"
	},
	"matches": func(product domain.Product, query string) bool {
		query = strings.ToLower(strings.TrimSpace(query))
		return query == "" || strings.Contains(strings.ToLower(product.Name), query) || strings.Contains(strings.ToLower(product.Description), query)
	},
	"derefInt": func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	},
	"derefInt64": func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	},
	"servingUnit": func(lang string, amount float64) string {
		if amount == 1 {
			return i18n.T(lang, "recipes.serving")
		}
		return i18n.T(lang, "recipes.servings_word")
	},
	"fmtNum": func(f float64) string {
		if math.Abs(f-math.Round(f)) < 1e-6 {
			return strconv.FormatInt(int64(math.Round(f)), 10)
		}
		s := fmt.Sprintf("%.4f", f)
		s = strings.TrimRight(s, "0")
		return strings.TrimRight(s, ".")
	},
	"path": func(base, p string) string {
		base = strings.TrimRight(base, "/")
		if base == "" {
			return p
		}
		if p == "/" {
			return base + "/"
		}
		if strings.HasPrefix(p, "/") {
			return base + p
		}
		return base + "/" + p
	},
	"t": func(lang, key string, args ...any) string {
		return i18n.T(lang, key, args...)
	},
	"weekday": func(lang string, wd time.Weekday) string {
		return i18n.Weekday(lang, wd)
	},
	"txType": func(lang string, tx domain.TransactionType) string {
		return i18n.TxType(lang, string(tx))
	},
}

func NewHandler(a *app.App) (*Handler, error) {
	pages := []string{
		"stock_overview.html",
		"product_detail.html",
		"scan.html",
		"shopping.html",
		"recipes.html",
		"recipe_cook.html",
		"meal_plan.html",
		"calendar.html",
		"analytics.html",
		"catalog.html",
		"settings.html",
		"auth.html",
	}

	tmpls := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		t, err := template.New(page).Funcs(funcMap).ParseFS(templatesFS, "templates/layout.html", "templates/icons.html", "templates/"+page)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", page, err)
		}
		tmpls[page] = t
	}

	h := &Handler{
		app:       a,
		mux:       http.NewServeMux(),
		templates: tmpls,
	}
	h.registerRoutes()
	return h, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) registerRoutes() {
	subStatic, _ := fs.Sub(staticFS, "static")
	fileSrv := http.FileServer(http.FS(subStatic))
	h.mux.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "sw.js" {
			w.Header().Set("Service-Worker-Allowed", "/")
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			if strings.HasPrefix(r.URL.Path, "js/") || strings.HasPrefix(r.URL.Path, "css/") {
				w.Header().Set("Cache-Control", "no-cache")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=86400")
			}
		}
		fileSrv.ServeHTTP(w, r)
	})))

	h.mux.HandleFunc("GET /login", h.handleAuthPage)
	h.mux.HandleFunc("GET /setup", h.handleAuthPage)

	h.mux.HandleFunc("GET /{$}", h.withWebAuth(h.handleStockOverview))
	h.mux.HandleFunc("GET /pantry/rows", h.withWebAuth(h.handleStockOverview))
	h.mux.HandleFunc("GET /products/{id}", h.withWebAuth(h.handleProductDetail))
	h.mux.HandleFunc("GET /scan", h.withWebAuth(h.handleScan))
	h.mux.HandleFunc("GET /shopping", h.withWebAuth(h.handleShopping))
	h.mux.HandleFunc("GET /shopping/{id}", h.withWebAuth(h.handleShopping))
	h.mux.HandleFunc("GET /recipes", h.withWebAuth(h.handleRecipes))
	h.mux.HandleFunc("GET /recipes/{id}", h.withWebAuth(h.handleRecipeCook))
	h.mux.HandleFunc("GET /recipes/{id}/cook", h.withWebAuth(h.handleRecipeCook))
	h.mux.HandleFunc("GET /meal-plan", h.withWebAuth(h.handleMealPlan))
	h.mux.HandleFunc("GET /calendar", h.withWebAuth(h.handleCalendar))
	h.mux.HandleFunc("GET /analytics", h.withWebAuth(h.handleAnalytics))
	h.mux.HandleFunc("GET /catalog", h.withWebAuth(h.handleCatalog))
	h.mux.HandleFunc("GET /settings", h.withWebAuth(h.handleSettings))
}

func (h *Handler) withWebAuth(next func(http.ResponseWriter, *http.Request, api.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := api.AuthenticateRequest(h.app, r, "")
		if err != nil {
			base := api.BasePathFromContext(r.Context())
			has, _ := h.app.Auth.HasUsers(r.Context())
			if !has {
				http.Redirect(w, r, base+"/setup", http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, base+"/login", http.StatusSeeOther)
			return
		}
		next(w, r, p)
	}
}

type baseData struct {
	Title             string
	Nav               string
	Lang              string
	LanguagePref      string
	ClientI18nJSON    template.JS
	BasePath          string
	IsIngress         bool
	User              domain.User
	AuthDisabled      bool
	Standalone        bool
	ShopMode          bool
	LoadOfflineShop   bool
	Currency          string
	EnergyUnit        string
	ShoppingOpenCount int
	ShoppingLists     []domain.ShoppingList
}

func (h *Handler) resolveLanguage(r *http.Request) (lang, pref string) {
	pref = strings.ToLower(strings.TrimSpace(h.app.Auth.GetSetting(r.Context(), "language", h.app.Config.Language)))
	if pref != i18n.EN && pref != i18n.ES {
		pref = "auto"
	}
	return i18n.Resolve(pref, r.Header.Get("Accept-Language")), pref
}

func (h *Handler) langOnly(r *http.Request) string {
	lang, _ := h.resolveLanguage(r)
	return lang
}

func encodeClientI18n(lang string) template.JS {
	b, err := json.Marshal(i18n.ClientStrings(lang))
	if err != nil {
		return template.JS("{}")
	}
	// Prevent embedded "</script>" sequences inside a JSON script tag.
	safe := strings.ReplaceAll(string(b), "</", `<\/`)
	// #nosec G203 -- JSON-marshaled static translation strings with </ escaped
	return template.JS(safe)
}

func (h *Handler) base(r *http.Request, p api.Principal, title, nav string) baseData {
	isIngress := api.IsIngressRequest(r.Context())
	lang, pref := h.resolveLanguage(r)
	openShop := 0
	lists, err := h.app.Shopping.ListShoppingLists(r.Context())
	if err == nil {
		for _, l := range lists {
			if l.ItemCount > l.DoneCount {
				openShop += l.ItemCount - l.DoneCount
			}
		}
	}
	return baseData{
		Title:             title,
		Nav:               nav,
		Lang:              lang,
		LanguagePref:      pref,
		ClientI18nJSON:    encodeClientI18n(lang),
		BasePath:          api.BasePathFromContext(r.Context()),
		IsIngress:         isIngress,
		User:              p.User,
		AuthDisabled:      h.app.Config.AuthMode == config.AuthDisabled || isIngress,
		Currency:          h.app.Auth.GetSetting(r.Context(), "currency", h.app.Config.Currency),
		EnergyUnit:        h.app.Auth.GetSetting(r.Context(), "energy_unit", h.app.Config.EnergyUnit),
		ShoppingOpenCount: openShop,
		ShoppingLists:     lists,
	}
}

func (h *Handler) render(w http.ResponseWriter, page string, data any) {
	h.renderPart(w, page, "layout", data)
}

func (h *Handler) renderPart(w http.ResponseWriter, page, name string, data any) {
	t, ok := h.templates[page]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, "render error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (h *Handler) handleAuthPage(w http.ResponseWriter, r *http.Request) {
	base := api.BasePathFromContext(r.Context())
	lang, pref := h.resolveLanguage(r)
	has, _ := h.app.Auth.HasUsers(r.Context())
	isSetup := !has || r.URL.Path == "/setup"
	if has && r.URL.Path == "/setup" {
		http.Redirect(w, r, base+"/login", http.StatusSeeOther)
		return
	}
	title := i18n.T(lang, "title.signin")
	if isSetup {
		title = i18n.T(lang, "title.setup")
	}
	data := struct {
		baseData
		IsSetup bool
	}{
		baseData: baseData{
			Title:          title,
			Lang:           lang,
			LanguagePref:   pref,
			ClientI18nJSON: encodeClientI18n(lang),
			BasePath:       base,
			IsIngress:      api.IsIngressRequest(r.Context()),
			Standalone:     true,
		},
		IsSetup: isSetup,
	}
	h.render(w, "auth.html", data)
}

func (h *Handler) handleStockOverview(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	locID := api.QueryInt64Ptr(r, "location_id")
	grpID := api.QueryInt64Ptr(r, "product_group_id")
	q := r.URL.Query().Get("q")

	dueDays := h.app.Auth.GetSettingInt(ctx, "stock_due_soon_days", h.app.Config.DefaultDueSoonDays)
	overview, err := h.app.Stock.GetOverview(ctx, stock.OverviewFilter{
		LocationID:     locID,
		ProductGroupID: grpID,
		DueSoonDays:    dueDays,
	})
	if err != nil {
		http.Error(w, i18n.T(h.langOnly(r), "stock.unavailable"), http.StatusInternalServerError)
		return
	}
	// Use where the batches actually are, including any moved to a second location.
	for i, item := range overview {
		if len(item.ActualLocations) > 0 {
			overview[i].LocationName = strings.Join(item.ActualLocations, ", ")
		}
	}
	locs, _ := h.app.Catalog.ListLocations(ctx, false)
	units, _ := h.app.Catalog.ListQuantityUnits(ctx, true)
	unitNames := make(map[int64]domain.QuantityUnit, len(units))
	for _, u := range units {
		unitNames[u.ID] = u
	}
	var fl, fg int64
	if locID != nil {
		fl = *locID

	}
	if grpID != nil {
		fg = *grpID
	}

	quick := make(map[int64]useOption, len(overview))
	for _, item := range overview {
		prod := item.Product
		factor, _ := h.app.Graph.Factor(prod.ID, prod.QUIDConsume, prod.QUIDStock)
		quick[prod.ID] = useFor(item, factor, unitNames[prod.QUIDConsume])
	}
	type stockRows struct {
		Lang, BasePath, Query string
		Overview              []domain.StockOverviewItem
		UnitNames             map[int64]domain.QuantityUnit
		Quick                 map[int64]useOption
		FilterLoc             int64
	}
	lang := h.langOnly(r)
	rows := stockRows{lang, api.BasePathFromContext(ctx), q, overview, unitNames, quick, fl}
	if r.URL.Path == "/pantry/rows" {
		w.Header().Set("Cache-Control", "no-store")
		h.renderPart(w, "stock_overview.html", "stock-rows", rows)
		return
	}

	groups, _ := h.app.Catalog.ListProductGroups(ctx, false)
	prods, _ := h.app.Catalog.ListProducts(ctx, false)
	h.render(w, "stock_overview.html", struct {
		baseData
		Rows        stockRows
		Summary     summaryCounts
		DueSoonDays int
		Locations   []domain.Location
		Groups      []domain.ProductGroup
		Products    []domain.Product
		FilterGroup int64
	}{
		baseData:    h.base(r, p, i18n.T(lang, "title.pantry"), "stock"),
		Rows:        rows,
		Summary:     summarize(overview),
		DueSoonDays: dueDays,
		Locations:   locs,
		Groups:      groups,
		Products:    prods,
		FilterGroup: fg,
	})
}

func (h *Handler) handleProductDetail(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	id, err := api.PathInt64(r, "id")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	det, err := h.app.Stock.GetProductDetails(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	locs, _ := h.app.Catalog.ListLocations(ctx, false)
	groups, _ := h.app.Catalog.ListProductGroups(ctx, true)
	groupName := ""
	if det.Product.ProductGroupID != nil {
		for _, g := range groups {
			if g.ID == *det.Product.ProductGroupID {
				groupName = g.Name
				break
			}
		}
	}
	dueDays := h.app.Auth.GetSettingInt(ctx, "stock_due_soon_days", h.app.Config.DefaultDueSoonDays)
	factor, _ := h.app.Graph.Factor(id, det.Product.QUIDConsume, det.Product.QUIDStock)
	use := useFor(domain.StockOverviewItem{Product: det.Product, AmountAggregated: det.StockAmountAggregated}, factor, det.ConsumeUnit)

	// Find recipes using this product (directly or via sub-recipes) so the detail page connects naturally to cooking.
	usedIn, _ := h.app.Recipes.RecipesUsingProduct(ctx, id)
	related := make([]recipeCard, 0, len(usedIn))
	for _, recipe := range usedIn {
		related = append(related, makeRecipeCard(recipe))
	}
	pid := id
	activity, _, _ := h.app.Stock.ListLedger(ctx, stock.LedgerFilter{ProductID: &pid, Limit: 8, IncludeUndone: true})

	h.render(w, "product_detail.html", struct {
		baseData
		StockedAt        string
		Available, Usual float64
		Details          domain.ProductDetails
		Locations        []domain.Location
		GroupName        string
		DueSoonDays      int
		UsedInRecipes    []recipeCard
		Activity         []domain.StockLedgerEntry
	}{
		StockedAt:     lotLocations(det),
		Available:     use.Available,
		Usual:         use.Amount,
		baseData:      h.base(r, p, det.Product.Name, "stock"),
		Details:       det,
		Locations:     locs,
		GroupName:     groupName,
		DueSoonDays:   dueDays,
		UsedInRecipes: related,
		Activity:      activity,
	})
}

func (h *Handler) handleScan(w http.ResponseWriter, r *http.Request, p api.Principal) {
	h.render(w, "scan.html", h.base(r, p, i18n.T(h.langOnly(r), "title.scan"), "scan"))
}

func (h *Handler) handleShopping(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	listID := int64(1)
	if raw := r.PathValue("id"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			listID = parsed
		}
	}
	bd := h.base(r, p, "", "shopping")
	lists := bd.ShoppingLists
	activeList, err := h.app.Shopping.GetShoppingList(ctx, listID)
	if err != nil && len(lists) > 0 {
		activeList = lists[0]
		listID = activeList.ID
	}
	items, _ := h.app.Shopping.ListItems(ctx, listID)
	prods, _ := h.app.Catalog.ListProducts(ctx, false)

	bd.Title = activeList.Name
	bd.ShopMode = r.URL.Query().Get("mode") == "shop"
	bd.LoadOfflineShop = true
	units, _ := h.app.Catalog.ListQuantityUnits(ctx, true)
	shopUnits := make(map[int64]string, len(units))
	for _, unit := range units {
		shopUnits[unit.ID] = unit.Name
	}

	h.render(w, "shopping.html", struct {
		baseData
		ShopUnits  map[int64]string
		ActiveList domain.ShoppingList
		Items      []domain.ShoppingListItem
		ItemGroups []shopDisplayGroup
		Products   []domain.Product
	}{
		ShopUnits:  shopUnits,
		baseData:   bd,
		ActiveList: activeList,
		Items:      items,
		ItemGroups: groupShoppingItems(bd.Lang, items),
		Products:   prods,
	})
}

func (h *Handler) handleRecipes(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	fuls, _ := h.app.Recipes.RecipeCards(ctx)
	cards := make([]recipeCard, 0, len(fuls))
	prods, _ := h.app.Catalog.ListProducts(ctx, false)
	var readyCount, soonCount int
	for _, f := range fuls {
		card := makeRecipeCard(f)
		cards = append(cards, card)
		if f.NeedFulfilled && card.Past == "" && len(f.Ingredients) != 0 {
			readyCount++
		}
		if card.Soon != "" {
			soonCount++
		}
	}
	// Keep the kitchen's expiry order within each group, and put dishes
	// with a past-date warning after the alternatives.
	sort.SliceStable(cards, func(i, j int) bool {
		return cards[i].Past == "" && cards[j].Past != ""
	})
	h.render(w, "recipes.html", struct {
		baseData
		Fulfillments []recipeCard
		Products     []domain.Product
		ReadyCount   int
		SoonCount    int
	}{
		baseData:     h.base(r, p, i18n.T(h.langOnly(r), "title.recipes"), "recipes"),
		Fulfillments: cards,
		Products:     prods,
		ReadyCount:   readyCount,
		SoonCount:    soonCount,
	})
}

func (h *Handler) handleRecipeCook(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	id, err := api.PathInt64(r, "id")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var planned *domain.MealPlanEntry
	var planFrom string
	servings := api.QueryFloat64Ptr(r, "servings")
	if r.URL.Query().Has("entry") {
		entryID := api.QueryInt64Ptr(r, "entry")
		if entryID == nil {
			http.NotFound(w, r)
			return
		}
		entry, err := h.app.MealPlan.GetEntry(ctx, *entryID)
		if err != nil || entry.RecipeID == nil || *entry.RecipeID != id {
			http.NotFound(w, r)
			return
		}
		planned = &entry
		servings = entry.RecipeServings
		planFrom = entry.Day.String()
		if from, err := plaindate.Parse(r.URL.Query().Get("from")); err == nil && !entry.Day.Before(from) && entry.Day.Before(from.AddDays(7)) {
			planFrom = from.String()
		}
	}
	det, err := h.app.Recipes.GetDetails(ctx, id, servings)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	prods, _ := h.app.Catalog.ListProducts(ctx, false)
	units, _ := h.app.Catalog.ListQuantityUnits(ctx, false)
	sections, _ := h.app.MealPlan.ListSections(ctx)
	h.render(w, "recipe_cook.html", struct {
		baseData
		Past     string
		Planned  *domain.MealPlanEntry
		PlanFrom string
		Details  domain.RecipeDetails
		Products []domain.Product
		Units    []domain.QuantityUnit
		Sections []domain.MealPlanSection
	}{
		baseData: h.base(r, p, det.Recipe.Name, "recipes"),
		Planned:  planned,
		PlanFrom: planFrom,
		Past:     makeRecipeCard(det.Fulfillment).Past,
		Details:  det,
		Products: prods,
		Units:    units,
		Sections: sections,
	})
}

func (h *Handler) handleMealPlan(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	start := r.URL.Query().Get("from")
	if start == "" {
		start = r.URL.Query().Get("week")
	}
	from, err := plaindate.Parse(start)
	if err != nil || from.IsZero() {
		from = plaindate.Today()
	}
	to := from.AddDays(6)
	sum, _ := h.app.MealPlan.GetRangeSummary(ctx, from, to)
	recs, _ := h.app.Recipes.List(ctx)
	prods, _ := h.app.Catalog.ListProducts(ctx, false)
	units, _ := h.app.Catalog.ListQuantityUnits(ctx, true)
	unitNames := make(map[int64]string, len(units))
	for _, u := range units {
		unitNames[u.ID] = u.Name
	}
	productUnits := make(map[int64]int64, len(prods))
	for _, prod := range prods {
		productUnits[prod.ID] = prod.QUIDStock
	}

	h.render(w, "meal_plan.html", struct {
		baseData
		Needs        []domain.RecipeIngredientFulfillment
		Summary      domain.MealPlanRangeSummary
		UnitNames    map[int64]string
		ProductUnits map[int64]int64
		Recipes      []domain.Recipe
		Products     []domain.Product
		PrevWeek     string
		NextWeek     string
	}{
		baseData:     h.base(r, p, i18n.T(h.langOnly(r), "title.mealplan"), "mealplan"),
		Needs:        shoppingNeeds(sum.MissingIngredients),
		Summary:      sum,
		UnitNames:    unitNames,
		ProductUnits: productUnits,
		Recipes:      recs,
		Products:     prods,
		PrevWeek:     from.AddDays(-7).String(),
		NextWeek:     from.AddDays(7).String(),
	})
}

func (h *Handler) handleCalendar(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	today := plaindate.Today()
	evs, _ := h.app.Calendar.ListEvents(ctx, today.AddDays(-3), today.AddDays(30))
	tok, _ := h.app.Auth.EnsureCalendarToken(ctx)

	bd := h.base(r, p, i18n.T(h.langOnly(r), "title.calendar"), "calendar")
	groups, foodCount, mealCount := groupCalendarEvents(bd.Lang, evs, today)
	h.render(w, "calendar.html", struct {
		baseData
		Events    []domain.CalendarEvent
		DayGroups []calendarDayGroup
		FoodCount int
		MealCount int
		ICalPath  string
	}{
		baseData:  bd,
		Events:    evs,
		DayGroups: groups,
		FoodCount: foodCount,
		MealCount: mealCount,
		ICalPath:  bd.BasePath + "/api/v1/calendar/ical?token=" + tok,
	})
}

func (h *Handler) handleAnalytics(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	period := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("period")))
	switch period {
	case "30d", "90d", "365d", "all":
	default:
		period = "30d"
	}
	dueDays := h.app.Auth.GetSettingInt(ctx, "stock_due_soon_days", h.app.Config.DefaultDueSoonDays)
	stats, err := h.app.Stock.GetAnalytics(ctx, stock.AnalyticsFilter{
		Period:      period,
		DueSoonDays: dueDays,
	})
	if err != nil {
		http.Error(w, i18n.T(h.langOnly(r), "an.unavailable"), http.StatusInternalServerError)
		return
	}
	bd := h.base(r, p, i18n.T(h.langOnly(r), "title.analytics"), "analytics")
	view := buildAnalyticsPageView(bd.Lang, bd.Currency, stats)
	h.render(w, "analytics.html", struct {
		baseData
		Stats domain.KitchenAnalytics
		View  analyticsPageView
	}{
		baseData: bd,
		Stats:    stats,
		View:     view,
	})
}

func (h *Handler) handleCatalog(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	prods, _ := h.app.Catalog.ListProducts(ctx, true)
	locs, _ := h.app.Catalog.ListLocations(ctx, true)
	groups, _ := h.app.Catalog.ListProductGroups(ctx, true)
	units, _ := h.app.Catalog.ListQuantityUnits(ctx, true)
	convs, _ := h.app.Catalog.ListUnitConversions(ctx, nil)

	unitMap := make(map[int64]domain.QuantityUnit, len(units))
	for _, u := range units {
		unitMap[u.ID] = u
	}
	locMap := make(map[int64]string, len(locs))
	for _, l := range locs {
		locMap[l.ID] = l.Name
	}
	groupMap := make(map[int64]string, len(groups))
	for _, g := range groups {
		groupMap[g.ID] = g.Name
	}
	prodNames := make(map[int64]string, len(prods))
	for _, pr := range prods {
		prodNames[pr.ID] = pr.Name
	}

	newCalories := "0"
	if rawCal := strings.TrimSpace(r.URL.Query().Get("new_calories")); rawCal != "" {
		if cal, err := strconv.ParseFloat(rawCal, 64); err == nil && cal >= 0 && !math.IsNaN(cal) && !math.IsInf(cal, 0) {
			newCalories = strconv.FormatFloat(math.Round(cal*100)/100, 'f', -1, 64)
		}
	}

	h.render(w, "catalog.html", struct {
		baseData
		Products      []domain.Product
		Locations     []domain.Location
		Groups        []domain.ProductGroup
		Units         []domain.QuantityUnit
		Conversions   []domain.UnitConversion
		UnitMap       map[int64]domain.QuantityUnit
		LocationNames map[int64]string
		GroupNames    map[int64]string
		ProductNames  map[int64]string
		NewName       string
		NewBarcode    string
		NewCalories   string
	}{
		baseData:      h.base(r, p, i18n.T(h.langOnly(r), "title.catalog"), "catalog"),
		Products:      prods,
		Locations:     locs,
		Groups:        groups,
		Units:         units,
		Conversions:   convs,
		UnitMap:       unitMap,
		LocationNames: locMap,
		GroupNames:    groupMap,
		ProductNames:  prodNames,
		NewName:       strings.TrimSpace(r.URL.Query().Get("new_name")),
		NewBarcode:    strings.TrimSpace(r.URL.Query().Get("new_barcode")),
		NewCalories:   newCalories,
	})
}

func (h *Handler) handleSettings(w http.ResponseWriter, r *http.Request, p api.Principal) {
	ctx := r.Context()
	uid := p.User.ID
	if uid == 0 {
		uid = 1
	}
	keys, _ := h.app.Auth.ListAPIKeys(ctx, uid)
	ledger, _, _ := h.app.Stock.ListLedger(ctx, stock.LedgerFilter{Limit: 25, IncludeUndone: true})
	dueDays := h.app.Auth.GetSettingInt(ctx, "stock_due_soon_days", h.app.Config.DefaultDueSoonDays)

	prods, _ := h.app.Catalog.ListProducts(ctx, true)
	units, _ := h.app.Catalog.ListQuantityUnits(ctx, true)
	unitMap := make(map[int64]domain.QuantityUnit, len(units))
	for _, u := range units {
		unitMap[u.ID] = u
	}
	prodUnits := make(map[int64]domain.QuantityUnit, len(prods))
	for _, pr := range prods {
		prodUnits[pr.ID] = unitMap[pr.QUIDStock]
	}

	h.render(w, "settings.html", struct {
		baseData
		APIKeys      []domain.APIKey
		Ledger       []domain.StockLedgerEntry
		ProductUnits map[int64]domain.QuantityUnit
		DueSoonDays  int
	}{
		baseData:     h.base(r, p, i18n.T(h.langOnly(r), "title.settings"), "settings"),
		APIKeys:      keys,
		Ledger:       ledger,
		ProductUnits: prodUnits,
		DueSoonDays:  dueDays,
	})
}
