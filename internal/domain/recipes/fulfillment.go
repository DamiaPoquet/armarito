package recipes

import (
	"context"
	"math"
	"sort"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/money"
)

// fulfillmentSnap preloads shared catalog, stock, pricing, and recipe DAG data once
// so batch recipe fulfillment and meal-plan rollups run in O(1) SQL round-trips.
type fulfillmentSnap struct {
	recipesByID map[int64]domain.Recipe
	ingsByRec   map[int64][]domain.RecipeIngredient
	nestsByRec  map[int64][]domain.RecipeNesting
	stockByProd map[int64]domain.StockOverviewItem
	shopByProd  map[int64]float64
	priceByProd map[int64]money.Micros
	prodByID    map[int64]domain.Product
	unitByID    map[int64]domain.QuantityUnit
}

func (s *Service) loadFulfillmentSnap(ctx context.Context) (*fulfillmentSnap, error) {
	snap := &fulfillmentSnap{
		recipesByID: map[int64]domain.Recipe{},
		ingsByRec:   map[int64][]domain.RecipeIngredient{},
		nestsByRec:  map[int64][]domain.RecipeNesting{},
		stockByProd: map[int64]domain.StockOverviewItem{},
		shopByProd:  map[int64]float64{},
		priceByProd: map[int64]money.Micros{},
		prodByID:    map[int64]domain.Product{},
		unitByID:    map[int64]domain.QuantityUnit{},
	}

	recs, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		snap.recipesByID[r.ID] = r
	}

	r := s.store.Reader()
	// All ingredients
	iRows, err := r.QueryContext(ctx, `
		SELECT ri.id, ri.recipe_id, ri.product_id, p.name, ri.amount, ri.qu_id, qu.name,
		       ri.ingredient_group, ri.note, ri.variable_amount, ri.only_check_single_unit_in_stock,
		       ri.not_check_stock_fulfillment, ri.price_factor, ri.round_up, ri.sort_order
		FROM recipe_ingredients ri
		JOIN products p ON p.id = ri.product_id
		JOIN quantity_units qu ON qu.id = ri.qu_id
		ORDER BY ri.recipe_id, ri.ingredient_group, ri.sort_order, ri.id
	`)
	if err != nil {
		return nil, err
	}
	for iRows.Next() {
		ing, err := scanIngredient(iRows)
		if err == nil {
			snap.ingsByRec[ing.RecipeID] = append(snap.ingsByRec[ing.RecipeID], ing)
		}
	}
	_ = iRows.Close()

	// All nestings
	nRows, err := r.QueryContext(ctx, `SELECT id, recipe_id, includes_recipe_id, servings FROM recipe_nestings`)
	if err != nil {
		return nil, err
	}
	for nRows.Next() {
		var n domain.RecipeNesting
		if err := nRows.Scan(&n.ID, &n.RecipeID, &n.IncludesRecipeID, &n.Servings); err == nil {
			snap.nestsByRec[n.RecipeID] = append(snap.nestsByRec[n.RecipeID], n)
		}
	}
	_ = nRows.Close()

	// Products + Units
	prods, _ := s.catalog.ListProducts(ctx, true)
	for _, p := range prods {
		snap.prodByID[p.ID] = p
	}
	units, _ := s.catalog.ListQuantityUnits(ctx, true)
	for _, u := range units {
		snap.unitByID[u.ID] = u
	}

	// Stock overview (includes parent-child aggregation and freshness!)
	ov, err := s.stock.GetOverview(ctx, stock.OverviewFilter{IncludeOutOfStock: true})
	if err != nil {
		return nil, err
	}
	for _, it := range ov {
		snap.stockByProd[it.ProductID] = it
	}

	// Open shopping list totals in stock QU
	sRows, err := r.QueryContext(ctx, `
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
				snap.shopByProd[pid] += amt * f
			}
		}
		_ = sRows.Close()
	}

	// Latest purchase unit price per product (for recipe cost estimation)
	pRows, err := r.QueryContext(ctx, `
		SELECT product_id, price_micros
		FROM stock_ledger
		WHERE transaction_type = 'purchase' AND price_micros IS NOT NULL AND undone = 0
		ORDER BY id ASC
	`)
	if err == nil {
		for pRows.Next() {
			var pid, pm int64
			if err := pRows.Scan(&pid, &pm); err == nil {
				snap.priceByProd[pid] = money.Micros(pm)
			}
		}
		_ = pRows.Close()
	}

	return snap, nil
}

// RequiredIngredient represents a flattened, scaled ingredient requirement in stock units.
type RequiredIngredient struct {
	ProductID                  int64
	RequiredStock              float64
	OnlyCheckSingleUnitInStock bool
	NotCheckStockFulfillment   bool
	PriceFactor                float64
	IngredientGroup            string
	Note                       string
	VariableAmount             string
}

// ExpandIngredients flattens a recipe and all nested sub-recipes for targetServings.
func (s *Service) ExpandIngredients(ctx context.Context, recipeID int64, servingsOverride *float64) ([]RequiredIngredient, float64, error) {
	snap, err := s.loadFulfillmentSnap(ctx)
	if err != nil {
		return nil, 0, err
	}
	rec, ok := snap.recipesByID[recipeID]
	if !ok {
		return nil, 0, domain.NotFound("recipe", recipeID)
	}
	servings := rec.DesiredServings
	if servingsOverride != nil && *servingsOverride > 0 {
		servings = *servingsOverride
	}
	return s.expandFromSnap(snap, recipeID, servings, map[int64]bool{}), servings, nil
}

func (s *Service) expandFromSnap(snap *fulfillmentSnap, recipeID int64, targetServings float64, visiting map[int64]bool) []RequiredIngredient {
	if visiting[recipeID] {
		return nil
	}
	rec, ok := snap.recipesByID[recipeID]
	if !ok {
		return nil
	}
	visiting[recipeID] = true
	defer delete(visiting, recipeID)

	scale := targetServings / rec.BaseServings
	var out []RequiredIngredient

	for _, ing := range snap.ingsByRec[recipeID] {
		prod, ok := snap.prodByID[ing.ProductID]
		if !ok {
			continue
		}
		amt := ing.Amount * scale
		if ing.RoundUp {
			amt = math.Ceil(amt)
		}
		reqStock := amt
		if !ing.OnlyCheckSingleUnitInStock {
			if f, ok := s.graph.Factor(prod.ID, ing.QUID, prod.QUIDStock); ok {
				reqStock = amt * f
			}
		} else {
			if f, ok := s.graph.Factor(prod.ID, ing.QUID, prod.QUIDStock); ok {
				reqStock = amt * f
			}
		}
		out = append(out, RequiredIngredient{
			ProductID:                  prod.ID,
			RequiredStock:              reqStock,
			OnlyCheckSingleUnitInStock: ing.OnlyCheckSingleUnitInStock,
			NotCheckStockFulfillment:   ing.NotCheckStockFulfillment || prod.NotCheckStockFulfillmentForRecipes,
			PriceFactor:                ing.PriceFactor,
			IngredientGroup:            ing.IngredientGroup,
			Note:                       ing.Note,
			VariableAmount:             ing.VariableAmount,
		})
	}

	for _, nest := range snap.nestsByRec[recipeID] {
		subServings := nest.Servings * scale
		out = append(out, s.expandFromSnap(snap, nest.IncludesRecipeID, subServings, visiting)...)
	}
	return out
}

// ComputeFulfillment computes live fulfillment, cost, and calories for one recipe.
func (s *Service) ComputeFulfillment(ctx context.Context, recipeID int64, servingsOverride *float64) (domain.RecipeFulfillment, error) {
	snap, err := s.loadFulfillmentSnap(ctx)
	if err != nil {
		return domain.RecipeFulfillment{}, err
	}
	rec, ok := snap.recipesByID[recipeID]
	if !ok {
		return domain.RecipeFulfillment{}, domain.NotFound("recipe", recipeID)
	}
	servings := rec.DesiredServings
	if servingsOverride != nil && *servingsOverride > 0 {
		servings = *servingsOverride
	}
	return s.evaluateRecipe(snap, rec, servings, true), nil
}

// ComputeAllFulfillments evaluates fulfillment across all recipes in one fast pass.
func (s *Service) ComputeAllFulfillments(ctx context.Context, prioritizeExpiring bool) ([]domain.RecipeFulfillment, error) {
	return s.allFulfillments(ctx, prioritizeExpiring, false)
}

// RecipeCards includes nested ingredient names for searching the cookbook,
// using one snapshot for the whole page.
func (s *Service) RecipeCards(ctx context.Context) ([]domain.RecipeFulfillment, error) {
	return s.allFulfillments(ctx, true, true)
}

func (s *Service) allFulfillments(ctx context.Context, prioritizeExpiring, includeBreakdown bool) ([]domain.RecipeFulfillment, error) {
	snap, err := s.loadFulfillmentSnap(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RecipeFulfillment, 0, len(snap.recipesByID))
	for _, rec := range snap.recipesByID {
		out = append(out, s.evaluateRecipe(snap, rec, rec.DesiredServings, includeBreakdown))
	}
	sort.Slice(out, func(i, j int) bool {
		if prioritizeExpiring {
			if out[i].NeedFulfilled != out[j].NeedFulfilled {
				return out[i].NeedFulfilled
			}
			if out[i].ExpiringIngredientsUsed != out[j].ExpiringIngredientsUsed {
				return out[i].ExpiringIngredientsUsed > out[j].ExpiringIngredientsUsed
			}
		}
		if out[i].MissingProductsCount != out[j].MissingProductsCount {
			return out[i].MissingProductsCount < out[j].MissingProductsCount
		}
		return out[i].RecipeName < out[j].RecipeName
	})
	return out, nil
}

// RecipesUsingProduct returns live fulfillments for recipes that use productID directly or via sub-recipes.
func (s *Service) RecipesUsingProduct(ctx context.Context, productID int64) ([]domain.RecipeFulfillment, error) {
	snap, err := s.loadFulfillmentSnap(ctx)
	if err != nil {
		return nil, err
	}
	var out []domain.RecipeFulfillment
	for _, rec := range snap.recipesByID {
		ful := s.evaluateRecipe(snap, rec, rec.DesiredServings, true)
		for _, ing := range ful.Ingredients {
			if ing.ProductID == productID {
				out = append(out, ful)
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].NeedFulfilled != out[j].NeedFulfilled {
			return out[i].NeedFulfilled
		}
		return out[i].RecipeName < out[j].RecipeName
	})
	return out, nil
}

// GetDetails returns the recipe, raw ingredients, nestings, and live fulfillment.
func (s *Service) GetDetails(ctx context.Context, recipeID int64, servingsOverride *float64) (domain.RecipeDetails, error) {
	rec, err := s.Get(ctx, recipeID)
	if err != nil {
		return domain.RecipeDetails{}, err
	}
	ings, err := s.ListIngredients(ctx, recipeID)
	if err != nil {
		return domain.RecipeDetails{}, err
	}
	nests, err := s.ListNestings(ctx, recipeID)
	if err != nil {
		return domain.RecipeDetails{}, err
	}
	ful, err := s.ComputeFulfillment(ctx, recipeID, servingsOverride)
	if err != nil {
		return domain.RecipeDetails{}, err
	}
	return domain.RecipeDetails{
		Recipe:      rec,
		Ingredients: ings,
		Nestings:    nests,
		Fulfillment: ful,
	}, nil
}

func (s *Service) evaluateRecipe(snap *fulfillmentSnap, rec domain.Recipe, servings float64, includeBreakdown bool) domain.RecipeFulfillment {
	expanded := s.expandFromSnap(snap, rec.ID, servings, map[int64]bool{})

	// Merge duplicate products across parent & nested recipes.
	type mergedReq struct {
		req        RequiredIngredient
		orderIndex int
	}
	mergedMap := map[int64]*mergedReq{}
	order := 0
	for _, r := range expanded {
		m, exists := mergedMap[r.ProductID]
		if !exists {
			cp := r
			mergedMap[r.ProductID] = &mergedReq{req: cp, orderIndex: order}
			order++
		} else {
			m.req.RequiredStock += r.RequiredStock
			m.req.NotCheckStockFulfillment = m.req.NotCheckStockFulfillment && r.NotCheckStockFulfillment
			m.req.OnlyCheckSingleUnitInStock = m.req.OnlyCheckSingleUnitInStock && r.OnlyCheckSingleUnitInStock
		}
	}

	mergedList := make([]mergedReq, 0, len(mergedMap))
	for _, v := range mergedMap {
		mergedList = append(mergedList, *v)
	}
	sort.Slice(mergedList, func(i, j int) bool { return mergedList[i].orderIndex < mergedList[j].orderIndex })

	ful := domain.RecipeFulfillment{
		RecipeID:                  rec.ID,
		RecipeName:                rec.Name,
		PictureFileName:           rec.PictureFileName,
		Servings:                  servings,
		NeedFulfilled:             true,
		NeedFulfilledWithShopping: true,
	}

	var breakdown []domain.RecipeIngredientFulfillment
	for _, item := range mergedList {
		req := item.req
		prod := snap.prodByID[req.ProductID]
		ov := snap.stockByProd[req.ProductID]

		avail := ov.AmountAggregated
		if prod.TreatOpenedAsOutOfStock {
			// NOTE: opened food IS usable for cooking recipes unless product has no stock;
			// Grocy's recipes_pos_resolved uses total aggregated stock (opened + unopened) for cooking!
			avail = ov.AmountAggregated
		}
		shopAmt := 0.0
		if !rec.NotCheckShoppingList {
			shopAmt = snap.shopByProd[req.ProductID]
		}

		var missing float64
		var okStock, okShop bool
		if req.NotCheckStockFulfillment {
			okStock = true
			okShop = true
		} else if req.OnlyCheckSingleUnitInStock {
			okStock = avail > eps
			okShop = (avail + shopAmt) > eps
			if !okStock {
				missing = req.RequiredStock
			}
		} else {
			missing = math.Max(0, req.RequiredStock-avail)
			okStock = missing <= eps
			okShop = (req.RequiredStock - (avail + shopAmt)) <= eps
		}

		if !okStock {
			ful.NeedFulfilled = false
			ful.MissingProductsCount++
		}
		if !okShop {
			ful.NeedFulfilledWithShopping = false
		}

		usesExpiring := avail > eps && (ov.Freshness == domain.FreshnessDueSoon || ov.Freshness == domain.FreshnessOverdue)
		if usesExpiring {
			ful.ExpiringIngredientsUsed++
		}

		unitPrice := snap.priceByProd[req.ProductID]
		cost := unitPrice.Multiply(req.RequiredStock * req.PriceFactor)
		cals := prod.Calories * req.RequiredStock
		ful.EstimatedCostMicros += cost
		ful.CaloriesTotal += cals

		if includeBreakdown {
			breakdown = append(breakdown, domain.RecipeIngredientFulfillment{
				ProductID:                  prod.ID,
				ProductName:                prod.Name,
				StockUnit:                  snap.unitByID[prod.QUIDStock],
				RequiredAmountStock:        round4(req.RequiredStock),
				StockAmount:                round4(avail),
				AmountOnShoppingList:       round4(shopAmt),
				MissingAmount:              round4(missing),
				Fulfilled:                  okStock,
				FulfilledWithShoppingList:  okShop,
				NotCheckStockFulfillment:   req.NotCheckStockFulfillment,
				OnlyCheckSingleUnitInStock: req.OnlyCheckSingleUnitInStock,
				UsesExpiringSoon:           usesExpiring,
				Freshness:                  ov.Freshness,
				EstimatedCostMicros:        cost,
				Calories:                   math.Round(cals*10) / 10,
				IngredientGroup:            req.IngredientGroup,
				Note:                       req.Note,
				VariableAmount:             req.VariableAmount,
			})
		}
	}

	ful.EstimatedCost = ful.EstimatedCostMicros.Float64()
	ful.CaloriesTotal = math.Round(ful.CaloriesTotal*10) / 10
	if servings > 0 {
		ful.CaloriesPerServing = math.Round((ful.CaloriesTotal/servings)*10) / 10
	}
	if includeBreakdown {
		ful.Ingredients = breakdown
	}
	return ful
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
