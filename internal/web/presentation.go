package web

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/i18n"
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

// Artwork is a decorative fallback. Uploaded photos take precedence in templates.
// Match whole words so that e.g. "eggplant" doesn't acquire a carton of eggs.
var pantryArt = map[string]string{
	"milk": "milk", "leche": "milk", "egg": "eggs", "eggs": "eggs", "huevo": "eggs", "huevos": "eggs",
	"spinach": "spinach", "espinaca": "spinach", "espinacas": "spinach",
	"yogurt": "yogurt", "yoghurt": "yogurt", "yogur": "yogurt",
	"garlic": "garlic", "ajo": "garlic", "ajos": "garlic", "chicken": "chicken", "pollo": "chicken",
	"oat": "oats", "oats": "oats", "avena": "oats", "spaghetti": "pasta", "espaguetis": "pasta", "pasta": "pasta",
	"oil": "oil", "aceite": "oil", "tomato": "tomatoes", "tomatoes": "tomatoes", "tomate": "tomatoes", "tomates": "tomatoes",
	"marinara": "sauce", "sauce": "sauce", "salsa": "sauce",
	"bread": "bread", "pan": "bread", "cheese": "cheese", "queso": "cheese",
	"apple": "apple", "apples": "apple", "manzana": "apple", "manzanas": "apple",
	"banana": "banana", "bananas": "banana", "plátano": "banana", "plátanos": "banana",
	"onion": "onion", "onions": "onion", "cebolla": "onion", "cebollas": "onion",
	"avocado": "avocado", "aguacate": "avocado", "potato": "potatoes", "potatoes": "potatoes", "patata": "potatoes", "patatas": "potatoes",
	"rice": "rice", "arroz": "rice", "butter": "butter", "mantequilla": "butter",
	"carrot": "carrots", "carrots": "carrots", "zanahoria": "carrots", "zanahorias": "carrots",
	"broccoli": "broccoli", "brócoli": "broccoli",
}

func foodArt(name string) string {
	for _, word := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if art, ok := pantryArt[word]; ok {
			return art
		}
	}
	return "bag"
}

func dishArt(name string) string {
	name = strings.ToLower(name)
	switch {
	case strings.Contains(name, "spaghetti"), strings.Contains(name, "pasta"), strings.Contains(name, "espagueti"):
		return "spaghetti"
	case strings.Contains(name, "porridge"), strings.Contains(name, "oats"), strings.Contains(name, "avena"):
		return "porridge"
	case strings.Contains(name, "shakshuka"):
		return "skillet"
	case strings.Contains(name, "marinara"), strings.Contains(name, "sopa"), strings.Contains(name, "soup"):
		return "bowl"
	default:
		return "pot"
	}
}

func locationIcon(name string) string {
	switch strings.ToLower(name) {
	case "fridge", "refrigerator", "nevera", "frigorífico":
		return "fridge"
	case "chest freezer", "freezer", "congelador":
		return "snow"
	case "pantry", "despensa":
		return "pantry"
	default:
		return "pin"
	}
}

// Format calendar dates without converting them to a client time zone.
func shortDate(lang string, date plaindate.PlainDate) string {
	if date.IsZero() {
		return "—"
	}
	if lang == i18n.ES {
		months := [...]string{"", "ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}
		return fmt.Sprintf("%d %s %d", date.Day(), months[date.Month()], date.Year())
	}
	return fmt.Sprintf("%s %d, %d", date.Month().String()[:3], date.Day(), date.Year())
}

func shortDateCompact(lang string, date plaindate.PlainDate) string {
	if date.IsZero() {
		return "—"
	}
	if lang == i18n.ES {
		months := [...]string{"", "ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}
		return fmt.Sprintf("%d %s", date.Day(), months[date.Month()])
	}
	return fmt.Sprintf("%s %d", date.Month().String()[:3], date.Day())
}

func stockUnitLabel(lang string, unit domain.QuantityUnit, amount float64) string {
	if lang == i18n.ES && shortUnit(unit, amount) == "" {
		if math.Abs(amount-1) < 1e-6 {
			return "ud."
		}
		return "uds."
	}
	return unit.FormatName(amount)
}

func currencySymbol(currency string) string {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "EUR":
		return "€"
	case "USD":
		return "$"
	case "GBP":
		return "£"
	default:
		return strings.TrimSpace(currency)
	}
}

func currencyPrefix(lang, currency string) string {
	sym := currencySymbol(currency)
	if lang != i18n.ES && (sym == "€" || sym == "$" || sym == "£") {
		return sym
	}
	return ""
}

func currencySuffix(lang, currency string) string {
	sym := currencySymbol(currency)
	if sym == "" {
		return ""
	}
	if lang != i18n.ES && (sym == "€" || sym == "$" || sym == "£") {
		return ""
	}
	return "\u00a0" + sym
}

// fmtMoney formats currency cleanly with non-breaking space so symbols never wrap onto an orphan line.
func fmtMoney(lang, currency string, m money.Micros) string {
	return currencyPrefix(lang, currency) + moneyNumber(lang, m) + currencySuffix(lang, currency)
}

func moneyNumber(lang string, m money.Micros) string {
	rounded := money.Micros(math.Round(float64(m)/10000.0) * 10000.0)
	dec := rounded.FormatDecimal(2)
	if lang == i18n.ES {
		dec = strings.ReplaceAll(dec, ".", ",")
	}
	return dec
}

type formattedUnitCost struct {
	Price string
	Per   string
}

// fmtUnitCost displays tiny per-gram or per-mL prices per 100 g / 100 mL so they read naturally.
func fmtUnitCost(lang, currency string, avgPerStock *money.Micros, factor float64, unit domain.QuantityUnit) formattedUnitCost {
	if avgPerStock == nil || *avgPerStock == 0 {
		return formattedUnitCost{Price: "—"}
	}
	if factor <= 0 {
		factor = 1
	}
	perUnit := avgPerStock.Multiply(factor)
	lower := strings.ToLower(strings.TrimSpace(unit.Name))
	if (lower == "g" || lower == "ml") && perUnit.Float64() < 0.10 {
		return formattedUnitCost{
			Price: fmtMoney(lang, currency, perUnit.Multiply(100)),
			Per:   "100\u00a0" + unit.Name,
		}
	}
	return formattedUnitCost{
		Price: fmtMoney(lang, currency, perUnit),
		Per:   stockUnitLabel(lang, unit, 1),
	}
}

type summaryCounts struct {
	Stocked, Soon, Past, Low int
}

func summarize(items []domain.StockOverviewItem) (counts summaryCounts) {
	for _, item := range items {
		if item.AmountAggregated > 0 {
			counts.Stocked++
		}
		if item.IsBelowMinStock {
			counts.Low++
		}
		switch item.Freshness {
		case domain.FreshnessDueSoon:
			counts.Soon++
		case domain.FreshnessExpired, domain.FreshnessOverdue:
			counts.Past++
		}
	}
	return
}

type useOption struct {
	Amount, Available float64
	Ask               bool
	Unit              string
}

// A shortcut must be meaningful in the consume unit. For a default single
// gram or millilitre ask how much was used. Keep expired items in the form.
func useFor(item domain.StockOverviewItem, factor float64, unit domain.QuantityUnit) (out useOption) {
	qty := item.Product.QuickConsumeAmount
	out.Unit = shortUnit(unit, qty)
	if factor <= 0 {
		return
	}
	out.Available = math.Floor(item.AmountAggregated/factor*1e4+1e-6) / 1e4
	switch strings.ToLower(unit.Name) {
	case "g", "ml", "gram", "milliliter", "gramo", "mililitro":
		out.Ask = qty == 1
	}
	if qty > 0 && !out.Ask && qty <= out.Available &&
		item.Freshness != domain.FreshnessExpired && item.Freshness != domain.FreshnessOverdue {
		out.Amount = qty
	}
	return
}

func shortUnit(unit domain.QuantityUnit, amount float64) string {
	switch strings.ToLower(unit.Name) {
	case "piece", "pieza", "unit", "unidad":
		return ""
	}
	return unit.FormatName(amount)
}

// Translate the built-in meal names while keeping custom labels intact.
func mealSection(lang, name string) string {
	if lang == i18n.ES {
		switch name {
		case "Breakfast":
			return "Desayuno"
		case "Lunch":
			return "Comida"
		case "Dinner":
			return "Cena"
		case "Snack":
			return "Merienda"
		}
	}
	return name
}

func eventTitle(lang string, event domain.CalendarEvent) string {
	title := event.Title
	if prefix, label, ok := strings.Cut(title, ": "); ok {
		if event.Category == "meal_plan" {
			return mealSection(lang, prefix) + " · " + label
		}
		if prefix == "Best before" || prefix == "Expires" {
			title = label
		}
	}
	if lang == i18n.ES {
		title = strings.ReplaceAll(title, " pieces)", " uds.)")
		title = strings.ReplaceAll(title, " piece)", " ud.)")
	}
	return title
}

func eventArt(event domain.CalendarEvent) string {
	title := event.Title
	if _, label, ok := strings.Cut(title, ": "); ok {
		title = label
	}
	if event.Category == "meal_plan" {
		if strings.HasPrefix(event.Link, "/recipes/") {
			return dishArt(title)
		}
		if strings.HasPrefix(event.Link, "/products/") {
			return foodArt(title)
		}
		return ""
	}
	return foodArt(title)
}

type lotFreshness struct {
	Tone  string
	Label string
}

func lotStatus(lang string, due *plaindate.PlainDate, dueType domain.DueType, dueSoonDays int, today plaindate.PlainDate) lotFreshness {
	if due == nil || due.IsZero() {
		return lotFreshness{}
	}
	days := today.DaysUntil(*due)
	if days < 0 {
		if dueType == domain.DueTypeExpiration {
			return lotFreshness{Tone: "over", Label: i18n.T(lang, "stock.freshness_expired")}
		}
		return lotFreshness{Tone: "over", Label: i18n.T(lang, "stock.freshness_overdue")}
	}
	if days <= dueSoonDays {
		switch days {
		case 0:
			return lotFreshness{Tone: "soon", Label: i18n.T(lang, "stock.today")}
		case 1:
			return lotFreshness{Tone: "soon", Label: i18n.T(lang, "stock.tomorrow")}
		default:
			return lotFreshness{Tone: "soon", Label: i18n.T(lang, "stock.freshness_due_in", days)}
		}
	}
	return lotFreshness{}
}

type shopDisplayGroup struct {
	Heading string
	IsDone  bool
	Items   []domain.ShoppingListItem
}

// groupShoppingItems organizes items by aisle when there are 2+ distinct aisles,
// and keeps checked items cleanly separated below remaining items.
func groupShoppingItems(lang string, items []domain.ShoppingListItem) []shopDisplayGroup {
	if len(items) == 0 {
		return nil
	}
	var active, done []domain.ShoppingListItem
	aisleSet := map[string]bool{}
	for _, it := range items {
		if it.Done {
			done = append(done, it)
			continue
		}
		active = append(active, it)
		aisleSet[it.GroupName] = true
	}
	showAisles := len(aisleSet) >= 2
	var groups []shopDisplayGroup
	if len(active) > 0 {
		if !showAisles {
			groups = append(groups, shopDisplayGroup{Items: active})
		} else {
			byName := map[string]int{}
			for _, it := range active {
				label := it.GroupName
				if label == "" {
					label = i18n.T(lang, "shop.aisle_other")
				}
				idx, exists := byName[label]
				if !exists {
					idx = len(groups)
					byName[label] = idx
					groups = append(groups, shopDisplayGroup{Heading: label})
				}
				groups[idx].Items = append(groups[idx].Items, it)
			}
		}
	}
	if len(done) > 0 {
		heading := ""
		if len(active) > 0 {
			heading = i18n.T(lang, "shop.checked_section")
		}
		groups = append(groups, shopDisplayGroup{Heading: heading, IsDone: true, Items: done})
	}
	return groups
}

type calendarDayGroup struct {
	Date    plaindate.PlainDate
	Heading string
	Sub     string
	IsPast  bool
	IsToday bool
	Events  []domain.CalendarEvent
}

func groupCalendarEvents(lang string, events []domain.CalendarEvent, today plaindate.PlainDate) ([]calendarDayGroup, int, int) {
	var groups []calendarDayGroup
	var foodCount, mealCount int
	byDate := map[string]int{}
	tomorrow := today.AddDays(1)
	for _, ev := range events {
		if ev.Category == "meal_plan" {
			mealCount++
		} else {
			foodCount++
		}
		key := ev.Date.String()
		idx, ok := byDate[key]
		if !ok {
			idx = len(groups)
			byDate[key] = idx
			g := calendarDayGroup{Date: ev.Date}
			switch {
			case ev.Date.Before(today):
				g.IsPast = true
				g.Heading = i18n.T(lang, "cal.past_due")
				g.Sub = shortDate(lang, ev.Date)
			case ev.Date == today:
				g.IsToday = true
				g.Heading = i18n.T(lang, "cal.today")
				g.Sub = i18n.Weekday(lang, ev.Date.Weekday()) + ", " + shortDateCompact(lang, ev.Date)
			case ev.Date == tomorrow:
				g.Heading = i18n.T(lang, "cal.tomorrow")
				g.Sub = i18n.Weekday(lang, ev.Date.Weekday()) + ", " + shortDateCompact(lang, ev.Date)
			default:
				g.Heading = i18n.Weekday(lang, ev.Date.Weekday())
				g.Sub = shortDate(lang, ev.Date)
			}
			groups = append(groups, g)
		}
		groups[idx].Events = append(groups[idx].Events, ev)
	}
	return groups, foodCount, mealCount
}

// recipeSteps splits multi-line recipe instructions into clean steps for an ordered list.
func recipeSteps(desc string) []string {
	raw := strings.Split(strings.ReplaceAll(desc, "\r\n", "\n"), "\n")
	var steps []string
	for _, line := range raw {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		// Strip leading "1. ", "2) ", "- ", "• " markers so <ol> doesn't double-number.
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i > 0 && i < len(s) && (s[i] == '.' || s[i] == ')') {
			s = strings.TrimSpace(s[i+1:])
		} else if strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "• ") {
			s = strings.TrimSpace(s[2:])
		}
		if s != "" {
			steps = append(steps, s)
		}
	}
	return steps
}

// ledgerTime turns an ISO UTC timestamp into a concise human label ("Today · 20:32").
func ledgerTime(lang, createdAt string, today plaindate.PlainDate) string {
	if len(createdAt) < 16 {
		return createdAt
	}
	datePart := createdAt[:10]
	timePart := createdAt[11:16]
	d, err := plaindate.Parse(datePart)
	if err != nil {
		return datePart + " " + timePart
	}
	switch d {
	case today:
		return i18n.T(lang, "set.today") + " · " + timePart
	case today.AddDays(-1):
		return i18n.T(lang, "set.yesterday") + " · " + timePart
	default:
		return shortDateCompact(lang, d) + " · " + timePart
	}
}

func txSign(tx domain.TransactionType) string {
	switch tx {
	case domain.TxPurchase, domain.TxTransferTo, domain.TxSelfProduction:
		return "+"
	case domain.TxConsume, domain.TxTransferFrom:
		return "−"
	default:
		return ""
	}
}

func txTone(tx domain.TransactionType) string {
	switch tx {
	case domain.TxPurchase, domain.TxTransferTo, domain.TxSelfProduction:
		return "badge-fresh"
	case domain.TxConsume, domain.TxTransferFrom:
		return "badge-due_soon"
	case domain.TxOpen:
		return "badge-info"
	default:
		return "badge-muted"
	}
}

// Search includes nested ingredients. Keep items already past their date
// out of the "use soon" suggestions and identify them separately.
type recipeCard struct {
	domain.RecipeFulfillment
	Search, Keys, Soon, Past string
}

func makeRecipeCard(recipe domain.RecipeFulfillment) recipeCard {
	var ingredients, keys, soon, past []string
	for _, item := range recipe.Ingredients {
		ingredients = append(ingredients, item.ProductName)
		keys = append(keys, fmt.Sprint(item.ProductID))
		switch item.Freshness {
		case domain.FreshnessDueSoon:
			soon = append(soon, item.ProductName)
		case domain.FreshnessExpired, domain.FreshnessOverdue:
			past = append(past, item.ProductName)
		}
	}
	return recipeCard{
		RecipeFulfillment: recipe,
		Search:            strings.Join(ingredients, " "),
		Keys:              strings.Join(keys, " "),
		Soon:              strings.Join(soon, ", "),
		Past:              strings.Join(past, ", "),
	}
}

// Use locations of the lots on hand, falling back to the product default
// only when it has no lots. A split stock should name each place once.
func lotLocations(details domain.ProductDetails) string {
	names := make(map[string]bool)
	for _, lot := range details.Lots {
		if lot.Amount > 0 && lot.LocationName != "" {
			names[lot.LocationName] = true
		}
	}
	if len(names) == 0 {
		return details.DefaultLocation.Name
	}
	var places []string
	for name := range names {
		places = append(places, name)
	}
	sort.Strings(places)
	return strings.Join(places, ", ")
}

// The meal plan API reports pantry shortages, including items already on a
// shopping list. Show the same net amounts as AddRangeMissingToShoppingList.
func shoppingNeeds(shortages []domain.RecipeIngredientFulfillment) []domain.RecipeIngredientFulfillment {
	var needs []domain.RecipeIngredientFulfillment
	for _, item := range shortages {
		item.MissingAmount = math.Round((item.MissingAmount-item.AmountOnShoppingList)*10000) / 10000
		if item.MissingAmount > 0 {
			needs = append(needs, item)
		}
	}
	return needs
}
