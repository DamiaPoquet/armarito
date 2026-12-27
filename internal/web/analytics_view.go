package web

import (
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/i18n"
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

type analyticsPeriodTab struct {
	Key    string
	Label  string
	Active bool
}

type chartTick struct {
	Y     string
	Label string
}

type chartBarGroup struct {
	Label         string
	ShowLabel     bool
	FullLabel     string
	SpendX        string
	SpendY        string
	SpendW        string
	SpendH        string
	HasSpend      bool
	WasteX        string
	WasteY        string
	WasteW        string
	WasteH        string
	HasWaste      bool
	LabelX        string
	SlotX         string
	SlotW         string
	Tooltip       string
	SpendText     string
	WasteText     string
	ConsumedText  string
	PurchaseCount int
}

type analyticsChartView struct {
	HasData    bool
	DescText   string
	AriaLabel  string
	Ticks      []chartTick
	Groups     []chartBarGroup
	LeftX      int
	RightX     int
	BaselineY  int
	LabelY     int
	ViewWidth  int
	ViewHeight int
}

type freshnessRowView struct {
	Status    string
	ToneClass string
	Icon      string
	Label     string
	LotCount  int
	LotText   string
	ValueText string
	ShareText string
}

type analyticsFreshnessView struct {
	HasLots   bool
	TotalLots int
	RingStyle template.CSS
	Items     []freshnessRowView
}

type analyticsBarRow struct {
	Name       string
	AmountText string
	ShareText  string
	WidthStyle template.CSS
	MetaText   string
	WasteText  string
}

type analyticsExpenseRow struct {
	ProductID       int64
	ProductName     string
	GroupName       string
	PictureFileName *string
	QtyText         string
	AvgCost         formattedUnitCost
	SpendText       string
	ShareText       string
	PurchaseCount   int
}

type analyticsWasteRow struct {
	ProductID       int64
	ProductName     string
	GroupName       string
	PictureFileName *string
	WastedQtyText   string
	SpoilRateText   string
	WasteValText    string
	WasteCount      int
}

type analyticsPriceRow struct {
	ProductID       int64
	ProductName     string
	PictureFileName *string
	FirstCost       formattedUnitCost
	LatestCost      formattedUnitCost
	FirstDateText   string
	LatestDateText  string
	ChangeText      string
	ChangePct       float64
	IsUp            bool
	IsDown          bool
}

type analyticsUsedRow struct {
	ProductID       int64
	ProductName     string
	GroupName       string
	PictureFileName *string
	QtyText         string
	UsesText        string
	ValueText       string
	HasValue        bool
	CaloriesText    string
}

type analyticsRecipeRow struct {
	RecipeID        int64
	RecipeName      string
	PictureFileName *string
	CookText        string
	AvgCostText     string
	TotalCostText   string
	HasCost         bool
}

type analyticsLocationRow struct {
	LocationName string
	Icon         string
	OnHandText   string
	OnHandLots   string
	AtRiskText   string
	AtRiskLots   int
	WasteText    string
	WasteCount   int
}

type analyticsDelta struct {
	Show      bool
	Text      string
	Icon      string
	ToneClass string
}

type analyticsPageView struct {
	PeriodTabs        []analyticsPeriodTab
	RangeLabel        string
	SpendDelta        analyticsDelta
	WasteDelta        analyticsDelta
	AvgWeeklyText     string
	PurchasesText     string
	UnpricedBuyText   string
	WasteRateText     string
	SpoiledText       string
	ItemsLotsText     string
	AtRiskSplitText   string
	CaloriesUsedText  string
	CaloriesWasteText string
	ShowActivityStrip bool
	Chart             analyticsChartView
	Freshness         analyticsFreshnessView
	CategoryBars      []analyticsBarRow
	StoreBars         []analyticsBarRow
	OnlyUnsetStore    bool
	Locations         []analyticsLocationRow
	TopExpenses       []analyticsExpenseRow
	TopWasted         []analyticsWasteRow
	PriceTrends       []analyticsPriceRow
	MostUsed          []analyticsUsedRow
	TopRecipes        []analyticsRecipeRow
}

func buildAnalyticsPageView(lang, currency string, a domain.KitchenAnalytics) analyticsPageView {
	v := analyticsPageView{
		PeriodTabs: []analyticsPeriodTab{
			{Key: "30d", Label: i18n.T(lang, "an.period_30d"), Active: a.Period == "30d"},
			{Key: "90d", Label: i18n.T(lang, "an.period_90d"), Active: a.Period == "90d"},
			{Key: "365d", Label: i18n.T(lang, "an.period_365d"), Active: a.Period == "365d"},
			{Key: "all", Label: i18n.T(lang, "an.period_all"), Active: a.Period == "all"},
		},
		RangeLabel:      i18n.T(lang, "an.range_label", shortDate(lang, a.From), shortDate(lang, a.To)),
		AvgWeeklyText:   i18n.T(lang, "an.per_week", fmtMoney(lang, currency, a.Summary.AvgWeeklySpendMicros)),
		PurchasesText:   countLabel(lang, a.Summary.PurchaseCount, "an.purchases_count_one", "an.purchases_count"),
		ItemsLotsText:   i18n.T(lang, "an.items_lots", a.Summary.PantryProductCount, a.Summary.PantryLotCount),
		AtRiskSplitText: i18n.T(lang, "an.at_risk_split", a.Summary.DueSoonLotCount, a.Summary.PastDateLotCount),
	}

	if a.Summary.UnpricedPurchaseCount > 0 {
		v.UnpricedBuyText = i18n.T(lang, "an.unpriced_note", a.Summary.UnpricedPurchaseCount)
	}
	if a.Summary.SpendChangePercent != nil {
		v.SpendDelta = buildDelta(lang, *a.Summary.SpendChangePercent, false)
	}
	if a.Summary.WasteChangePercent != nil {
		v.WasteDelta = buildDelta(lang, *a.Summary.WasteChangePercent, true)
	}
	if a.Summary.WasteCount > 0 {
		v.SpoiledText = countLabel(lang, a.Summary.WasteCount, "an.spoiled_count_one", "an.spoiled_count")
		if a.Summary.WasteValueMicros > 0 || a.Summary.ConsumedValueMicros > 0 {
			v.WasteRateText = i18n.T(lang, "an.waste_rate_value", fmtPercent(lang, a.Summary.WasteValueRatePercent))
		} else {
			v.WasteRateText = i18n.T(lang, "an.waste_rate_events", fmtPercent(lang, a.Summary.WasteEventRatePercent))
		}
	}
	if a.Summary.CaloriesConsumed > 0 {
		v.CaloriesUsedText = fmtWholeInt(lang, int64(math.Round(a.Summary.CaloriesConsumed))) + " kcal"
	}
	if a.Summary.CaloriesWasted > 0 {
		v.CaloriesWasteText = fmtWholeInt(lang, int64(math.Round(a.Summary.CaloriesWasted))) + " kcal"
	}
	v.ShowActivityStrip = a.Summary.RecipesCookedCount > 0 || a.Summary.MealsCompletedCount > 0 || a.Summary.SelfProducedCount > 0 || a.Summary.CaloriesConsumed > 0 || a.Summary.CaloriesWasted > 0

	v.Chart = buildTimelineChart(lang, currency, a)
	v.Freshness = buildFreshnessView(lang, currency, a.Freshness, a.Summary.PantryLotCount)
	v.CategoryBars = buildCategoryBars(lang, currency, a.SpendByGroup)
	v.StoreBars, v.OnlyUnsetStore = buildStoreBars(lang, currency, a.SpendByStore)
	v.Locations = buildLocationRows(lang, currency, a.LocationStats)
	v.TopExpenses = buildExpenseRows(lang, currency, a.TopExpenses)
	v.TopWasted = buildWasteRows(lang, currency, a.TopWasted)
	v.PriceTrends = buildPriceRows(lang, currency, a.PriceTrends)
	v.MostUsed = buildUsedRows(lang, currency, a.MostConsumed)
	v.TopRecipes = buildRecipeRows(lang, currency, a.TopRecipes)
	return v
}

func buildDelta(lang string, pct float64, lowerIsBetter bool) analyticsDelta {
	d := analyticsDelta{
		Show: true,
		Text: i18n.T(lang, "an.vs_prev", fmtSignedPercent(lang, pct)),
	}
	switch {
	case pct > 0.5:
		d.Icon = "trend-up"
		if lowerIsBetter {
			d.ToneClass = "over"
		} else {
			d.ToneClass = "soon"
		}
	case pct < -0.5:
		d.Icon = "trend-down"
		d.ToneClass = "fresh"
	default:
		d.ToneClass = "muted"
	}
	return d
}

func buildTimelineChart(lang, currency string, a domain.KitchenAnalytics) analyticsChartView {
	const (
		viewW     = 560
		viewH     = 212
		leftX     = 58
		rightX    = 548
		topY      = 16
		baselineY = 172
		labelY    = 198
	)
	descKey := "an.timeline_desc_week"
	switch a.Granularity {
	case "month":
		descKey = "an.timeline_desc_month"
	case "quarter":
		descKey = "an.timeline_desc_quarter"
	}
	cv := analyticsChartView{
		DescText:   i18n.T(lang, descKey),
		AriaLabel:  i18n.T(lang, "an.chart_aria", shortDate(lang, a.From), shortDate(lang, a.To)),
		LeftX:      leftX,
		RightX:     rightX,
		BaselineY:  baselineY,
		LabelY:     labelY,
		ViewWidth:  viewW,
		ViewHeight: viewH,
	}

	var maxMicros money.Micros
	for _, b := range a.Timeline {
		if b.SpendMicros > maxMicros {
			maxMicros = b.SpendMicros
		}
		if b.WasteValueMicros > maxMicros {
			maxMicros = b.WasteValueMicros
		}
	}
	if maxMicros <= 0 || len(a.Timeline) == 0 {
		return cv
	}
	cv.HasData = true

	ceilVal := niceAxisCeiling(maxMicros.Float64())
	plotH := float64(baselineY - topY)
	plotW := float64(rightX - leftX)

	// 4 equal intervals -> 5 horizontal gridlines (0, 25%, 50%, 75%, 100%).
	cv.Ticks = make([]chartTick, 5)
	for i := 0; i <= 4; i++ {
		ratio := float64(i) / 4.0
		y := float64(baselineY) - ratio*plotH
		val := money.FromFloat(ceilVal * ratio)
		cv.Ticks[i] = chartTick{
			Y:     fmtCoord(y),
			Label: fmtCompactAxisMoney(lang, currency, val),
		}
	}

	n := len(a.Timeline)
	slotW := plotW / float64(n)
	pairGap := math.Min(4.0, slotW*0.08)
	barW := math.Min(26.0, math.Max(4.0, (slotW*0.64-pairGap)/2.0))
	pairW := barW*2 + pairGap

	// Thin X-axis labels cleanly when there are many buckets so text never collides.
	labelStride := 1
	if n > 10 {
		labelStride = 2
	}
	if n > 18 {
		labelStride = 3
	}

	cv.Groups = make([]chartBarGroup, n)
	for i, b := range a.Timeline {
		slotX := float64(leftX) + float64(i)*slotW
		centerX := slotX + slotW/2.0
		startX := centerX - pairW/2.0

		spendH := 0.0
		if b.SpendMicros > 0 {
			spendH = math.Max(3.0, (b.SpendMicros.Float64()/ceilVal)*plotH)
		}
		wasteH := 0.0
		if b.WasteValueMicros > 0 {
			wasteH = math.Max(3.0, (b.WasteValueMicros.Float64()/ceilVal)*plotH)
		}

		shortLbl, fullLbl := formatBucketLabels(lang, a.Granularity, b)
		spendTxt := fmtMoney(lang, currency, b.SpendMicros)
		wasteTxt := fmtMoney(lang, currency, b.WasteValueMicros)
		consumedTxt := fmtMoney(lang, currency, b.ConsumedValueMicros)
		showLabel := i%labelStride == 0 || i == n-1
		// Avoid last label colliding with second-to-last when stride > 1.
		if labelStride > 1 && i == n-2 && (n-2)%labelStride == 0 {
			showLabel = false
		}

		cv.Groups[i] = chartBarGroup{
			Label:         shortLbl,
			ShowLabel:     showLabel,
			FullLabel:     fullLbl,
			SpendX:        fmtCoord(startX),
			SpendY:        fmtCoord(float64(baselineY) - spendH),
			SpendW:        fmtCoord(barW),
			SpendH:        fmtCoord(spendH),
			HasSpend:      spendH > 0,
			WasteX:        fmtCoord(startX + barW + pairGap),
			WasteY:        fmtCoord(float64(baselineY) - wasteH),
			WasteW:        fmtCoord(barW),
			WasteH:        fmtCoord(wasteH),
			HasWaste:      wasteH > 0,
			LabelX:        fmtCoord(centerX),
			SlotX:         fmtCoord(slotX),
			SlotW:         fmtCoord(slotW),
			Tooltip:       fmt.Sprintf("%s — %s: %s · %s: %s", fullLbl, i18n.T(lang, "an.legend_spend"), spendTxt, i18n.T(lang, "an.legend_waste"), wasteTxt),
			SpendText:     spendTxt,
			WasteText:     wasteTxt,
			ConsumedText:  consumedTxt,
			PurchaseCount: b.PurchaseCount,
		}
	}
	return cv
}

func buildFreshnessView(lang, currency string, buckets []domain.AnalyticsFreshnessBucket, totalLots int) analyticsFreshnessView {
	fv := analyticsFreshnessView{
		HasLots:   totalLots > 0,
		TotalLots: totalLots,
	}
	if totalLots == 0 {
		return fv
	}

	type styleMeta struct {
		labelKey string
		tone     string
		icon     string
		cssVar   string
	}
	meta := map[string]styleMeta{
		"fresh":     {"an.freshness_fresh", "fresh", "check", "var(--fresh-fg)"},
		"due_soon":  {"an.freshness_soon", "soon", "clock", "var(--soon-fg)"},
		"past_date": {"an.freshness_past", "over", "warning", "var(--expired-fg)"},
		"no_date":   {"an.freshness_nodate", "muted", "pantry", "var(--border-strong)"},
	}

	var stops []string
	acc := 0.0
	for _, b := range buckets {
		m := meta[b.Status]
		fv.Items = append(fv.Items, freshnessRowView{
			Status:    b.Status,
			ToneClass: m.tone,
			Icon:      m.icon,
			Label:     i18n.T(lang, m.labelKey),
			LotCount:  b.LotCount,
			LotText:   countLabel(lang, b.LotCount, "an.batches_count_one", "an.batches_count"),
			ValueText: fmtMoney(lang, currency, b.ValueMicros),
			ShareText: fmtPercent(lang, b.LotSharePct),
		})
		if b.LotCount > 0 {
			pct := float64(b.LotCount) / float64(totalLots) * 100.0
			next := acc + pct
			if next > 100.0 {
				next = 100.0
			}
			stops = append(stops, fmt.Sprintf("%s %.2f%% %.2f%%", m.cssVar, acc, next))
			acc = next
		}
	}
	if len(stops) > 0 {
		// #nosec G203 -- constructed exclusively from fixed CSS custom properties and float percentages
		fv.RingStyle = template.CSS("background: conic-gradient(" + strings.Join(stops, ", ") + ")")
	}
	return fv
}

func buildCategoryBars(lang, currency string, groups []domain.CategorySpendStat) []analyticsBarRow {
	var maxSpend money.Micros
	for _, g := range groups {
		if g.SpendMicros > maxSpend {
			maxSpend = g.SpendMicros
		}
	}
	out := make([]analyticsBarRow, 0, len(groups))
	for _, g := range groups {
		if g.SpendMicros <= 0 && g.WasteValueMicros <= 0 {
			continue
		}
		name := g.GroupName
		if name == "" {
			name = i18n.T(lang, "an.uncategorized")
		}
		barPct := 0.0
		if maxSpend > 0 && g.SpendMicros > 0 {
			barPct = math.Max(4.0, float64(g.SpendMicros)/float64(maxSpend)*100.0)
		}
		wasteTxt := ""
		if g.WasteValueMicros > 0 {
			wasteTxt = i18n.T(lang, "an.group_waste_tag", fmtMoney(lang, currency, g.WasteValueMicros))
		}
		out = append(out, analyticsBarRow{
			Name:       name,
			AmountText: fmtMoney(lang, currency, g.SpendMicros),
			ShareText:  fmtPercent(lang, g.SharePercent),
			// #nosec G203 -- fixed numeric percentage width
			WidthStyle: template.CSS(fmt.Sprintf("width: %.1f%%", barPct)),
			MetaText:   countLabel(lang, g.PurchaseCount, "an.purchases_count_one", "an.purchases_count"),
			WasteText:  wasteTxt,
		})
	}
	return out
}

func buildStoreBars(lang, currency string, stores []domain.StoreSpendStat) ([]analyticsBarRow, bool) {
	if len(stores) == 0 {
		return nil, false
	}
	onlyUnset := len(stores) == 1 && stores[0].StoreID == nil
	var maxSpend money.Micros
	for _, st := range stores {
		if st.SpendMicros > maxSpend {
			maxSpend = st.SpendMicros
		}
	}
	out := make([]analyticsBarRow, 0, len(stores))
	for _, st := range stores {
		if st.SpendMicros <= 0 {
			continue
		}
		name := st.StoreName
		if name == "" {
			name = i18n.T(lang, "an.unspecified_store")
		}
		barPct := 0.0
		if maxSpend > 0 {
			barPct = math.Max(4.0, float64(st.SpendMicros)/float64(maxSpend)*100.0)
		}
		out = append(out, analyticsBarRow{
			Name:       name,
			AmountText: fmtMoney(lang, currency, st.SpendMicros),
			ShareText:  fmtPercent(lang, st.SharePercent),
			// #nosec G203 -- fixed numeric percentage width
			WidthStyle: template.CSS(fmt.Sprintf("width: %.1f%%", barPct)),
			MetaText:   countLabel(lang, st.PurchaseCount, "an.purchases_count_one", "an.purchases_count"),
		})
	}
	return out, onlyUnset
}

func buildLocationRows(lang, currency string, locs []domain.LocationAnalyticsStat) []analyticsLocationRow {
	out := make([]analyticsLocationRow, 0, len(locs))
	for _, l := range locs {
		icon := locationIcon(l.LocationName)
		if l.IsFreezer {
			icon = "snow"
		}
		atRiskTxt := "—"
		if l.AtRiskLots > 0 {
			atRiskTxt = fmtMoney(lang, currency, l.AtRiskValueMicros)
		}
		wasteTxt := "—"
		if l.WasteCount > 0 {
			wasteTxt = fmtMoney(lang, currency, l.WasteValueMicros)
		}
		out = append(out, analyticsLocationRow{
			LocationName: l.LocationName,
			Icon:         icon,
			OnHandText:   fmtMoney(lang, currency, l.OnHandValueMicros),
			OnHandLots:   countLabel(lang, l.OnHandLots, "an.batches_count_one", "an.batches_count"),
			AtRiskText:   atRiskTxt,
			AtRiskLots:   l.AtRiskLots,
			WasteText:    wasteTxt,
			WasteCount:   l.WasteCount,
		})
	}
	return out
}

func buildExpenseRows(lang, currency string, rows []domain.ProductExpenseStat) []analyticsExpenseRow {
	out := make([]analyticsExpenseRow, 0, len(rows))
	for _, r := range rows {
		avg := r.AvgPriceMicros
		out = append(out, analyticsExpenseRow{
			ProductID:       r.ProductID,
			ProductName:     r.ProductName,
			GroupName:       r.GroupName,
			PictureFileName: r.PictureFileName,
			QtyText:         fmtQtyNum(r.TotalAmount) + " " + stockUnitLabel(lang, r.StockUnit, r.TotalAmount),
			AvgCost:         fmtUnitCost(lang, currency, &avg, r.FactorPriceToStock, r.PriceUnit),
			SpendText:       fmtMoney(lang, currency, r.SpendMicros),
			ShareText:       fmtPercent(lang, r.SharePercent),
			PurchaseCount:   r.PurchaseCount,
		})
	}
	return out
}

func buildWasteRows(lang, currency string, rows []domain.ProductWasteStat) []analyticsWasteRow {
	out := make([]analyticsWasteRow, 0, len(rows))
	for _, r := range rows {
		valTxt := "—"
		if r.WasteValueMicros > 0 {
			valTxt = fmtMoney(lang, currency, r.WasteValueMicros)
		}
		out = append(out, analyticsWasteRow{
			ProductID:       r.ProductID,
			ProductName:     r.ProductName,
			GroupName:       r.GroupName,
			PictureFileName: r.PictureFileName,
			WastedQtyText:   fmtQtyNum(r.WastedAmount) + " " + stockUnitLabel(lang, r.StockUnit, r.WastedAmount),
			SpoilRateText:   fmtPercent(lang, r.SpoilRatePercent),
			WasteValText:    valTxt,
			WasteCount:      r.WasteCount,
		})
	}
	return out
}

func buildPriceRows(lang, currency string, rows []domain.ProductPriceTrend) []analyticsPriceRow {
	out := make([]analyticsPriceRow, 0, len(rows))
	for _, r := range rows {
		first := r.FirstPriceMicros
		latest := r.LatestPriceMicros
		out = append(out, analyticsPriceRow{
			ProductID:       r.ProductID,
			ProductName:     r.ProductName,
			PictureFileName: r.PictureFileName,
			FirstCost:       fmtUnitCost(lang, currency, &first, r.FactorPriceToStock, r.PriceUnit),
			LatestCost:      fmtUnitCost(lang, currency, &latest, r.FactorPriceToStock, r.PriceUnit),
			FirstDateText:   shortDateCompact(lang, r.FirstDate),
			LatestDateText:  shortDateCompact(lang, r.LatestDate),
			ChangeText:      fmtSignedPercent(lang, r.ChangePercent),
			ChangePct:       r.ChangePercent,
			IsUp:            r.ChangePercent > 0.5,
			IsDown:          r.ChangePercent < -0.5,
		})
	}
	return out
}

func buildUsedRows(lang, currency string, rows []domain.ProductConsumptionStat) []analyticsUsedRow {
	out := make([]analyticsUsedRow, 0, len(rows))
	for _, r := range rows {
		calTxt := ""
		if r.CaloriesConsumed > 0 {
			calTxt = fmtWholeInt(lang, int64(math.Round(r.CaloriesConsumed))) + " kcal"
		}
		out = append(out, analyticsUsedRow{
			ProductID:       r.ProductID,
			ProductName:     r.ProductName,
			GroupName:       r.GroupName,
			PictureFileName: r.PictureFileName,
			QtyText:         fmtQtyNum(r.AmountConsumed) + " " + stockUnitLabel(lang, r.StockUnit, r.AmountConsumed),
			UsesText:        countLabel(lang, r.ConsumeCount, "an.uses_count_one", "an.uses_count"),
			ValueText:       fmtMoney(lang, currency, r.ConsumedValueMicros),
			HasValue:        r.ConsumedValueMicros > 0,
			CaloriesText:    calTxt,
		})
	}
	return out
}

func buildRecipeRows(lang, currency string, rows []domain.RecipeActivityStat) []analyticsRecipeRow {
	out := make([]analyticsRecipeRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, analyticsRecipeRow{
			RecipeID:        r.RecipeID,
			RecipeName:      r.RecipeName,
			PictureFileName: r.PictureFileName,
			CookText:        countLabel(lang, r.CookCount, "an.cooked_times_one", "an.cooked_times"),
			AvgCostText:     i18n.T(lang, "an.avg_per_cook", fmtMoney(lang, currency, r.AvgCookCostMicros)),
			TotalCostText:   fmtMoney(lang, currency, r.TotalCostMicros),
			HasCost:         r.TotalCostMicros > 0,
		})
	}
	return out
}

func niceAxisCeiling(maxVal float64) float64 {
	if maxVal <= 0 {
		return 10
	}
	stepRaw := maxVal / 4.0
	exp := math.Floor(math.Log10(stepRaw))
	base := math.Pow(10, exp)
	frac := stepRaw / base
	var niceFrac float64
	switch {
	case frac <= 1.0:
		niceFrac = 1.0
	case frac <= 1.5:
		niceFrac = 1.5
	case frac <= 2.0:
		niceFrac = 2.0
	case frac <= 2.5:
		niceFrac = 2.5
	case frac <= 3.0:
		niceFrac = 3.0
	case frac <= 4.0:
		niceFrac = 4.0
	case frac <= 5.0:
		niceFrac = 5.0
	case frac <= 6.0:
		niceFrac = 6.0
	case frac <= 8.0:
		niceFrac = 8.0
	default:
		niceFrac = 10.0
	}
	return niceFrac * base * 4.0
}

func fmtCompactAxisMoney(lang, currency string, m money.Micros) string {
	val := m.Float64()
	if math.Abs(val-math.Round(val)) < 1e-3 {
		whole := fmtWholeInt(lang, int64(math.Round(val)))
		return currencyPrefix(lang, currency) + whole + currencySuffix(lang, currency)
	}
	return fmtMoney(lang, currency, m)
}

func formatBucketLabels(lang, granularity string, b domain.AnalyticsTimeBucket) (shortLabel, fullLabel string) {
	switch granularity {
	case "month":
		shortLabel = monthShort(lang, b.StartDate)
		fullLabel = fmt.Sprintf("%s %d", shortLabel, b.StartDate.Year())
	case "quarter":
		q := (int(b.StartDate.Month())-1)/3 + 1
		prefix := "Q"
		if lang == i18n.ES {
			prefix = "T"
		}
		shortLabel = fmt.Sprintf("%s%d %02d", prefix, q, b.StartDate.Year()%100)
		fullLabel = fmt.Sprintf("%s%d %d", prefix, q, b.StartDate.Year())
	default:
		shortLabel = shortDateCompact(lang, b.StartDate)
		if b.StartDate == b.EndDate {
			fullLabel = shortDate(lang, b.StartDate)
		} else {
			fullLabel = shortDateCompact(lang, b.StartDate) + " – " + shortDateCompact(lang, b.EndDate)
		}
	}
	return shortLabel, fullLabel
}

func monthShort(lang string, d plaindate.PlainDate) string {
	if lang == i18n.ES {
		months := [...]string{"", "ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}
		return months[d.Month()]
	}
	return d.Month().String()[:3]
}

func fmtPercent(lang string, pct float64) string {
	var s string
	if math.Abs(pct-math.Round(pct)) < 0.05 {
		s = strconv.FormatInt(int64(math.Round(pct)), 10)
	} else {
		s = fmt.Sprintf("%.1f", pct)
		if lang == i18n.ES {
			s = strings.ReplaceAll(s, ".", ",")
		}
	}
	if lang == i18n.ES {
		return s + "\u00a0%"
	}
	return s + "%"
}

func fmtSignedPercent(lang string, pct float64) string {
	switch {
	case pct > 0.05:
		return "+" + fmtPercent(lang, pct)
	case pct < -0.05:
		return "−" + fmtPercent(lang, -pct)
	default:
		return fmtPercent(lang, 0)
	}
}

func fmtWholeInt(lang string, n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	raw := strconv.FormatInt(n, 10)
	if len(raw) <= 3 {
		if neg {
			return "−" + raw
		}
		return raw
	}
	sep := ","
	if lang == i18n.ES {
		sep = "."
	}
	var out strings.Builder
	rem := len(raw) % 3
	if rem > 0 {
		out.WriteString(raw[:rem])
		if len(raw) > rem {
			out.WriteString(sep)
		}
	}
	for i := rem; i < len(raw); i += 3 {
		if i > rem {
			out.WriteString(sep)
		}
		out.WriteString(raw[i : i+3])
	}
	if neg {
		return "−" + out.String()
	}
	return out.String()
}

func fmtQtyNum(f float64) string {
	if math.Abs(f-math.Round(f)) < 1e-6 {
		return strconv.FormatInt(int64(math.Round(f)), 10)
	}
	s := fmt.Sprintf("%.4f", f)
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}

func countLabel(lang string, count int, oneKey, manyKey string) string {
	if count == 1 {
		return i18n.T(lang, oneKey)
	}
	return i18n.T(lang, manyKey, count)
}

func fmtCoord(v float64) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}
