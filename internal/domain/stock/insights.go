package stock

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

// AnalyticsFilter configures the time window and freshness threshold for kitchen analytics.
type AnalyticsFilter struct {
	Period      string // "30d", "90d", "365d", "all"
	From        plaindate.PlainDate
	To          plaindate.PlainDate
	DueSoonDays int
}

type ledgerAnalyticsRow struct {
	id                 int64
	txID               string
	productID          int64
	locationID         *int64
	shoppingLocationID *int64
	recipeID           *int64
	txType             domain.TransactionType
	amount             float64
	effDate            plaindate.PlainDate
	priceMicros        *money.Micros
	spoiled            bool
}

// GetAnalytics computes household spending, food waste, pantry valuation, price movement,
// and cooking activity statistics in a fast in-memory aggregation pass.
func (s *Service) GetAnalytics(ctx context.Context, filter AnalyticsFilter) (domain.KitchenAnalytics, error) {
	dueSoonDays := filter.DueSoonDays
	if dueSoonDays <= 0 {
		if s.auth != nil {
			dueSoonDays = s.auth.GetSettingInt(ctx, "stock_due_soon_days", 5)
		} else {
			dueSoonDays = 5
		}
	}

	today := s.today()
	period, from, to, hasPrev, prevFrom, prevTo, err := resolveAnalyticsRange(filter, today)
	if err != nil {
		return domain.KitchenAnalytics{}, err
	}

	r := s.store.Reader()

	// 1. Load catalog lookup maps (include inactive items so historical ledger rows stay named).
	products, err := s.catalog.ListProducts(ctx, true)
	if err != nil {
		return domain.KitchenAnalytics{}, err
	}
	prodByID := make(map[int64]domain.Product, len(products))
	for _, p := range products {
		prodByID[p.ID] = p
	}

	units, _ := s.catalog.ListQuantityUnits(ctx, true)
	unitByID := make(map[int64]domain.QuantityUnit, len(units))
	for _, u := range units {
		unitByID[u.ID] = u
	}

	groups, _ := s.catalog.ListProductGroups(ctx, true)
	groupByID := make(map[int64]domain.ProductGroup, len(groups))
	for _, g := range groups {
		groupByID[g.ID] = g
	}

	stores, _ := s.catalog.ListShoppingLocations(ctx, true)
	storeByID := make(map[int64]domain.ShoppingLocation, len(stores))
	for _, st := range stores {
		storeByID[st.ID] = st
	}

	locs, _ := s.catalog.ListLocations(ctx, true)
	locByID := make(map[int64]domain.Location, len(locs))
	for _, l := range locs {
		locByID[l.ID] = l
	}

	type recipeMeta struct {
		name    string
		picture *string
	}
	recipeByID := make(map[int64]recipeMeta)
	if rRows, err := r.QueryContext(ctx, `SELECT id, name, picture_file_name FROM recipes`); err == nil {
		for rRows.Next() {
			var id int64
			var name string
			var pic sql.NullString
			if err := rRows.Scan(&id, &name, &pic); err == nil {
				var picPtr *string
				if pic.Valid && pic.String != "" {
					v := pic.String
					picPtr = &v
				}
				recipeByID[id] = recipeMeta{name: name, picture: picPtr}
			}
		}
		_ = rRows.Close()
	}

	// 2. Scan active (non-undone) stock ledger once.
	ledgerRows, err := r.QueryContext(ctx, `
		SELECT id, transaction_id, product_id, location_id, shopping_location_id, recipe_id,
		       transaction_type, amount, purchased_date, used_date, price_micros, spoiled, created_at
		FROM stock_ledger
		WHERE undone = 0
		ORDER BY id ASC
	`)
	if err != nil {
		return domain.KitchenAnalytics{}, err
	}
	var allRows []ledgerAnalyticsRow
	var earliestDate plaindate.PlainDate
	for ledgerRows.Next() {
		var row ledgerAnalyticsRow
		var locID, storeID, recID, price sql.NullInt64
		var purchStr, usedStr sql.NullString
		var txTypeStr, createdAt string
		var spoiled int
		if err := ledgerRows.Scan(
			&row.id, &row.txID, &row.productID, &locID, &storeID, &recID,
			&txTypeStr, &row.amount, &purchStr, &usedStr, &price, &spoiled, &createdAt,
		); err != nil {
			_ = ledgerRows.Close()
			return domain.KitchenAnalytics{}, err
		}
		row.txType = domain.TransactionType(txTypeStr)
		row.spoiled = spoiled == 1
		if locID.Valid {
			v := locID.Int64
			row.locationID = &v
		}
		if storeID.Valid {
			v := storeID.Int64
			row.shoppingLocationID = &v
		}
		if recID.Valid {
			v := recID.Int64
			row.recipeID = &v
		}
		if price.Valid {
			m := money.Micros(price.Int64)
			row.priceMicros = &m
		}
		row.effDate = effectiveLedgerDate(row.txType, purchStr, usedStr, createdAt)
		if row.effDate.IsZero() {
			continue
		}
		if earliestDate.IsZero() || row.effDate.Before(earliestDate) {
			earliestDate = row.effDate
		}
		allRows = append(allRows, row)
	}
	if err := ledgerRows.Err(); err != nil {
		_ = ledgerRows.Close()
		return domain.KitchenAnalytics{}, err
	}
	_ = ledgerRows.Close()

	if period == "all" {
		if earliestDate.IsZero() {
			from = today
		} else {
			from = earliestDate
		}
		to = today
		if from.After(to) {
			from = to
		}
	}

	days := from.DaysUntil(to) + 1
	if days < 1 {
		days = 1
	}

	// 3. Build continuous timeline buckets for [from, to].
	granularity, timeline, bucketIdx := buildAnalyticsBuckets(from, to)

	// 4. Accumulate period metrics, previous period metrics, breakdowns, and price samples.
	var summary domain.AnalyticsSummary
	txSeen := make(map[string]struct{})

	type groupAcc struct {
		groupID       *int64
		name          string
		spendMicros   money.Micros
		purchaseCount int
		wasteMicros   money.Micros
		wasteCount    int
	}
	groupAccs := make(map[int64]*groupAcc) // 0 = uncategorized

	type storeAcc struct {
		storeID       *int64
		name          string
		spendMicros   money.Micros
		purchaseCount int
	}
	storeAccs := make(map[int64]*storeAcc) // 0 = unspecified

	type prodSpendAcc struct {
		totalAmount   float64
		pricedAmount  float64
		spendMicros   money.Micros
		purchaseCount int
	}
	prodSpend := make(map[int64]*prodSpendAcc)

	type prodWasteAcc struct {
		wastedAmount   float64
		consumedAmount float64 // total consumed (eaten + spoiled)
		wasteMicros    money.Micros
		wasteCount     int
		caloriesWasted float64
	}
	prodWaste := make(map[int64]*prodWasteAcc)

	type prodConsumeAcc struct {
		amount           float64
		count            int
		valueMicros      money.Micros
		caloriesConsumed float64
	}
	prodConsume := make(map[int64]*prodConsumeAcc)

	type locAcc struct {
		loc        domain.Location
		onHandVal  money.Micros
		onHandLots int
		atRiskVal  money.Micros
		atRiskLots int
		wasteVal   money.Micros
		wasteCount int
	}
	locAccs := make(map[int64]*locAcc)
	getLocAcc := func(id int64) *locAcc {
		a, ok := locAccs[id]
		if !ok {
			loc, exists := locByID[id]
			if !exists {
				loc = domain.Location{ID: id}
			}
			a = &locAcc{loc: loc}
			locAccs[id] = a
		}
		return a
	}

	type recipeCookKey struct {
		txID     string
		recipeID int64
	}
	recipeCooksSeen := make(map[recipeCookKey]struct{})
	type recipeAcc struct {
		cookCount       int
		totalCostMicros money.Micros
	}
	recipeAccs := make(map[int64]*recipeAcc)

	type priceSample struct {
		id     int64
		date   plaindate.PlainDate
		micros money.Micros
	}
	priceSamplesByProd := make(map[int64][]priceSample)

	for _, row := range allRows {
		inCurrent := !row.effDate.Before(from) && !row.effDate.After(to)
		inPrev := hasPrev && !row.effDate.Before(prevFrom) && !row.effDate.After(prevTo)

		// Collect priced purchase points up to `to` for unit price trends.
		if row.txType == domain.TxPurchase && row.priceMicros != nil && *row.priceMicros > 0 && !row.effDate.After(to) {
			priceSamplesByProd[row.productID] = append(priceSamplesByProd[row.productID], priceSample{
				id:     row.id,
				date:   row.effDate,
				micros: *row.priceMicros,
			})
		}

		// Previous period comparison totals.
		if inPrev {
			switch row.txType {
			case domain.TxPurchase:
				if row.priceMicros != nil && row.amount > 0 {
					summary.PrevSpendMicros += row.priceMicros.Multiply(row.amount)
				}
			case domain.TxConsume:
				if row.spoiled && row.priceMicros != nil {
					summary.PrevWasteValueMicros += row.priceMicros.Multiply(math.Abs(row.amount))
				}
			}
		}

		if !inCurrent {
			continue
		}

		txSeen[row.txID] = struct{}{}
		prod := prodByID[row.productID]
		bIdx, hasBucket := bucketIdx[bucketKeyFor(row.effDate, granularity)]

		switch row.txType {
		case domain.TxPurchase:
			if row.amount <= 0 {
				continue
			}
			summary.PurchaseCount++
			if hasBucket {
				timeline[bIdx].PurchaseCount++
			}
			var lineVal money.Micros
			if row.priceMicros != nil {
				summary.PricedPurchaseCount++
				lineVal = row.priceMicros.Multiply(row.amount)
				summary.TotalSpendMicros += lineVal
				if hasBucket {
					timeline[bIdx].SpendMicros += lineVal
				}
			} else {
				summary.UnpricedPurchaseCount++
			}

			// Product group spend
			var gk int64
			var gName string
			var gPtr *int64
			if prod.ProductGroupID != nil && *prod.ProductGroupID > 0 {
				gk = *prod.ProductGroupID
				gName = groupByID[gk].Name
				cp := gk
				gPtr = &cp
			}
			ga := groupAccs[gk]
			if ga == nil {
				ga = &groupAcc{groupID: gPtr, name: gName}
				groupAccs[gk] = ga
			}
			ga.spendMicros += lineVal
			ga.purchaseCount++

			// Store spend
			var sk int64
			var sName string
			var sPtr *int64
			if row.shoppingLocationID != nil && *row.shoppingLocationID > 0 {
				sk = *row.shoppingLocationID
				sName = storeByID[sk].Name
				cp := sk
				sPtr = &cp
			}
			sa := storeAccs[sk]
			if sa == nil {
				sa = &storeAcc{storeID: sPtr, name: sName}
				storeAccs[sk] = sa
			}
			sa.spendMicros += lineVal
			sa.purchaseCount++

			// Product expense
			ps := prodSpend[row.productID]
			if ps == nil {
				ps = &prodSpendAcc{}
				prodSpend[row.productID] = ps
			}
			ps.totalAmount += row.amount
			ps.purchaseCount++
			if row.priceMicros != nil {
				ps.spendMicros += lineVal
				ps.pricedAmount += row.amount
			}

		case domain.TxConsume:
			qty := math.Abs(row.amount)
			if qty <= eps {
				continue
			}
			var lineVal money.Micros
			if row.priceMicros != nil {
				lineVal = row.priceMicros.Multiply(qty)
			}
			cals := prod.Calories * qty

			pw := prodWaste[row.productID]
			if pw == nil {
				pw = &prodWasteAcc{}
				prodWaste[row.productID] = pw
			}
			pw.consumedAmount += qty

			if row.spoiled {
				summary.WasteCount++
				summary.WasteValueMicros += lineVal
				summary.CaloriesWasted += cals
				if row.priceMicros == nil {
					summary.UnpricedWasteCount++
				}
				if hasBucket {
					timeline[bIdx].WasteValueMicros += lineVal
					timeline[bIdx].WasteCount++
				}

				pw.wastedAmount += qty
				pw.wasteMicros += lineVal
				pw.wasteCount++
				pw.caloriesWasted += cals

				// Group waste
				var gk int64
				var gName string
				var gPtr *int64
				if prod.ProductGroupID != nil && *prod.ProductGroupID > 0 {
					gk = *prod.ProductGroupID
					gName = groupByID[gk].Name
					cp := gk
					gPtr = &cp
				}
				ga := groupAccs[gk]
				if ga == nil {
					ga = &groupAcc{groupID: gPtr, name: gName}
					groupAccs[gk] = ga
				}
				ga.wasteMicros += lineVal
				ga.wasteCount++

				// Location waste
				if row.locationID != nil && *row.locationID > 0 {
					la := getLocAcc(*row.locationID)
					la.wasteVal += lineVal
					la.wasteCount++
				}
			} else {
				summary.ConsumedCount++
				summary.ConsumedValueMicros += lineVal
				summary.CaloriesConsumed += cals
				if hasBucket {
					timeline[bIdx].ConsumedValueMicros += lineVal
					timeline[bIdx].ConsumeCount++
				}

				pc := prodConsume[row.productID]
				if pc == nil {
					pc = &prodConsumeAcc{}
					prodConsume[row.productID] = pc
				}
				pc.amount += qty
				pc.count++
				pc.valueMicros += lineVal
				pc.caloriesConsumed += cals

				// Recipe cooking attribution
				if row.recipeID != nil && *row.recipeID > 0 {
					rid := *row.recipeID
					ra := recipeAccs[rid]
					if ra == nil {
						ra = &recipeAcc{}
						recipeAccs[rid] = ra
					}
					key := recipeCookKey{txID: row.txID, recipeID: rid}
					if _, ok := recipeCooksSeen[key]; !ok {
						recipeCooksSeen[key] = struct{}{}
						ra.cookCount++
						summary.RecipesCookedCount++
					}
					ra.totalCostMicros += lineVal
				}
			}

		case domain.TxSelfProduction:
			if row.amount > 0 {
				summary.SelfProducedCount++
			}
		}
	}

	summary.TransactionsCount = len(txSeen)

	// 5. Count completed meal plan entries in range.
	if period == "all" {
		_ = r.QueryRowContext(ctx, `SELECT COUNT(*) FROM meal_plan_entries WHERE done = 1`).Scan(&summary.MealsCompletedCount)
	} else {
		_ = r.QueryRowContext(ctx, `SELECT COUNT(*) FROM meal_plan_entries WHERE done = 1 AND day >= ? AND day <= ?`, from.String(), to.String()).Scan(&summary.MealsCompletedCount)
	}

	// 6. Live pantry snapshot from stock_lots (valuation, freshness distribution, storage locations).
	freshOrder := []string{"fresh", "due_soon", "past_date", "no_date"}
	freshIdx := map[string]int{"fresh": 0, "due_soon": 1, "past_date": 2, "no_date": 3}
	freshBuckets := make([]domain.AnalyticsFreshnessBucket, len(freshOrder))
	freshProds := make([]map[int64]struct{}, len(freshOrder))
	for i, st := range freshOrder {
		freshBuckets[i] = domain.AnalyticsFreshnessBucket{Status: st}
		freshProds[i] = make(map[int64]struct{})
	}
	pantryProdSeen := make(map[int64]struct{})

	lotRows, err := r.QueryContext(ctx, `
		SELECT product_id, location_id, amount, best_before_date, price_micros
		FROM stock_lots
		WHERE amount > 0
	`)
	if err != nil {
		return domain.KitchenAnalytics{}, err
	}
	for lotRows.Next() {
		var pid, locID int64
		var amt float64
		var dueStr sql.NullString
		var price sql.NullInt64
		if err := lotRows.Scan(&pid, &locID, &amt, &dueStr, &price); err != nil {
			_ = lotRows.Close()
			return domain.KitchenAnalytics{}, err
		}
		pantryProdSeen[pid] = struct{}{}
		summary.PantryLotCount++

		var lotVal money.Micros
		if price.Valid {
			summary.PricedLotCount++
			lotVal = money.Micros(price.Int64).Multiply(amt)
			summary.PantryValueMicros += lotVal
		} else {
			summary.UnpricedLotCount++
		}

		status := "no_date"
		if dueStr.Valid && dueStr.String != "" {
			if d, err := plaindate.Parse(dueStr.String); err == nil {
				daysUntil := today.DaysUntil(d)
				switch {
				case daysUntil < 0:
					status = "past_date"
				case daysUntil <= dueSoonDays:
					status = "due_soon"
				default:
					status = "fresh"
				}
			}
		}

		fi := freshIdx[status]
		freshBuckets[fi].LotCount++
		freshBuckets[fi].ValueMicros += lotVal
		freshProds[fi][pid] = struct{}{}

		la := getLocAcc(locID)
		la.onHandLots++
		la.onHandVal += lotVal

		if status == "due_soon" || status == "past_date" {
			summary.AtRiskLotCount++
			summary.AtRiskValueMicros += lotVal
			if status == "due_soon" {
				summary.DueSoonLotCount++
			} else {
				summary.PastDateLotCount++
			}
			la.atRiskLots++
			la.atRiskVal += lotVal
		}
	}
	if err := lotRows.Err(); err != nil {
		_ = lotRows.Close()
		return domain.KitchenAnalytics{}, err
	}
	_ = lotRows.Close()

	summary.PantryProductCount = len(pantryProdSeen)
	for i := range freshBuckets {
		freshBuckets[i].ProductCount = len(freshProds[i])
		freshBuckets[i].Value = freshBuckets[i].ValueMicros.Float64()
		if summary.PantryLotCount > 0 {
			freshBuckets[i].LotSharePct = round1(float64(freshBuckets[i].LotCount) / float64(summary.PantryLotCount) * 100)
		}
	}

	// 7. Finalize summary derived figures & comparisons.
	weeks := float64(days) / 7.0
	if weeks < 1.0 {
		weeks = 1.0
	}
	summary.TotalSpend = summary.TotalSpendMicros.Float64()
	summary.AvgWeeklySpendMicros = summary.TotalSpendMicros.Divide(weeks)
	summary.AvgWeeklySpend = summary.AvgWeeklySpendMicros.Float64()
	summary.PrevSpend = summary.PrevSpendMicros.Float64()
	if hasPrev && summary.PrevSpendMicros > 0 {
		pct := round1((float64(summary.TotalSpendMicros) - float64(summary.PrevSpendMicros)) / float64(summary.PrevSpendMicros) * 100)
		summary.SpendChangePercent = &pct
	}

	summary.WasteValue = summary.WasteValueMicros.Float64()
	summary.PrevWasteValue = summary.PrevWasteValueMicros.Float64()
	if hasPrev && summary.PrevWasteValueMicros > 0 {
		pct := round1((float64(summary.WasteValueMicros) - float64(summary.PrevWasteValueMicros)) / float64(summary.PrevWasteValueMicros) * 100)
		summary.WasteChangePercent = &pct
	}
	summary.ConsumedValue = summary.ConsumedValueMicros.Float64()
	totalLeavingVal := summary.ConsumedValueMicros + summary.WasteValueMicros
	if totalLeavingVal > 0 {
		summary.WasteValueRatePercent = round1(float64(summary.WasteValueMicros) / float64(totalLeavingVal) * 100)
	}
	totalLeavingEvents := summary.ConsumedCount + summary.WasteCount
	if totalLeavingEvents > 0 {
		summary.WasteEventRatePercent = round1(float64(summary.WasteCount) / float64(totalLeavingEvents) * 100)
	}
	summary.CaloriesConsumed = math.Round(summary.CaloriesConsumed)
	summary.CaloriesWasted = math.Round(summary.CaloriesWasted)
	summary.PantryValue = summary.PantryValueMicros.Float64()
	summary.AtRiskValue = summary.AtRiskValueMicros.Float64()

	// Populate float mirrors on timeline.
	for i := range timeline {
		timeline[i].Spend = timeline[i].SpendMicros.Float64()
		timeline[i].WasteValue = timeline[i].WasteValueMicros.Float64()
		timeline[i].ConsumedValue = timeline[i].ConsumedValueMicros.Float64()
	}

	// 8. Assemble sorted breakdowns.
	spendByGroup := make([]domain.CategorySpendStat, 0, len(groupAccs))
	for _, ga := range groupAccs {
		if ga.spendMicros == 0 && ga.wasteMicros == 0 && ga.purchaseCount == 0 && ga.wasteCount == 0 {
			continue
		}
		var share float64
		if summary.TotalSpendMicros > 0 {
			share = round1(float64(ga.spendMicros) / float64(summary.TotalSpendMicros) * 100)
		}
		spendByGroup = append(spendByGroup, domain.CategorySpendStat{
			GroupID:          ga.groupID,
			GroupName:        ga.name,
			SpendMicros:      ga.spendMicros,
			Spend:            ga.spendMicros.Float64(),
			SharePercent:     share,
			PurchaseCount:    ga.purchaseCount,
			WasteValueMicros: ga.wasteMicros,
			WasteValue:       ga.wasteMicros.Float64(),
			WasteCount:       ga.wasteCount,
		})
	}
	sort.Slice(spendByGroup, func(i, j int) bool {
		if spendByGroup[i].SpendMicros != spendByGroup[j].SpendMicros {
			return spendByGroup[i].SpendMicros > spendByGroup[j].SpendMicros
		}
		if spendByGroup[i].WasteValueMicros != spendByGroup[j].WasteValueMicros {
			return spendByGroup[i].WasteValueMicros > spendByGroup[j].WasteValueMicros
		}
		return strings.ToLower(spendByGroup[i].GroupName) < strings.ToLower(spendByGroup[j].GroupName)
	})

	spendByStore := make([]domain.StoreSpendStat, 0, len(storeAccs))
	for _, sa := range storeAccs {
		if sa.spendMicros == 0 && sa.purchaseCount == 0 {
			continue
		}
		var share float64
		if summary.TotalSpendMicros > 0 {
			share = round1(float64(sa.spendMicros) / float64(summary.TotalSpendMicros) * 100)
		}
		spendByStore = append(spendByStore, domain.StoreSpendStat{
			StoreID:       sa.storeID,
			StoreName:     sa.name,
			SpendMicros:   sa.spendMicros,
			Spend:         sa.spendMicros.Float64(),
			SharePercent:  share,
			PurchaseCount: sa.purchaseCount,
		})
	}
	sort.Slice(spendByStore, func(i, j int) bool {
		if spendByStore[i].SpendMicros != spendByStore[j].SpendMicros {
			return spendByStore[i].SpendMicros > spendByStore[j].SpendMicros
		}
		if spendByStore[i].PurchaseCount != spendByStore[j].PurchaseCount {
			return spendByStore[i].PurchaseCount > spendByStore[j].PurchaseCount
		}
		return strings.ToLower(spendByStore[i].StoreName) < strings.ToLower(spendByStore[j].StoreName)
	})

	locStats := make([]domain.LocationAnalyticsStat, 0, len(locAccs))
	for _, la := range locAccs {
		if la.onHandLots == 0 && la.wasteCount == 0 {
			continue
		}
		locStats = append(locStats, domain.LocationAnalyticsStat{
			LocationID:        la.loc.ID,
			LocationName:      la.loc.Name,
			IsFreezer:         la.loc.IsFreezer,
			OnHandValueMicros: la.onHandVal,
			OnHandValue:       la.onHandVal.Float64(),
			OnHandLots:        la.onHandLots,
			AtRiskValueMicros: la.atRiskVal,
			AtRiskValue:       la.atRiskVal.Float64(),
			AtRiskLots:        la.atRiskLots,
			WasteValueMicros:  la.wasteVal,
			WasteValue:        la.wasteVal.Float64(),
			WasteCount:        la.wasteCount,
		})
	}
	sort.Slice(locStats, func(i, j int) bool {
		if locStats[i].OnHandValueMicros != locStats[j].OnHandValueMicros {
			return locStats[i].OnHandValueMicros > locStats[j].OnHandValueMicros
		}
		if locStats[i].WasteValueMicros != locStats[j].WasteValueMicros {
			return locStats[i].WasteValueMicros > locStats[j].WasteValueMicros
		}
		if locStats[i].OnHandLots != locStats[j].OnHandLots {
			return locStats[i].OnHandLots > locStats[j].OnHandLots
		}
		return strings.ToLower(locStats[i].LocationName) < strings.ToLower(locStats[j].LocationName)
	})

	topExpenses := make([]domain.ProductExpenseStat, 0, len(prodSpend))
	for pid, ps := range prodSpend {
		if ps.spendMicros <= 0 {
			continue
		}
		p := prodByID[pid]
		var avgP money.Micros
		if ps.pricedAmount > eps {
			avgP = ps.spendMicros.Divide(ps.pricedAmount)
		}
		var share float64
		if summary.TotalSpendMicros > 0 {
			share = round1(float64(ps.spendMicros) / float64(summary.TotalSpendMicros) * 100)
		}
		fPrice, ok := s.graph.Factor(p.ID, p.QUIDPrice, p.QUIDStock)
		if !ok || fPrice <= 0 {
			fPrice = 1
		}
		gName := ""
		if p.ProductGroupID != nil {
			gName = groupByID[*p.ProductGroupID].Name
		}
		topExpenses = append(topExpenses, domain.ProductExpenseStat{
			ProductID:          pid,
			ProductName:        p.Name,
			GroupName:          gName,
			PictureFileName:    p.PictureFileName,
			StockUnit:          unitByID[p.QUIDStock],
			PriceUnit:          unitByID[p.QUIDPrice],
			FactorPriceToStock: fPrice,
			TotalAmount:        round4(ps.totalAmount),
			SpendMicros:        ps.spendMicros,
			Spend:              ps.spendMicros.Float64(),
			AvgPriceMicros:     avgP,
			AvgPrice:           avgP.Float64(),
			PurchaseCount:      ps.purchaseCount,
			SharePercent:       share,
		})
	}
	sort.Slice(topExpenses, func(i, j int) bool {
		if topExpenses[i].SpendMicros != topExpenses[j].SpendMicros {
			return topExpenses[i].SpendMicros > topExpenses[j].SpendMicros
		}
		return strings.ToLower(topExpenses[i].ProductName) < strings.ToLower(topExpenses[j].ProductName)
	})
	if len(topExpenses) > 8 {
		topExpenses = topExpenses[:8]
	}

	topWasted := make([]domain.ProductWasteStat, 0, len(prodWaste))
	for pid, pw := range prodWaste {
		if pw.wasteCount == 0 {
			continue
		}
		p := prodByID[pid]
		spoilRate := 0.0
		if pw.consumedAmount > eps {
			spoilRate = round1(pw.wastedAmount / pw.consumedAmount * 100)
		}
		gName := ""
		if p.ProductGroupID != nil {
			gName = groupByID[*p.ProductGroupID].Name
		}
		topWasted = append(topWasted, domain.ProductWasteStat{
			ProductID:        pid,
			ProductName:      p.Name,
			GroupName:        gName,
			PictureFileName:  p.PictureFileName,
			StockUnit:        unitByID[p.QUIDStock],
			WastedAmount:     round4(pw.wastedAmount),
			ConsumedAmount:   round4(pw.consumedAmount),
			SpoilRatePercent: spoilRate,
			WasteValueMicros: pw.wasteMicros,
			WasteValue:       pw.wasteMicros.Float64(),
			WasteCount:       pw.wasteCount,
			CaloriesWasted:   math.Round(pw.caloriesWasted),
		})
	}
	sort.Slice(topWasted, func(i, j int) bool {
		if topWasted[i].WasteValueMicros != topWasted[j].WasteValueMicros {
			return topWasted[i].WasteValueMicros > topWasted[j].WasteValueMicros
		}
		if topWasted[i].WasteCount != topWasted[j].WasteCount {
			return topWasted[i].WasteCount > topWasted[j].WasteCount
		}
		if topWasted[i].SpoilRatePercent != topWasted[j].SpoilRatePercent {
			return topWasted[i].SpoilRatePercent > topWasted[j].SpoilRatePercent
		}
		return strings.ToLower(topWasted[i].ProductName) < strings.ToLower(topWasted[j].ProductName)
	})
	if len(topWasted) > 8 {
		topWasted = topWasted[:8]
	}

	mostConsumed := make([]domain.ProductConsumptionStat, 0, len(prodConsume))
	for pid, pc := range prodConsume {
		if pc.count == 0 {
			continue
		}
		p := prodByID[pid]
		gName := ""
		if p.ProductGroupID != nil {
			gName = groupByID[*p.ProductGroupID].Name
		}
		mostConsumed = append(mostConsumed, domain.ProductConsumptionStat{
			ProductID:           pid,
			ProductName:         p.Name,
			GroupName:           gName,
			PictureFileName:     p.PictureFileName,
			StockUnit:           unitByID[p.QUIDStock],
			AmountConsumed:      round4(pc.amount),
			ConsumeCount:        pc.count,
			ConsumedValueMicros: pc.valueMicros,
			ConsumedValue:       pc.valueMicros.Float64(),
			CaloriesConsumed:    math.Round(pc.caloriesConsumed),
		})
	}
	sort.Slice(mostConsumed, func(i, j int) bool {
		if mostConsumed[i].ConsumeCount != mostConsumed[j].ConsumeCount {
			return mostConsumed[i].ConsumeCount > mostConsumed[j].ConsumeCount
		}
		if mostConsumed[i].ConsumedValueMicros != mostConsumed[j].ConsumedValueMicros {
			return mostConsumed[i].ConsumedValueMicros > mostConsumed[j].ConsumedValueMicros
		}
		return strings.ToLower(mostConsumed[i].ProductName) < strings.ToLower(mostConsumed[j].ProductName)
	})
	if len(mostConsumed) > 8 {
		mostConsumed = mostConsumed[:8]
	}

	priceTrends := make([]domain.ProductPriceTrend, 0)
	for pid, pts := range priceSamplesByProd {
		if len(pts) < 2 {
			continue
		}
		sort.Slice(pts, func(i, j int) bool {
			if cmp := pts[i].date.Compare(pts[j].date); cmp != 0 {
				return cmp < 0
			}
			return pts[i].id < pts[j].id
		})
		// Locate points inside [from, to].
		firstInRange := -1
		lastInRange := -1
		for i, pt := range pts {
			if !pt.date.Before(from) && !pt.date.After(to) {
				if firstInRange == -1 {
					firstInRange = i
				}
				lastInRange = i
			}
		}
		if lastInRange == -1 {
			continue
		}
		baseIdx := firstInRange
		if firstInRange == lastInRange {
			// Single priced purchase inside the window: compare against the previous purchase.
			if firstInRange == 0 {
				continue
			}
			baseIdx = firstInRange - 1
		}
		firstPt := pts[baseIdx]
		latestPt := pts[lastInRange]
		if firstPt.micros <= 0 {
			continue
		}
		minP, maxP := firstPt.micros, firstPt.micros
		for i := baseIdx; i <= lastInRange; i++ {
			if pts[i].micros < minP {
				minP = pts[i].micros
			}
			if pts[i].micros > maxP {
				maxP = pts[i].micros
			}
		}
		changePct := round1((float64(latestPt.micros) - float64(firstPt.micros)) / float64(firstPt.micros) * 100)
		p := prodByID[pid]
		fPrice, ok := s.graph.Factor(p.ID, p.QUIDPrice, p.QUIDStock)
		if !ok || fPrice <= 0 {
			fPrice = 1
		}
		priceTrends = append(priceTrends, domain.ProductPriceTrend{
			ProductID:          pid,
			ProductName:        p.Name,
			PictureFileName:    p.PictureFileName,
			PriceUnit:          unitByID[p.QUIDPrice],
			FactorPriceToStock: fPrice,
			FirstPriceMicros:   firstPt.micros,
			FirstPrice:         firstPt.micros.Float64(),
			LatestPriceMicros:  latestPt.micros,
			LatestPrice:        latestPt.micros.Float64(),
			MinPriceMicros:     minP,
			MaxPriceMicros:     maxP,
			ChangePercent:      changePct,
			FirstDate:          firstPt.date,
			LatestDate:         latestPt.date,
			SampleCount:        lastInRange - baseIdx + 1,
		})
	}
	sort.Slice(priceTrends, func(i, j int) bool {
		ai, aj := math.Abs(priceTrends[i].ChangePercent), math.Abs(priceTrends[j].ChangePercent)
		if ai != aj {
			return ai > aj
		}
		if cmp := priceTrends[i].LatestDate.Compare(priceTrends[j].LatestDate); cmp != 0 {
			return cmp > 0
		}
		return strings.ToLower(priceTrends[i].ProductName) < strings.ToLower(priceTrends[j].ProductName)
	})
	if len(priceTrends) > 8 {
		priceTrends = priceTrends[:8]
	}

	topRecipes := make([]domain.RecipeActivityStat, 0, len(recipeAccs))
	for rid, ra := range recipeAccs {
		meta := recipeByID[rid]
		avgCost := ra.totalCostMicros.Divide(float64(ra.cookCount))
		topRecipes = append(topRecipes, domain.RecipeActivityStat{
			RecipeID:          rid,
			RecipeName:        meta.name,
			PictureFileName:   meta.picture,
			CookCount:         ra.cookCount,
			TotalCostMicros:   ra.totalCostMicros,
			TotalCost:         ra.totalCostMicros.Float64(),
			AvgCookCostMicros: avgCost,
			AvgCookCost:       avgCost.Float64(),
		})
	}
	sort.Slice(topRecipes, func(i, j int) bool {
		if topRecipes[i].CookCount != topRecipes[j].CookCount {
			return topRecipes[i].CookCount > topRecipes[j].CookCount
		}
		if topRecipes[i].TotalCostMicros != topRecipes[j].TotalCostMicros {
			return topRecipes[i].TotalCostMicros > topRecipes[j].TotalCostMicros
		}
		return strings.ToLower(topRecipes[i].RecipeName) < strings.ToLower(topRecipes[j].RecipeName)
	})
	if len(topRecipes) > 6 {
		topRecipes = topRecipes[:6]
	}

	return domain.KitchenAnalytics{
		Period:            period,
		From:              from,
		To:                to,
		Days:              days,
		HasPreviousPeriod: hasPrev,
		DueSoonDays:       dueSoonDays,
		Granularity:       granularity,
		Summary:           summary,
		Timeline:          timeline,
		Freshness:         freshBuckets,
		SpendByGroup:      spendByGroup,
		SpendByStore:      spendByStore,
		LocationStats:     locStats,
		TopExpenses:       topExpenses,
		TopWasted:         topWasted,
		MostConsumed:      mostConsumed,
		PriceTrends:       priceTrends,
		TopRecipes:        topRecipes,
	}, nil
}

func resolveAnalyticsRange(filter AnalyticsFilter, today plaindate.PlainDate) (period string, from, to plaindate.PlainDate, hasPrev bool, prevFrom, prevTo plaindate.PlainDate, err error) {
	if !filter.From.IsZero() || !filter.To.IsZero() {
		from = filter.From
		to = filter.To
		if to.IsZero() {
			to = today
		}
		if from.IsZero() {
			from = to.AddDays(-29)
		}
		if from.After(to) {
			return "", plaindate.PlainDate{}, plaindate.PlainDate{}, false, plaindate.PlainDate{}, plaindate.PlainDate{}, domain.InvalidInput("from date must not be after to date")
		}
		days := from.DaysUntil(to) + 1
		prevTo = from.AddDays(-1)
		prevFrom = prevTo.AddDays(-(days - 1))
		return "custom", from, to, true, prevFrom, prevTo, nil
	}

	p := strings.ToLower(strings.TrimSpace(filter.Period))
	switch p {
	case "", "30d":
		from = today.AddDays(-29)
		to = today
		prevTo = from.AddDays(-1)
		prevFrom = prevTo.AddDays(-29)
		return "30d", from, to, true, prevFrom, prevTo, nil
	case "90d":
		from = today.AddDays(-89)
		to = today
		prevTo = from.AddDays(-1)
		prevFrom = prevTo.AddDays(-89)
		return "90d", from, to, true, prevFrom, prevTo, nil
	case "365d":
		from = today.AddDays(-364)
		to = today
		prevTo = from.AddDays(-1)
		prevFrom = prevTo.AddDays(-364)
		return "365d", from, to, true, prevFrom, prevTo, nil
	case "all":
		return "all", plaindate.PlainDate{}, today, false, plaindate.PlainDate{}, plaindate.PlainDate{}, nil
	default:
		return "", plaindate.PlainDate{}, plaindate.PlainDate{}, false, plaindate.PlainDate{}, plaindate.PlainDate{}, domain.InvalidInput("invalid period: expected 30d, 90d, 365d, or all")
	}
}

func effectiveLedgerDate(txType domain.TransactionType, purchStr, usedStr sql.NullString, createdAt string) plaindate.PlainDate {
	switch txType {
	case domain.TxPurchase, domain.TxSelfProduction:
		if purchStr.Valid && purchStr.String != "" {
			if d, err := plaindate.Parse(purchStr.String); err == nil {
				return d
			}
		}
	case domain.TxConsume:
		if usedStr.Valid && usedStr.String != "" {
			if d, err := plaindate.Parse(usedStr.String); err == nil {
				return d
			}
		}
	}
	if len(createdAt) >= 10 {
		if d, err := plaindate.Parse(createdAt[:10]); err == nil {
			return d
		}
	}
	return plaindate.PlainDate{}
}

func buildAnalyticsBuckets(from, to plaindate.PlainDate) (string, []domain.AnalyticsTimeBucket, map[string]int) {
	days := from.DaysUntil(to) + 1
	gran := "week"
	if days > 760 {
		gran = "quarter"
	} else if days > 95 {
		gran = "month"
	}

	var buckets []domain.AnalyticsTimeBucket
	idx := make(map[string]int)

	switch gran {
	case "week":
		cur := mondayOf(from)
		for !cur.After(to) {
			end := cur.AddDays(6)
			startClamped := cur
			if startClamped.Before(from) {
				startClamped = from
			}
			endClamped := end
			if endClamped.After(to) {
				endClamped = to
			}
			key := bucketKeyFor(cur, gran)
			idx[key] = len(buckets)
			buckets = append(buckets, domain.AnalyticsTimeBucket{
				Key:       key,
				StartDate: startClamped,
				EndDate:   endClamped,
			})
			cur = cur.AddDays(7)
		}
	case "month":
		y, m := from.Year(), from.Month()
		for {
			start, _ := plaindate.New(y, m, 1)
			if start.After(to) {
				break
			}
			nextY, nextM := y, m+1
			if nextM > time.December {
				nextY++
				nextM = time.January
			}
			nextStart, _ := plaindate.New(nextY, nextM, 1)
			end := nextStart.AddDays(-1)
			startClamped := start
			if startClamped.Before(from) {
				startClamped = from
			}
			endClamped := end
			if endClamped.After(to) {
				endClamped = to
			}
			key := bucketKeyFor(start, gran)
			idx[key] = len(buckets)
			buckets = append(buckets, domain.AnalyticsTimeBucket{
				Key:       key,
				StartDate: startClamped,
				EndDate:   endClamped,
			})
			y, m = nextY, nextM
		}
	case "quarter":
		y := from.Year()
		q := (int(from.Month())-1)/3 + 1
		for {
			startMonth := time.Month((q-1)*3 + 1)
			start, _ := plaindate.New(y, startMonth, 1)
			if start.After(to) {
				break
			}
			nextY, nextQ := y, q+1
			if nextQ > 4 {
				nextY++
				nextQ = 1
			}
			nextStart, _ := plaindate.New(nextY, time.Month((nextQ-1)*3+1), 1)
			end := nextStart.AddDays(-1)
			startClamped := start
			if startClamped.Before(from) {
				startClamped = from
			}
			endClamped := end
			if endClamped.After(to) {
				endClamped = to
			}
			key := bucketKeyFor(start, gran)
			idx[key] = len(buckets)
			buckets = append(buckets, domain.AnalyticsTimeBucket{
				Key:       key,
				StartDate: startClamped,
				EndDate:   endClamped,
			})
			y, q = nextY, nextQ
		}
	}

	return gran, buckets, idx
}

func mondayOf(d plaindate.PlainDate) plaindate.PlainDate {
	wd := int(d.Weekday()) // Sunday=0, Monday=1, ..., Saturday=6
	offset := (wd + 6) % 7
	return d.AddDays(-offset)
}

func bucketKeyFor(d plaindate.PlainDate, gran string) string {
	switch gran {
	case "week":
		return mondayOf(d).String()
	case "month":
		return fmt.Sprintf("%04d-%02d", d.Year(), int(d.Month()))
	case "quarter":
		q := (int(d.Month())-1)/3 + 1
		return fmt.Sprintf("%04d-Q%d", d.Year(), q)
	default:
		return d.String()
	}
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
