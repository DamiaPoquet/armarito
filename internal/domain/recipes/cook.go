package recipes

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"math"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
)

// CookResult summarizes an atomic CookRecipe execution (reversible with a single UndoTransaction).
type CookResult struct {
	RecipeID       int64   `json:"recipe_id"`
	Servings       float64 `json:"servings"`
	TransactionID  string  `json:"transaction_id"`
	ConsumedItems  int     `json:"consumed_items"`
	ProducedAmount float64 `json:"produced_amount,omitempty"`
}

func newTxID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "tx_" + hex.EncodeToString(b)
}

// Cook atomically consumes all required ingredients for recipeID (with subproduct substitution)
// and, if produces_product_id is set, produces that dish into stock under the same transaction_id.
func (s *Service) Cook(ctx context.Context, recipeID int64, servingsOverride *float64, userID *int64) (CookResult, error) {
	return s.CookPlanned(ctx, recipeID, 0, servingsOverride, userID)
}

// CookPlanned records the actual servings and all ingredient changes in one
// transaction. An entry ID of zero is a recipe cooked outside the meal plan.
func (s *Service) CookPlanned(ctx context.Context, recipeID, entryID int64, servingsOverride *float64, userID *int64) (CookResult, error) {
	rec, err := s.Get(ctx, recipeID)
	if err != nil {
		return CookResult{}, err
	}
	expanded, servings, err := s.ExpandIngredients(ctx, recipeID, servingsOverride)
	if err != nil {
		return CookResult{}, err
	}

	// Merge by product_id
	needByProd := map[int64]float64{}
	var order []int64
	for _, r := range expanded {
		if r.NotCheckStockFulfillment || r.RequiredStock <= eps {
			continue
		}
		if _, exists := needByProd[r.ProductID]; !exists {
			order = append(order, r.ProductID)
		}
		needByProd[r.ProductID] += r.RequiredStock
	}

	txID := newTxID()
	res := CookResult{
		RecipeID:      recipeID,
		Servings:      servings,
		TransactionID: txID,
	}

	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		if entryID != 0 {
			updated, err := tx.ExecContext(ctx, `
				UPDATE meal_plan_entries SET done = 1, recipe_servings = ?
				WHERE id = ? AND recipe_id = ? AND entry_type = 'recipe' AND done = 0`,
				servings, entryID, recipeID)
			if err != nil {
				return domain.MapSQLiteError(err, "finish planned recipe")
			}
			n, err := updated.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return domain.Conflict("meal_already_done", "Meal unavailable", "This meal has already been cooked or removed. Refresh your meal plan.")
			}
		}
		for _, pid := range order {
			amt := needByProd[pid]
			prod, err := s.catalog.GetProduct(ctx, pid)
			if err != nil {
				return err
			}
			quStock := prod.QUIDStock
			if _, err := s.stock.ConsumeInTx(ctx, tx, stock.ConsumeInput{
				ProductID:                   pid,
				Amount:                      amt,
				QUID:                        &quStock,
				RecipeID:                    &recipeID,
				AllowSubproductSubstitution: true,
				ExactAmount:                 true,
				TransactionID:               txID,
				UserID:                      userID,
			}); err != nil {
				return err
			}
			res.ConsumedItems++
		}

		// Produce resulting product into stock if configured.
		if rec.ProducesProductID != nil && *rec.ProducesProductID > 0 {
			produced := rec.ProducesProductQty * (servings / rec.BaseServings)
			if produced > eps {
				prodOut, err := s.catalog.GetProduct(ctx, *rec.ProducesProductID)
				if err != nil {
					return err
				}
				quStock := prodOut.QUIDStock
				if _, err := s.stock.AddInTx(ctx, tx, stock.PurchaseInput{
					ProductID:       *rec.ProducesProductID,
					Amount:          produced,
					QUID:            &quStock,
					ExactAmount:     true,
					TransactionType: domain.TxSelfProduction,
					TransactionID:   txID,
					Note:            "Produced by recipe: " + rec.Name,
					UserID:          userID,
				}); err != nil {
					return err
				}
				res.ProducedAmount = round4(produced)
			}
		}
		return nil
	})
	if err != nil {
		return CookResult{}, err
	}
	s.publish("stock.changed", map[string]any{"op": "cook_recipe", "recipe_id": recipeID, "transaction_id": txID})
	return res, nil
}

// AddMissingToShoppingList adds unfulfilled recipe ingredients to listID.
func (s *Service) AddMissingToShoppingList(ctx context.Context, recipeID, listID int64, servingsOverride *float64, excludedProductIDs []int64) (int, error) {
	if listID <= 0 {
		listID = 1
	}
	ful, err := s.ComputeFulfillment(ctx, recipeID, servingsOverride)
	if err != nil {
		return 0, err
	}
	excluded := map[int64]bool{}
	for _, id := range excludedProductIDs {
		excluded[id] = true
	}
	added := 0
	for _, ing := range ful.Ingredients {
		if excluded[ing.ProductID] || ing.NotCheckStockFulfillment {
			continue
		}
		toOrder := ing.MissingAmount - ing.AmountOnShoppingList
		if toOrder <= eps {
			continue
		}
		prod, err := s.catalog.GetProduct(ctx, ing.ProductID)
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
			Note:      "For recipe: " + ful.RecipeName,
		}); err == nil {
			added++
		}
	}
	return added, nil
}
