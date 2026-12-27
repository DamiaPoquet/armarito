package mealplan

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/recipes"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

const eps = 1e-6

// Service manages meal-plan sections, scheduled meals, and weekly ingredient rollups.
type Service struct {
	store    *db.Store
	catalog  *catalog.Service
	stock    *stock.Service
	recipes  *recipes.Service
	shopping *shopping.Service
	graph    *unitgraph.Graph
	events   *events.Hub
}

func NewService(store *db.Store, cat *catalog.Service, stk *stock.Service, rec *recipes.Service, shop *shopping.Service, graph *unitgraph.Graph, hub *events.Hub) *Service {
	return &Service{
		store:    store,
		catalog:  cat,
		stock:    stk,
		recipes:  rec,
		shopping: shop,
		graph:    graph,
		events:   hub,
	}
}

func (s *Service) publish(topic string, payload any) {
	if s.events != nil {
		s.events.Publish(topic, payload)
	}
}

// ============================================================================
// SECTIONS
// ============================================================================

type SectionInput struct {
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
	TimeInfo  string `json:"time_info"`
}

func (s *Service) ListSections(ctx context.Context) ([]domain.MealPlanSection, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `SELECT id, name, sort_order, time_info FROM meal_plan_sections ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MealPlanSection{}
	for rows.Next() {
		var sec domain.MealPlanSection
		if err := rows.Scan(&sec.ID, &sec.Name, &sec.SortOrder, &sec.TimeInfo); err != nil {
			return nil, err
		}
		out = append(out, sec)
	}
	return out, rows.Err()
}

func (s *Service) CreateSection(ctx context.Context, in SectionInput) (domain.MealPlanSection, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.MealPlanSection{}, domain.InvalidInput("section name is required")
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO meal_plan_sections (name, sort_order, time_info) VALUES (?, ?, ?)`, name, in.SortOrder, strings.TrimSpace(in.TimeInfo))
		if err != nil {
			return domain.MapSQLiteError(err, "create meal plan section")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.MealPlanSection{}, err
	}
	return domain.MealPlanSection{ID: id, Name: name, SortOrder: in.SortOrder, TimeInfo: strings.TrimSpace(in.TimeInfo)}, nil
}

func (s *Service) UpdateSection(ctx context.Context, id int64, in SectionInput) (domain.MealPlanSection, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.MealPlanSection{}, domain.InvalidInput("section name is required")
	}
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE meal_plan_sections SET name = ?, sort_order = ?, time_info = ? WHERE id = ?`, name, in.SortOrder, strings.TrimSpace(in.TimeInfo), id)
		if err != nil {
			return domain.MapSQLiteError(err, "update meal plan section")
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("meal_plan_section", id)
		}
		return nil
	})
	if err != nil {
		return domain.MealPlanSection{}, err
	}
	return domain.MealPlanSection{ID: id, Name: name, SortOrder: in.SortOrder, TimeInfo: strings.TrimSpace(in.TimeInfo)}, nil
}

func (s *Service) DeleteSection(ctx context.Context, id int64) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM meal_plan_sections WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("meal_plan_section", id)
		}
		return nil
	})
}

// ============================================================================
// ENTRIES
// ============================================================================

type EntryInput struct {
	Day            plaindate.PlainDate      `json:"day"`
	SectionID      *int64                   `json:"section_id"`
	EntryType      domain.MealPlanEntryType `json:"entry_type"`
	RecipeID       *int64                   `json:"recipe_id"`
	RecipeServings *float64                 `json:"recipe_servings"`
	ProductID      *int64                   `json:"product_id"`
	ProductAmount  *float64                 `json:"product_amount"`
	ProductQUID    *int64                   `json:"product_qu_id"`
	Note           string                   `json:"note"`
	Done           *bool                    `json:"done,omitempty"`
}

func (s *Service) CreateEntry(ctx context.Context, in EntryInput) (domain.MealPlanEntry, error) {
	if in.Day.IsZero() {
		return domain.MealPlanEntry{}, domain.InvalidInput("day (YYYY-MM-DD) is required")
	}
	switch in.EntryType {
	case domain.MealPlanTypeRecipe:
		if in.RecipeID == nil || *in.RecipeID <= 0 {
			return domain.MealPlanEntry{}, domain.InvalidInput("recipe_id is required for recipe entries")
		}
		if in.RecipeServings == nil || *in.RecipeServings <= 0 {
			rec, err := s.recipes.Get(ctx, *in.RecipeID)
			if err != nil {
				return domain.MealPlanEntry{}, err
			}
			v := rec.DesiredServings
			in.RecipeServings = &v
		}
	case domain.MealPlanTypeProduct:
		if in.ProductID == nil || *in.ProductID <= 0 {
			return domain.MealPlanEntry{}, domain.InvalidInput("product_id is required for product entries")
		}
		if in.ProductAmount == nil || *in.ProductAmount <= 0 {
			v := 1.0
			in.ProductAmount = &v
		}
	case domain.MealPlanTypeNote:
		if strings.TrimSpace(in.Note) == "" {
			return domain.MealPlanEntry{}, domain.InvalidInput("note is required for note entries")
		}
	default:
		return domain.MealPlanEntry{}, domain.InvalidInput("entry_type must be recipe, product, or note")
	}

	doneInt := 0
	if in.Done != nil && *in.Done {
		doneInt = 1
	}

	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO meal_plan_entries (day, section_id, entry_type, recipe_id, recipe_servings, product_id, product_amount, product_qu_id, note, done)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, in.Day.String(), in.SectionID, string(in.EntryType), in.RecipeID, in.RecipeServings, in.ProductID, in.ProductAmount, in.ProductQUID, strings.TrimSpace(in.Note), doneInt)
		if err != nil {
			return domain.MapSQLiteError(err, "create meal plan entry")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.MealPlanEntry{}, err
	}
	entry, err := s.GetEntry(ctx, id)
	if err == nil {
		s.publish("mealplan.changed", entry)
	}
	return entry, err
}

func (s *Service) GetEntry(ctx context.Context, id int64) (domain.MealPlanEntry, error) {
	row := s.store.Reader().QueryRowContext(ctx, `
		SELECT m.id, m.day, m.section_id, COALESCE(sec.name, ''), m.entry_type,
		       m.recipe_id, COALESCE(r.name, ''), m.recipe_servings,
		       m.product_id, COALESCE(p.name, ''), m.product_amount, m.product_qu_id,
		       m.note, m.done, m.created_at
		FROM meal_plan_entries m
		LEFT JOIN meal_plan_sections sec ON sec.id = m.section_id
		LEFT JOIN recipes r ON r.id = m.recipe_id
		LEFT JOIN products p ON p.id = m.product_id
		WHERE m.id = ?
	`, id)
	e, err := scanEntry(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.MealPlanEntry{}, domain.NotFound("meal_plan_entry", id)
	}
	return e, err
}

func (s *Service) UpdateEntry(ctx context.Context, id int64, in EntryInput) (domain.MealPlanEntry, error) {
	cur, err := s.GetEntry(ctx, id)
	if err != nil {
		return domain.MealPlanEntry{}, err
	}
	day := cur.Day
	if !in.Day.IsZero() {
		day = in.Day
	}
	secID := cur.SectionID
	if in.SectionID != nil {
		secID = in.SectionID
	}
	var serv *float64
	if in.RecipeServings != nil && *in.RecipeServings > 0 {
		serv = in.RecipeServings
	}
	pAmt := cur.ProductAmount
	if in.ProductAmount != nil && *in.ProductAmount > 0 {
		pAmt = in.ProductAmount
	}
	note := cur.Note
	if strings.TrimSpace(in.Note) != "" {
		note = strings.TrimSpace(in.Note)
	}
	// A simultaneous cook may have changed the servings and completed the
	// entry since GetEntry. Preserve those values unless explicitly edited.
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE meal_plan_entries
			SET day = ?, section_id = ?, recipe_servings = COALESCE(?, recipe_servings),
			    product_amount = ?, note = ?, done = COALESCE(?, done)
			WHERE id = ?
		`, day.String(), secID, serv, pAmt, note, in.Done, id)
		return domain.MapSQLiteError(err, "update meal plan entry")
	})
	if err != nil {
		return domain.MealPlanEntry{}, err
	}
	e, err := s.GetEntry(ctx, id)
	if err == nil {
		s.publish("mealplan.changed", e)
	}
	return e, err
}

func (s *Service) DeleteEntry(ctx context.Context, id int64) error {
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM meal_plan_entries WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("meal_plan_entry", id)
		}
		return nil
	})
	if err == nil {
		s.publish("mealplan.changed", map[string]any{"deleted_id": id})
	}
	return err
}

// ============================================================================
// DIRECT RANGE ROLLUPS & SHOPPING INTEGRATION (ZERO SHADOW RECIPES)
// ============================================================================

func (s *Service) GetRangeSummary(ctx context.Context, from, to plaindate.PlainDate) (domain.MealPlanRangeSummary, error) {
	if from.IsZero() {
		from = plaindate.Today()
	}
	if to.IsZero() || to.Before(from) {
		to = from.AddDays(6)
	}

	sections, err := s.ListSections(ctx)
	if err != nil {
		return domain.MealPlanRangeSummary{}, err
	}

	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT m.id, m.day, m.section_id, COALESCE(sec.name, ''), m.entry_type,
		       m.recipe_id, COALESCE(r.name, ''), m.recipe_servings,
		       m.product_id, COALESCE(p.name, ''), m.product_amount, m.product_qu_id,
		       m.note, m.done, m.created_at
		FROM meal_plan_entries m
		LEFT JOIN meal_plan_sections sec ON sec.id = m.section_id
		LEFT JOIN recipes r ON r.id = m.recipe_id
		LEFT JOIN products p ON p.id = m.product_id
		WHERE m.day >= ? AND m.day <= ?
		ORDER BY m.day ASC, COALESCE(sec.sort_order, 9999) ASC, m.id ASC
	`, from.String(), to.String())
	if err != nil {
		return domain.MealPlanRangeSummary{}, err
	}
	defer rows.Close()

	entriesByDay := map[string][]domain.MealPlanEntry{}
	var allEntries []domain.MealPlanEntry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return domain.MealPlanRangeSummary{}, err
		}
		entriesByDay[e.Day.String()] = append(entriesByDay[e.Day.String()], e)
		allEntries = append(allEntries, e)
	}

	// Preload stock, products, units, and shopping amounts for accurate range fulfillment.
	ov, _ := s.stock.GetOverview(ctx, stock.OverviewFilter{IncludeOutOfStock: true})
	stockByProd := make(map[int64]domain.StockOverviewItem, len(ov))
	for _, it := range ov {
		stockByProd[it.ProductID] = it
	}
	prods, _ := s.catalog.ListProducts(ctx, true)
	prodByID := make(map[int64]domain.Product, len(prods))
	for _, p := range prods {
		prodByID[p.ID] = p
	}
	units, _ := s.catalog.ListQuantityUnits(ctx, true)
	unitByID := make(map[int64]domain.QuantityUnit, len(units))
	for _, u := range units {
		unitByID[u.ID] = u
	}

	// Accumulate total product needs across the entire date range for non-done entries.
	rangeNeed := map[int64]float64{}
	summary := domain.MealPlanRangeSummary{
		From:               from,
		To:                 to,
		Sections:           sections,
		Days:               []domain.MealPlanDaySummary{},
		MissingIngredients: []domain.RecipeIngredientFulfillment{},
	}

	for d := from; !d.After(to); d = d.AddDays(1) {
		dayEntries := entriesByDay[d.String()]
		if dayEntries == nil {
			dayEntries = []domain.MealPlanEntry{}
		}
		daySum := domain.MealPlanDaySummary{
			Day:     d,
			Entries: dayEntries,
		}
		dayNeed := map[int64]float64{}

		for _, e := range dayEntries {
			switch e.EntryType {
			case domain.MealPlanTypeRecipe:
				if e.RecipeID == nil {
					continue
				}
				ful, err := s.recipes.ComputeFulfillment(ctx, *e.RecipeID, e.RecipeServings)
				if err == nil {
					daySum.CaloriesTotal += ful.CaloriesTotal
					daySum.EstimatedCostMicros += ful.EstimatedCostMicros
					if !e.Done {
						for _, ing := range ful.Ingredients {
							if !ing.NotCheckStockFulfillment {
								dayNeed[ing.ProductID] += ing.RequiredAmountStock
								rangeNeed[ing.ProductID] += ing.RequiredAmountStock
							}
						}
					}
				}
			case domain.MealPlanTypeProduct:
				if e.ProductID == nil {
					continue
				}
				prod, ok := prodByID[*e.ProductID]
				if !ok {
					continue
				}
				amt := 1.0
				if e.ProductAmount != nil && *e.ProductAmount > 0 {
					amt = *e.ProductAmount
				}
				amtStock := amt
				if e.ProductQUID != nil && *e.ProductQUID != prod.QUIDStock {
					if f, ok := s.graph.Factor(prod.ID, *e.ProductQUID, prod.QUIDStock); ok {
						amtStock = amt * f
					}
				}
				daySum.CaloriesTotal += prod.Calories * amtStock
				if !e.Done {
					dayNeed[prod.ID] += amtStock
					rangeNeed[prod.ID] += amtStock
				}
			}
		}

		for pid, need := range dayNeed {
			if stockByProd[pid].AmountAggregated+eps < need {
				daySum.MissingCount++
			}
		}
		daySum.CaloriesTotal = math.Round(daySum.CaloriesTotal*10) / 10
		daySum.EstimatedCost = daySum.EstimatedCostMicros.Float64()

		summary.TotalCalories += daySum.CaloriesTotal
		summary.TotalCostMicros += daySum.EstimatedCostMicros
		summary.Days = append(summary.Days, daySum)
	}

	// Open shopping list amounts in stock unit
	shopByProd := map[int64]float64{}
	sRows, err := s.store.Reader().QueryContext(ctx, `
		SELECT sli.product_id, sli.amount, COALESCE(sli.qu_id, p.qu_id_stock), p.qu_id_stock
		FROM shopping_list_items sli
		JOIN products p ON p.id = sli.product_id
		WHERE sli.product_id IS NOT NULL AND sli.done = 0
	`)
	if err == nil {
		for sRows.Next() {
			var pid, quID, stockQU int64
			var amt float64
			if err := sRows.Scan(&pid, &amt, &quID, &stockQU); err == nil {
				f, ok := s.graph.Factor(pid, quID, stockQU)
				if !ok {
					f = 1
				}
				shopByProd[pid] += amt * f
			}
		}
		_ = sRows.Close()
	}

	for pid, req := range rangeNeed {
		avail := stockByProd[pid].AmountAggregated
		missing := math.Max(0, req-avail)
		if missing <= eps {
			continue
		}
		prod := prodByID[pid]
		shopAmt := shopByProd[pid]
		summary.MissingIngredients = append(summary.MissingIngredients, domain.RecipeIngredientFulfillment{
			ProductID:                 pid,
			ProductName:               prod.Name,
			StockUnit:                 unitByID[prod.QUIDStock],
			RequiredAmountStock:       math.Round(req*10000) / 10000,
			StockAmount:               math.Round(avail*10000) / 10000,
			AmountOnShoppingList:      math.Round(shopAmt*10000) / 10000,
			MissingAmount:             math.Round(missing*10000) / 10000,
			Fulfilled:                 false,
			FulfilledWithShoppingList: (req - (avail + shopAmt)) <= eps,
		})
	}
	sort.Slice(summary.MissingIngredients, func(i, j int) bool {
		return summary.MissingIngredients[i].ProductName < summary.MissingIngredients[j].ProductName
	})

	summary.TotalCalories = math.Round(summary.TotalCalories*10) / 10
	summary.TotalCost = summary.TotalCostMicros.Float64()
	_ = allEntries
	_ = money.Scale
	return summary, nil
}

// AddRangeMissingToShoppingList adds all net missing ingredients for [from, to] to listID.
func (s *Service) AddRangeMissingToShoppingList(ctx context.Context, from, to plaindate.PlainDate, listID int64) (int, error) {
	if listID <= 0 {
		listID = 1
	}
	sum, err := s.GetRangeSummary(ctx, from, to)
	if err != nil {
		return 0, err
	}
	added := 0
	for _, m := range sum.MissingIngredients {
		toOrder := m.MissingAmount - m.AmountOnShoppingList
		if toOrder <= eps {
			continue
		}
		prod, err := s.catalog.GetProduct(ctx, m.ProductID)
		if err != nil {
			continue
		}
		quID := prod.QUIDStock
		amt := toOrder
		if f, ok := s.graph.Factor(prod.ID, prod.QUIDStock, prod.QUIDPurchase); ok && f > 0 {
			amt = toOrder * f
			quID = prod.QUIDPurchase
		}
		pid := prod.ID
		if _, err := s.shopping.AddItem(ctx, listID, shopping.ItemInput{
			ProductID: &pid,
			Amount:    math.Round(amt*10000) / 10000,
			QUID:      &quID,
			Note:      "Meal plan " + from.String() + ".." + to.String(),
		}); err == nil {
			added++
		}
	}
	return added, nil
}

// CookEntry executes a scheduled recipe or product entry against stock and marks it done.
func (s *Service) CookEntry(ctx context.Context, entryID int64, userID *int64) (string, error) {
	return s.CookEntryWithServings(ctx, entryID, nil, userID)
}

// CookEntryWithServings uses the amount selected during cooking when supplied.
func (s *Service) CookEntryWithServings(ctx context.Context, entryID int64, servings *float64, userID *int64) (string, error) {
	entry, err := s.GetEntry(ctx, entryID)
	if err != nil {
		return "", err
	}
	if entry.Done {
		return "", domain.Conflict("meal_already_done", "Meal already recorded", "This meal is already complete. Refresh your meal plan.")
	}
	if servings != nil && (*servings <= 0 || entry.EntryType != domain.MealPlanTypeRecipe) {
		return "", domain.InvalidInput("servings must be a positive number for a recipe")
	}
	if entry.EntryType == domain.MealPlanTypeRecipe {
		if entry.RecipeID == nil {
			return "", domain.InvalidInput("meal plan entry has no recipe_id")
		}
		if servings == nil {
			servings = entry.RecipeServings
		}
		res, err := s.recipes.CookPlanned(ctx, *entry.RecipeID, entryID, servings, userID)
		if err != nil {
			return "", err
		}
		entry.Done = true
		entry.RecipeServings = &res.Servings
		s.publish("mealplan.changed", entry)
		return res.TransactionID, nil
	}

	// Claim the unchanged entry before using stock. A second tap from
	// another device must not consume the same product a second time.
	var txID string
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			UPDATE meal_plan_entries SET done = 1
			WHERE id = ? AND done = 0 AND entry_type = ? AND product_id IS ?
			  AND product_amount IS ? AND product_qu_id IS ?`,
			entryID, entry.EntryType, entry.ProductID, entry.ProductAmount, entry.ProductQUID)
		if err != nil {
			return domain.MapSQLiteError(err, "finish meal plan entry")
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return domain.Conflict("meal_already_done", "Meal unavailable", "This meal has already been completed or changed. Refresh your meal plan.")
		}
		if entry.EntryType == domain.MealPlanTypeNote {
			return nil
		}
		if entry.ProductID == nil {
			return domain.InvalidInput("meal plan entry has no product_id")
		}
		amt := 1.0
		if entry.ProductAmount != nil && *entry.ProductAmount > 0 {
			amt = *entry.ProductAmount
		}
		res, err := s.stock.ConsumeInTx(ctx, tx, stock.ConsumeInput{
			ProductID:                   *entry.ProductID,
			Amount:                      amt,
			QUID:                        entry.ProductQUID,
			AllowSubproductSubstitution: true,
			ExactAmount:                 true,
			Note:                        "Meal plan " + entry.Day.String(),
			UserID:                      userID,
		})
		txID = res.TransactionID
		return err
	})
	if err != nil {
		return "", err
	}
	if txID != "" {
		s.publish("stock.changed", map[string]any{"product_id": *entry.ProductID, "transaction_id": txID, "op": "consume"})
	}
	entry.Done = true
	s.publish("mealplan.changed", entry)
	return txID, nil
}

func scanEntry(sc interface{ Scan(dest ...any) error }) (domain.MealPlanEntry, error) {
	var e domain.MealPlanEntry
	var dayStr string
	var secID, recID, prodID, pQUID sql.NullInt64
	var recServ, pAmt sql.NullFloat64
	var done int
	err := sc.Scan(
		&e.ID, &dayStr, &secID, &e.SectionName, &e.EntryType,
		&recID, &e.RecipeName, &recServ,
		&prodID, &e.ProductName, &pAmt, &pQUID,
		&e.Note, &done, &e.CreatedAt,
	)
	if err != nil {
		return domain.MealPlanEntry{}, err
	}
	if d, err := plaindate.Parse(dayStr); err == nil {
		e.Day = d
	}
	if secID.Valid {
		v := secID.Int64
		e.SectionID = &v
	}
	if recID.Valid {
		v := recID.Int64
		e.RecipeID = &v
	}
	if recServ.Valid {
		v := recServ.Float64
		e.RecipeServings = &v
	}
	if prodID.Valid {
		v := prodID.Int64
		e.ProductID = &v
	}
	if pAmt.Valid {
		v := pAmt.Float64
		e.ProductAmount = &v
	}
	if pQUID.Valid {
		v := pQUID.Int64
		e.ProductQUID = &v
	}
	e.Done = done == 1
	return e, nil
}
