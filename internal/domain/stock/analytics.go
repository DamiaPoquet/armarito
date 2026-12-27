package stock

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

// OverviewFilter filters the Stock Overview view.
type OverviewFilter struct {
	LocationID        *int64
	ProductGroupID    *int64
	IncludeOutOfStock bool
	DueSoonDays       int
	Query             string
}

// GetOverview computes the current stock overview across all active products in a fast
// in-memory aggregation pass (handling parent/child hierarchies & unit conversions).
func (s *Service) GetOverview(ctx context.Context, filter OverviewFilter) ([]domain.StockOverviewItem, error) {
	if filter.DueSoonDays <= 0 {
		if s.auth != nil {
			filter.DueSoonDays = s.auth.GetSettingInt(ctx, "stock_due_soon_days", 5)
		} else {
			filter.DueSoonDays = 5
		}
	}

	// Reuse the cached overview between changes so repeated reads avoid rescanning all batches.
	today := s.today()
	if filter.LocationID == nil && s.events != nil {
		curVer := s.events.Version()
		s.cacheMu.RLock()
		hit := s.cacheVer == curVer && s.cacheToday.Compare(today) == 0 && s.cacheDueDay == filter.DueSoonDays && s.cacheItems != nil
		var cached []domain.StockOverviewItem
		if hit {
			cached = s.cacheItems
		}
		s.cacheMu.RUnlock()
		if hit {
			return filterOverviewItems(cached, filter), nil
		}

		all, err := s.computeOverview(ctx, OverviewFilter{
			IncludeOutOfStock: true,
			DueSoonDays:       filter.DueSoonDays,
		})
		if err != nil {
			return nil, err
		}
		s.cacheMu.Lock()
		s.cacheVer = curVer
		s.cacheToday = today
		s.cacheDueDay = filter.DueSoonDays
		s.cacheItems = all
		s.cacheMu.Unlock()
		return filterOverviewItems(all, filter), nil
	}

	return s.computeOverview(ctx, filter)
}

func filterOverviewItems(all []domain.StockOverviewItem, filter OverviewFilter) []domain.StockOverviewItem {
	qLower := strings.ToLower(strings.TrimSpace(filter.Query))
	out := make([]domain.StockOverviewItem, 0, len(all))
	for _, it := range all {
		if filter.ProductGroupID != nil && *filter.ProductGroupID > 0 {
			if it.Product.ProductGroupID == nil || *it.Product.ProductGroupID != *filter.ProductGroupID {
				continue
			}
		}
		if qLower != "" && !strings.Contains(strings.ToLower(it.Product.Name), qLower) && !strings.Contains(strings.ToLower(it.Product.Description), qLower) {
			continue
		}
		if !filter.IncludeOutOfStock && it.AmountAggregated <= eps && !it.IsBelowMinStock {
			continue
		}
		out = append(out, it)
	}
	return out
}

func (s *Service) computeOverview(ctx context.Context, filter OverviewFilter) ([]domain.StockOverviewItem, error) {

	r := s.store.Reader()

	// 1. Load active products.
	products, err := s.catalog.ListProducts(ctx, false)
	if err != nil {
		return nil, err
	}
	prodByID := make(map[int64]domain.Product, len(products))
	childrenByParent := make(map[int64][]int64)
	for _, p := range products {
		prodByID[p.ID] = p
		if p.ParentProductID != nil {
			childrenByParent[*p.ParentProductID] = append(childrenByParent[*p.ParentProductID], p.ID)
		}
	}

	// 2. Load lookup maps for units, locations, groups.
	units, _ := s.catalog.ListQuantityUnits(ctx, true)
	unitByID := make(map[int64]domain.QuantityUnit, len(units))
	for _, u := range units {
		unitByID[u.ID] = u
	}
	locs, _ := s.catalog.ListLocations(ctx, true)
	locByID := make(map[int64]domain.Location, len(locs))
	for _, l := range locs {
		locByID[l.ID] = l
	}
	groups, _ := s.catalog.ListProductGroups(ctx, true)
	groupByID := make(map[int64]domain.ProductGroup, len(groups))
	for _, g := range groups {
		groupByID[g.ID] = g
	}

	// 3. Load shopping list presence map.
	onShopList := map[int64]bool{}
	sRows, err := r.QueryContext(ctx, `SELECT DISTINCT product_id FROM shopping_list_items WHERE product_id IS NOT NULL AND done = 0`)
	if err == nil {
		for sRows.Next() {
			var pid int64
			if err := sRows.Scan(&pid); err == nil {
				onShopList[pid] = true
			}
		}
		_ = sRows.Close()
	}

	// 4. Sum all active pantry batches in one pass.
	type ownAgg struct {
		amount       float64
		amountOpened float64
		nextDue      *plaindate.PlainDate
		valueMicros  money.Micros
		hasLocMatch  bool
		locations    map[string]struct{}
	}
	aggByProd := make(map[int64]*ownAgg, len(products))

	lRows, err := r.QueryContext(ctx, `
		SELECT product_id, location_id, amount, best_before_date, price_micros, opened
		FROM stock_lots
	`)
	if err != nil {
		return nil, err
	}
	for lRows.Next() {
		var pid, locID int64
		var amt float64
		var dueStr sql.NullString
		var price sql.NullInt64
		var opened int
		if err := lRows.Scan(&pid, &locID, &amt, &dueStr, &price, &opened); err != nil {
			_ = lRows.Close()
			return nil, err
		}
		if filter.LocationID != nil && *filter.LocationID > 0 && locID != *filter.LocationID {
			continue
		}
		a := aggByProd[pid]
		if a == nil {
			a = &ownAgg{}
			aggByProd[pid] = a
		}
		a.hasLocMatch = true
		a.amount += amt
		if amt > eps {
			if name := locByID[locID].Name; name != "" {
				if a.locations == nil {
					a.locations = make(map[string]struct{})
				}
				a.locations[name] = struct{}{}
			}
		}
		if opened == 1 {
			a.amountOpened += amt
		}
		if price.Valid {
			a.valueMicros += money.Micros(price.Int64).Multiply(amt)
		}
		if dueStr.Valid && dueStr.String != "" {
			if d, err := plaindate.Parse(dueStr.String); err == nil {
				if a.nextDue == nil || d.Before(*a.nextDue) {
					cp := d
					a.nextDue = &cp
				}
			}
		}
	}
	_ = lRows.Close()

	// Resolve actual storage locations over each product's child hierarchy once.
	// Lot locations have already been scoped by LocationID above, so cached and
	// filtered overview results retain the same location semantics.
	locationsByProd := make(map[int64][]string, len(products))
	var actualLocations func(pid int64, visiting map[int64]bool) []string
	actualLocations = func(pid int64, visiting map[int64]bool) []string {
		if cached, ok := locationsByProd[pid]; ok {
			return cached
		}
		if visiting[pid] {
			return nil
		}
		visiting[pid] = true
		set := make(map[string]struct{})
		if own := aggByProd[pid]; own != nil {
			for name := range own.locations {
				set[name] = struct{}{}
			}
		}
		for _, childID := range childrenByParent[pid] {
			for _, name := range actualLocations(childID, visiting) {
				set[name] = struct{}{}
			}
		}
		delete(visiting, pid)
		result := make([]string, 0, len(set))
		for name := range set {
			result = append(result, name)
		}
		sort.Strings(result)
		locationsByProd[pid] = result
		return result
	}

	// Helper to compute recursive aggregated amounts & min stock for parent products.
	var computeAgg func(pid int64, visited map[int64]bool) (amt, opened, minStock float64, nextDue *plaindate.PlainDate, val money.Micros, hasChild bool)
	computeAgg = func(pid int64, visited map[int64]bool) (float64, float64, float64, *plaindate.PlainDate, money.Micros, bool) {
		if visited[pid] {
			return 0, 0, 0, nil, 0, false
		}
		visited[pid] = true
		p, ok := prodByID[pid]
		if !ok {
			return 0, 0, 0, nil, 0, false
		}
		var totalAmt, totalOpened float64
		totalMin := p.MinStockAmount
		var bestDue *plaindate.PlainDate
		var totalVal money.Micros
		if a := aggByProd[pid]; a != nil {
			totalAmt = a.amount
			totalOpened = a.amountOpened
			bestDue = a.nextDue
			totalVal = a.valueMicros
		}

		children := childrenByParent[pid]
		for _, cid := range children {
			cProd, ok := prodByID[cid]
			if !ok {
				continue
			}
			cAmt, cOpen, cMin, cDue, cVal, _ := computeAgg(cid, visited)
			factor := 1.0
			if cProd.QUIDStock != p.QUIDStock {
				if f, ok := s.graph.Factor(cProd.ID, cProd.QUIDStock, p.QUIDStock); ok {
					factor = f
				}
			}
			totalAmt += cAmt * factor
			totalOpened += cOpen * factor
			totalVal += cVal
			if p.CumulateMinStockOfChildren {
				totalMin += cMin * factor
			}
			if cDue != nil && (bestDue == nil || cDue.Before(*bestDue)) {
				cp := *cDue
				bestDue = &cp
			}
		}
		return totalAmt, totalOpened, totalMin, bestDue, totalVal, len(children) > 0
	}

	today := s.today()
	qLower := strings.ToLower(strings.TrimSpace(filter.Query))
	out := make([]domain.StockOverviewItem, 0, len(products))

	for _, p := range products {
		if p.HideOnStockOverview {
			continue
		}
		if filter.ProductGroupID != nil && *filter.ProductGroupID > 0 {
			if p.ProductGroupID == nil || *p.ProductGroupID != *filter.ProductGroupID {
				continue
			}
		}
		if qLower != "" && !strings.Contains(strings.ToLower(p.Name), qLower) && !strings.Contains(strings.ToLower(p.Description), qLower) {
			continue
		}

		own := aggByProd[p.ID]
		ownAmt, ownOpen := 0.0, 0.0
		var aggAmt, aggOpen, effMin float64
		var nextDue *plaindate.PlainDate
		var totalVal money.Micros
		var hasChildren bool
		if own != nil {
			ownAmt = own.amount
			ownOpen = own.amountOpened
		}
		if len(childrenByParent[p.ID]) == 0 {
			// Zero-allocation fast path for leaf products (common case).
			aggAmt = ownAmt
			aggOpen = ownOpen
			effMin = p.MinStockAmount
			if own != nil {
				nextDue = own.nextDue
				totalVal = own.valueMicros
			}
		} else {
			aggAmt, aggOpen, effMin, nextDue, totalVal, hasChildren = computeAgg(p.ID, map[int64]bool{})
		}

		if filter.LocationID != nil && *filter.LocationID > 0 && aggAmt <= eps {
			continue
		}

		// Determine effective stock for min-stock check (respecting treat_opened_as_out_of_stock).
		effectiveAmt := aggAmt
		if p.TreatOpenedAsOutOfStock {
			effectiveAmt = aggAmt - aggOpen
		}
		isBelowMin := effMin > 0 && effectiveAmt+eps < effMin

		if !filter.IncludeOutOfStock && aggAmt <= eps && !isBelowMin {
			continue
		}

		freshness := domain.FreshnessNone
		var daysUntil *int
		if aggAmt > eps && nextDue != nil {
			d := today.DaysUntil(*nextDue)
			daysUntil = &d
			switch {
			case d < 0 && p.DueType == domain.DueTypeExpiration:
				freshness = domain.FreshnessExpired
			case d < 0:
				freshness = domain.FreshnessOverdue
			case d <= filter.DueSoonDays:
				freshness = domain.FreshnessDueSoon
			default:
				freshness = domain.FreshnessFresh
			}
		}

		groupName := ""
		if p.ProductGroupID != nil {
			groupName = groupByID[*p.ProductGroupID].Name
		}

		out = append(out, domain.StockOverviewItem{
			ProductID:              p.ID,
			Product:                p,
			StockUnit:              unitByID[p.QUIDStock],
			LocationName:           locByID[p.LocationID].Name,
			ActualLocations:        actualLocations(p.ID, map[int64]bool{}),
			GroupName:              groupName,
			Amount:                 round4(ownAmt),
			AmountAggregated:       round4(aggAmt),
			AmountOpened:           round4(ownOpen),
			AmountOpenedAggregated: round4(aggOpen),
			EffectiveMinStock:      round4(effMin),
			IsAggregated:           hasChildren && math.Abs(aggAmt-ownAmt) > eps,
			IsBelowMinStock:        isBelowMin,
			OnShoppingList:         onShopList[p.ID],
			NextDueDate:            nextDue,
			DaysUntilDue:           daysUntil,
			Freshness:              freshness,
			EstimatedValueMicros:   totalVal,
			EstimatedValue:         totalVal.Float64(),
		})
	}

	// Sort: expired/overdue/due soon first, then by nearest due date, then name.
	sort.Slice(out, func(i, j int) bool {
		ri, rj := freshnessRank(out[i].Freshness), freshnessRank(out[j].Freshness)
		if ri != rj {
			return ri < rj
		}
		if out[i].NextDueDate != nil && out[j].NextDueDate != nil {
			if cmp := out[i].NextDueDate.Compare(*out[j].NextDueDate); cmp != 0 {
				return cmp < 0
			}
		}
		return strings.ToLower(out[i].Product.Name) < strings.ToLower(out[j].Product.Name)
	})

	return out, nil
}

func freshnessRank(f domain.FreshnessStatus) int {
	switch f {
	case domain.FreshnessExpired:
		return 0
	case domain.FreshnessOverdue:
		return 1
	case domain.FreshnessDueSoon:
		return 2
	case domain.FreshnessFresh:
		return 3
	default:
		return 4
	}
}

// GetVolatile returns due-soon, overdue, expired, and below-min-stock products.
func (s *Service) GetVolatile(ctx context.Context, dueSoonDays int) (domain.VolatileStock, error) {
	if dueSoonDays <= 0 {
		if s.auth != nil {
			dueSoonDays = s.auth.GetSettingInt(ctx, "stock_due_soon_days", 5)
		} else {
			dueSoonDays = 5
		}
	}
	items, err := s.GetOverview(ctx, OverviewFilter{
		IncludeOutOfStock: true,
		DueSoonDays:       dueSoonDays,
	})
	if err != nil {
		return domain.VolatileStock{}, err
	}

	// Map shopping list amounts in stock unit for missing items.
	shopAmtByProd := s.shoppingListAmountsInStockUnit(ctx)

	res := domain.VolatileStock{
		DueSoonDays: dueSoonDays,
		DueProducts: []domain.StockOverviewItem{},
		Overdue:     []domain.StockOverviewItem{},
		Expired:     []domain.StockOverviewItem{},
		Missing:     []domain.MissingProductItem{},
	}

	for _, it := range items {
		switch it.Freshness {
		case domain.FreshnessDueSoon:
			res.DueProducts = append(res.DueProducts, it)
		case domain.FreshnessOverdue:
			res.Overdue = append(res.Overdue, it)
		case domain.FreshnessExpired:
			res.Expired = append(res.Expired, it)
		}
		if it.IsBelowMinStock {
			cur := it.AmountAggregated
			if it.Product.TreatOpenedAsOutOfStock {
				cur = it.AmountAggregated - it.AmountOpenedAggregated
			}
			missing := math.Max(0, it.EffectiveMinStock-cur)
			if missing > eps {
				res.Missing = append(res.Missing, domain.MissingProductItem{
					ProductID:       it.ProductID,
					ProductName:     it.Product.Name,
					StockUnit:       it.StockUnit,
					CurrentAmount:   round4(cur),
					MinStockAmount:  round4(it.EffectiveMinStock),
					AmountMissing:   round4(missing),
					OnShoppingList:  round4(shopAmtByProd[it.ProductID]),
					IsPartlyInStock: cur > eps,
				})
			}
		}
	}
	return res, nil
}

// GetProductDetails returns rich product info, active lots, pricing analytics, and spoil rate.
func (s *Service) GetProductDetails(ctx context.Context, productID int64) (domain.ProductDetails, error) {
	prod, err := s.catalog.GetProduct(ctx, productID)
	if err != nil {
		return domain.ProductDetails{}, err
	}
	barcodes, err := s.catalog.ListProductBarcodes(ctx, productID)
	if err != nil {
		return domain.ProductDetails{}, err
	}
	quStock, _ := s.catalog.GetQuantityUnit(ctx, prod.QUIDStock)
	quPurchase, _ := s.catalog.GetQuantityUnit(ctx, prod.QUIDPurchase)
	quConsume, _ := s.catalog.GetQuantityUnit(ctx, prod.QUIDConsume)
	quPrice, _ := s.catalog.GetQuantityUnit(ctx, prod.QUIDPrice)
	defLoc, _ := s.catalog.GetLocation(ctx, prod.LocationID)

	lots, err := s.ListProductLots(ctx, productID)
	if err != nil {
		return domain.ProductDetails{}, err
	}

	var ownAmt, ownOpen float64
	var nextDue *plaindate.PlainDate
	var oldestPrice, currentPrice *money.Micros
	for _, l := range lots {
		ownAmt += l.Amount
		if l.Opened {
			ownOpen += l.Amount
		}
		if l.BestBeforeDate != nil && (nextDue == nil || l.BestBeforeDate.Before(*nextDue)) {
			cp := *l.BestBeforeDate
			nextDue = &cp
		}
		if l.PriceMicros != nil {
			if oldestPrice == nil {
				cp := *l.PriceMicros
				oldestPrice = &cp
			}
			cp := *l.PriceMicros
			currentPrice = &cp
		}
	}

	// Child aggregation check
	var childCount int
	_ = s.store.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE parent_product_id = ? AND active = 1`, productID).Scan(&childCount)
	aggAmt := ownAmt
	if childCount > 0 {
		if ov, err := s.GetOverview(ctx, OverviewFilter{IncludeOutOfStock: true}); err == nil {
			for _, it := range ov {
				if it.ProductID == productID {
					aggAmt = it.AmountAggregated
					break
				}
			}
		}
	}

	// Historical pricing, last purchased/used, spoil rate, avg shelf life from stock_ledger
	r := s.store.Reader()
	var lastPurchStr, lastUsedStr sql.NullString
	_ = r.QueryRowContext(ctx, `SELECT MAX(purchased_date) FROM stock_ledger WHERE product_id = ? AND transaction_type = 'purchase' AND undone = 0`, productID).Scan(&lastPurchStr)
	_ = r.QueryRowContext(ctx, `SELECT MAX(used_date) FROM stock_ledger WHERE product_id = ? AND transaction_type = 'consume' AND undone = 0`, productID).Scan(&lastUsedStr)

	var lastPurch, lastUsed *plaindate.PlainDate
	if lastPurchStr.Valid && lastPurchStr.String != "" {
		if d, err := plaindate.Parse(lastPurchStr.String); err == nil {
			lastPurch = &d
		}
	}
	if lastUsedStr.Valid && lastUsedStr.String != "" {
		if d, err := plaindate.Parse(lastUsedStr.String); err == nil {
			lastUsed = &d
		}
	}

	var lastPriceMicros, avgPriceMicros *money.Micros
	var lp sql.NullInt64
	if err := r.QueryRowContext(ctx, `SELECT price_micros FROM stock_ledger WHERE product_id = ? AND transaction_type = 'purchase' AND price_micros IS NOT NULL AND undone = 0 ORDER BY purchased_date DESC, id DESC LIMIT 1`, productID).Scan(&lp); err == nil && lp.Valid {
		m := money.Micros(lp.Int64)
		lastPriceMicros = &m
	}
	var avgP sql.NullFloat64
	if err := r.QueryRowContext(ctx, `SELECT AVG(price_micros) FROM stock_ledger WHERE product_id = ? AND transaction_type = 'purchase' AND price_micros IS NOT NULL AND undone = 0`, productID).Scan(&avgP); err == nil && avgP.Valid {
		m := money.Micros(math.Round(avgP.Float64))
		avgPriceMicros = &m
	}

	var totalConsumed, totalSpoiled float64
	_ = r.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(ABS(amount)), 0),
		       COALESCE(SUM(CASE WHEN spoiled = 1 THEN ABS(amount) ELSE 0 END), 0)
		FROM stock_ledger
		WHERE product_id = ? AND transaction_type = 'consume' AND undone = 0
	`, productID).Scan(&totalConsumed, &totalSpoiled)
	spoilRate := 0.0
	if totalConsumed > eps {
		spoilRate = math.Round((totalSpoiled/totalConsumed)*10000) / 100
	}

	var avgShelfDays sql.NullFloat64
	_ = r.QueryRowContext(ctx, `
		SELECT AVG(julianday(best_before_date) - julianday(purchased_date))
		FROM stock_ledger
		WHERE product_id = ? AND transaction_type = 'purchase' AND best_before_date IS NOT NULL AND purchased_date IS NOT NULL AND undone = 0
	`, productID).Scan(&avgShelfDays)

	fPurch, ok := s.graph.Factor(prod.ID, prod.QUIDPurchase, prod.QUIDStock)
	if !ok {
		fPurch = 1
	}
	fPrice, ok := s.graph.Factor(prod.ID, prod.QUIDPrice, prod.QUIDStock)
	if !ok {
		fPrice = 1
	}

	return domain.ProductDetails{
		Product:               prod,
		Barcodes:              barcodes,
		StockUnit:             quStock,
		PurchaseUnit:          quPurchase,
		ConsumeUnit:           quConsume,
		PriceUnit:             quPrice,
		DefaultLocation:       defLoc,
		Lots:                  lots,
		StockAmount:           round4(ownAmt),
		StockAmountAggregated: round4(aggAmt),
		StockAmountOpened:     round4(ownOpen),
		NextDueDate:           nextDue,
		LastPurchased:         lastPurch,
		LastUsed:              lastUsed,
		LastPriceMicros:       lastPriceMicros,
		LastPrice:             money.ToFloatPtr(lastPriceMicros),
		AvgPriceMicros:        avgPriceMicros,
		AvgPrice:              money.ToFloatPtr(avgPriceMicros),
		CurrentPriceMicros:    currentPrice,
		CurrentPrice:          money.ToFloatPtr(currentPrice),
		OldestPriceMicros:     oldestPrice,
		OldestPrice:           money.ToFloatPtr(oldestPrice),
		AverageShelfLifeDays:  math.Round(avgShelfDays.Float64*10) / 10,
		SpoilRatePercent:      spoilRate,
		HasChildren:           childCount > 0,
		FactorPurchaseToStock: fPurch,
		FactorPriceToStock:    fPrice,
	}, nil
}

// ListProductLots returns all active batches for a product, opened and soonest-to-expire first.
func (s *Service) ListProductLots(ctx context.Context, productID int64) ([]domain.StockLot, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT sl.id, sl.lot_uid, sl.product_id, sl.location_id, l.name, sl.shopping_location_id, sl.amount,
		       sl.best_before_date, sl.purchased_date, sl.price_micros, sl.opened, sl.opened_date, sl.note, sl.created_at
		FROM stock_lots sl
		JOIN locations l ON l.id = sl.location_id
		WHERE sl.product_id = ?
		ORDER BY sl.opened DESC, COALESCE(sl.best_before_date, '9999-12-31') ASC, sl.purchased_date ASC, sl.id ASC
	`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.StockLot{}
	for rows.Next() {
		l, err := scanLot(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetLot returns a single lot by ID.
func (s *Service) GetLot(ctx context.Context, lotID int64) (domain.StockLot, error) {
	return loadLotByIDTx(ctx, s.store.Reader(), lotID)
}

// GetPriceHistory returns chronological purchase price history for a product.
func (s *Service) GetPriceHistory(ctx context.Context, productID int64) ([]domain.PricePoint, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT l.purchased_date, l.price_micros, l.shopping_location_id, COALESCE(sl.name, '')
		FROM stock_ledger l
		LEFT JOIN shopping_locations sl ON sl.id = l.shopping_location_id
		WHERE l.product_id = ? AND l.transaction_type = 'purchase' AND l.price_micros IS NOT NULL AND l.undone = 0
		ORDER BY l.purchased_date ASC, l.id ASC
	`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.PricePoint{}
	for rows.Next() {
		var dStr, storeName string
		var pm int64
		var slID sql.NullInt64
		if err := rows.Scan(&dStr, &pm, &slID, &storeName); err != nil {
			return nil, err
		}
		d, err := plaindate.Parse(dStr)
		if err != nil {
			continue
		}
		m := money.Micros(pm)
		pp := domain.PricePoint{
			Date:        d,
			PriceMicros: m,
			UnitPrice:   m.Float64(),
			StoreName:   storeName,
		}
		if slID.Valid {
			v := slID.Int64
			pp.ShoppingLocationID = &v
		}
		out = append(out, pp)
	}
	return out, rows.Err()
}

// LedgerFilter filters the stock audit ledger with cursor pagination.
type LedgerFilter struct {
	ProductID     *int64
	TransactionID string
	IncludeUndone bool
	BeforeID      int64 // Cursor
	Limit         int
}

// ListLedger returns reverse-chronological stock ledger entries with cursor pagination.
func (s *Service) ListLedger(ctx context.Context, f LedgerFilter) ([]domain.StockLedgerEntry, int64, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	sb := strings.Builder{}
	sb.WriteString(`
		SELECT l.id, l.transaction_id, l.correlation_id, l.lot_uid, l.product_id, p.name,
		       l.location_id, l.shopping_location_id, l.recipe_id, l.user_id, l.transaction_type, l.amount,
		       l.best_before_date, l.purchased_date, l.used_date, l.opened_date, l.price_micros,
		       l.spoiled, l.note, l.undone, l.undone_at, l.created_at
		FROM stock_ledger l
		JOIN products p ON p.id = l.product_id
		WHERE 1=1
	`)
	var args []any
	if f.ProductID != nil && *f.ProductID > 0 {
		sb.WriteString(` AND l.product_id = ?`)
		args = append(args, *f.ProductID)
	}
	if strings.TrimSpace(f.TransactionID) != "" {
		sb.WriteString(` AND l.transaction_id = ?`)
		args = append(args, strings.TrimSpace(f.TransactionID))
	}
	if !f.IncludeUndone {
		sb.WriteString(` AND l.undone = 0`)
	}
	if f.BeforeID > 0 {
		sb.WriteString(` AND l.id < ?`)
		args = append(args, f.BeforeID)
	}
	sb.WriteString(` ORDER BY l.id DESC LIMIT ?`)
	args = append(args, limit+1)

	rows, err := s.store.Reader().QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []domain.StockLedgerEntry{}
	for rows.Next() {
		e, err := scanLedgerRow(rows, true)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	var nextCursor int64
	if len(out) > limit {
		nextCursor = out[limit-1].ID
		out = out[:limit]
	}
	return out, nextCursor, nil
}

// shoppingListAmountsInStockUnit aggregates open shopping list item quantities per product in stock QU.
func (s *Service) shoppingListAmountsInStockUnit(ctx context.Context) map[int64]float64 {
	res := map[int64]float64{}
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT sli.product_id, sli.amount, COALESCE(sli.qu_id, p.qu_id_stock), p.qu_id_stock
		FROM shopping_list_items sli
		JOIN products p ON p.id = sli.product_id
		WHERE sli.product_id IS NOT NULL AND sli.done = 0
	`)
	if err != nil {
		return res
	}
	defer rows.Close()
	for rows.Next() {
		var pid, quID, stockQU int64
		var amt float64
		if err := rows.Scan(&pid, &amt, &quID, &stockQU); err != nil {
			continue
		}
		factor, ok := s.graph.Factor(pid, quID, stockQU)
		if !ok {
			factor = 1
		}
		res[pid] += amt * factor
	}
	return res
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
