package recipes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/shopping"
	"github.com/DamiaPoquet/armarito/internal/domain/stock"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
)

const eps = 1e-6

// Service manages recipes, ingredients, sub-recipes, stock checks, and cooking.
type Service struct {
	store    *db.Store
	catalog  *catalog.Service
	stock    *stock.Service
	shopping *shopping.Service
	graph    *unitgraph.Graph
	events   *events.Hub
}

func NewService(store *db.Store, cat *catalog.Service, stk *stock.Service, shop *shopping.Service, graph *unitgraph.Graph, hub *events.Hub) *Service {
	return &Service{
		store:    store,
		catalog:  cat,
		stock:    stk,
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

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type RecipeInput struct {
	Name                 string  `json:"name"`
	Description          string  `json:"description"`
	BaseServings         float64 `json:"base_servings"`
	DesiredServings      float64 `json:"desired_servings"`
	NotCheckShoppingList bool    `json:"not_check_shopping_list"`
	ProducesProductID    *int64  `json:"produces_product_id"`
	ProducesProductQty   float64 `json:"produces_product_qty"`
	PictureFileName      *string `json:"picture_file_name"`
}

func (s *Service) Create(ctx context.Context, in RecipeInput) (domain.Recipe, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.Recipe{}, domain.InvalidInput("recipe name is required")
	}
	if in.BaseServings <= 0 {
		in.BaseServings = 1
	}
	if in.DesiredServings <= 0 {
		in.DesiredServings = in.BaseServings
	}
	if in.ProducesProductQty <= 0 {
		in.ProducesProductQty = 1
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO recipes (name, description, base_servings, desired_servings, not_check_shopping_list, produces_product_id, produces_product_qty, picture_file_name)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, name, strings.TrimSpace(in.Description), in.BaseServings, in.DesiredServings, boolToInt(in.NotCheckShoppingList), in.ProducesProductID, in.ProducesProductQty, in.PictureFileName)
		if err != nil {
			return domain.MapSQLiteError(err, "create recipe")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.Recipe{}, err
	}
	r, err := s.Get(ctx, id)
	if err == nil {
		s.publish("recipes.created", r)
	}
	return r, err
}

func (s *Service) Get(ctx context.Context, id int64) (domain.Recipe, error) {
	row := s.store.Reader().QueryRowContext(ctx, `
		SELECT id, name, description, base_servings, desired_servings, not_check_shopping_list,
		       produces_product_id, produces_product_qty, picture_file_name, created_at, updated_at
		FROM recipes WHERE id = ?
	`, id)
	r, err := scanRecipe(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Recipe{}, domain.NotFound("recipe", id)
	}
	return r, err
}

func (s *Service) List(ctx context.Context) ([]domain.Recipe, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT id, name, description, base_servings, desired_servings, not_check_shopping_list,
		       produces_product_id, produces_product_qty, picture_file_name, created_at, updated_at
		FROM recipes ORDER BY name COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Recipe{}
	for rows.Next() {
		r, err := scanRecipe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) Update(ctx context.Context, id int64, in RecipeInput) (domain.Recipe, error) {
	cur, err := s.Get(ctx, id)
	if err != nil {
		return domain.Recipe{}, err
	}
	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	base := cur.BaseServings
	if in.BaseServings > 0 {
		base = in.BaseServings
	}
	desired := cur.DesiredServings
	if in.DesiredServings > 0 {
		desired = in.DesiredServings
	}
	prodQty := cur.ProducesProductQty
	if in.ProducesProductQty > 0 {
		prodQty = in.ProducesProductQty
	}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE recipes
			SET name = ?, description = ?, base_servings = ?, desired_servings = ?,
			    not_check_shopping_list = ?, produces_product_id = ?, produces_product_qty = ?,
			    picture_file_name = COALESCE(?, picture_file_name),
			    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE id = ?
		`, name, strings.TrimSpace(in.Description), base, desired, boolToInt(in.NotCheckShoppingList), in.ProducesProductID, prodQty, in.PictureFileName, id)
		return domain.MapSQLiteError(err, "update recipe")
	})
	if err != nil {
		return domain.Recipe{}, err
	}
	r, err := s.Get(ctx, id)
	if err == nil {
		s.publish("recipes.updated", r)
	}
	return r, err
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM recipes WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("recipe", id)
		}
		return nil
	})
	if err == nil {
		s.publish("recipes.deleted", map[string]any{"id": id})
	}
	return err
}

func (s *Service) Copy(ctx context.Context, id int64) (domain.Recipe, error) {
	src, err := s.Get(ctx, id)
	if err != nil {
		return domain.Recipe{}, err
	}
	ings, err := s.ListIngredients(ctx, id)
	if err != nil {
		return domain.Recipe{}, err
	}
	nests, err := s.ListNestings(ctx, id)
	if err != nil {
		return domain.Recipe{}, err
	}

	newName := src.Name + " (Copy)"
	for suffix := 2; suffix < 100; suffix++ {
		var exists int
		_ = s.store.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM recipes WHERE name = ?`, newName).Scan(&exists)
		if exists == 0 {
			break
		}
		newName = fmt.Sprintf("%s (Copy %d)", src.Name, suffix)
	}

	created, err := s.Create(ctx, RecipeInput{
		Name:                 newName,
		Description:          src.Description,
		BaseServings:         src.BaseServings,
		DesiredServings:      src.DesiredServings,
		NotCheckShoppingList: src.NotCheckShoppingList,
		ProducesProductID:    src.ProducesProductID,
		ProducesProductQty:   src.ProducesProductQty,
	})
	if err != nil {
		return domain.Recipe{}, err
	}
	for _, ing := range ings {
		_, _ = s.AddIngredient(ctx, created.ID, IngredientInput{
			ProductID:                  ing.ProductID,
			Amount:                     ing.Amount,
			QUID:                       ing.QUID,
			IngredientGroup:            ing.IngredientGroup,
			Note:                       ing.Note,
			VariableAmount:             ing.VariableAmount,
			OnlyCheckSingleUnitInStock: ing.OnlyCheckSingleUnitInStock,
			NotCheckStockFulfillment:   ing.NotCheckStockFulfillment,
			PriceFactor:                ing.PriceFactor,
			RoundUp:                    ing.RoundUp,
			SortOrder:                  ing.SortOrder,
		})
	}
	for _, n := range nests {
		_, _ = s.AddNesting(ctx, created.ID, n.IncludesRecipeID, n.Servings)
	}
	return created, nil
}

func (s *Service) SetPicture(ctx context.Context, id int64, filename *string) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE recipes SET picture_file_name = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, filename, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("recipe", id)
		}
		return nil
	})
}

// ============================================================================
// INGREDIENTS
// ============================================================================

type IngredientInput struct {
	ProductID                  int64   `json:"product_id"`
	Amount                     float64 `json:"amount"`
	QUID                       int64   `json:"qu_id"`
	IngredientGroup            string  `json:"ingredient_group"`
	Note                       string  `json:"note"`
	VariableAmount             string  `json:"variable_amount"`
	OnlyCheckSingleUnitInStock bool    `json:"only_check_single_unit_in_stock"`
	NotCheckStockFulfillment   bool    `json:"not_check_stock_fulfillment"`
	PriceFactor                float64 `json:"price_factor"`
	RoundUp                    bool    `json:"round_up"`
	SortOrder                  int     `json:"sort_order"`
}

func (s *Service) AddIngredient(ctx context.Context, recipeID int64, in IngredientInput) (domain.RecipeIngredient, error) {
	if in.ProductID <= 0 {
		return domain.RecipeIngredient{}, domain.InvalidInput("product_id is required")
	}
	if in.Amount <= 0 {
		return domain.RecipeIngredient{}, domain.InvalidInput("amount must be > 0")
	}
	if in.QUID <= 0 {
		prod, err := s.catalog.GetProduct(ctx, in.ProductID)
		if err != nil {
			return domain.RecipeIngredient{}, err
		}
		in.QUID = prod.QUIDStock
	}
	priceFactor := in.PriceFactor
	if priceFactor <= 0 {
		priceFactor = 1
	}

	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO recipe_ingredients (
				recipe_id, product_id, amount, qu_id, ingredient_group, note, variable_amount,
				only_check_single_unit_in_stock, not_check_stock_fulfillment, price_factor, round_up, sort_order
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, recipeID, in.ProductID, in.Amount, in.QUID, strings.TrimSpace(in.IngredientGroup), strings.TrimSpace(in.Note),
			strings.TrimSpace(in.VariableAmount), boolToInt(in.OnlyCheckSingleUnitInStock), boolToInt(in.NotCheckStockFulfillment),
			priceFactor, boolToInt(in.RoundUp), in.SortOrder)
		if err != nil {
			return domain.MapSQLiteError(err, "add recipe ingredient")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.RecipeIngredient{}, err
	}
	ing, err := s.GetIngredient(ctx, id)
	if err == nil {
		s.publish("recipes.updated", map[string]any{"recipe_id": recipeID})
	}
	return ing, err
}

func (s *Service) GetIngredient(ctx context.Context, id int64) (domain.RecipeIngredient, error) {
	row := s.store.Reader().QueryRowContext(ctx, `
		SELECT ri.id, ri.recipe_id, ri.product_id, p.name, ri.amount, ri.qu_id, qu.name,
		       ri.ingredient_group, ri.note, ri.variable_amount, ri.only_check_single_unit_in_stock,
		       ri.not_check_stock_fulfillment, ri.price_factor, ri.round_up, ri.sort_order
		FROM recipe_ingredients ri
		JOIN products p ON p.id = ri.product_id
		JOIN quantity_units qu ON qu.id = ri.qu_id
		WHERE ri.id = ?
	`, id)
	ing, err := scanIngredient(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RecipeIngredient{}, domain.NotFound("recipe_ingredient", id)
	}
	return ing, err
}

func (s *Service) ListIngredients(ctx context.Context, recipeID int64) ([]domain.RecipeIngredient, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT ri.id, ri.recipe_id, ri.product_id, p.name, ri.amount, ri.qu_id, qu.name,
		       ri.ingredient_group, ri.note, ri.variable_amount, ri.only_check_single_unit_in_stock,
		       ri.not_check_stock_fulfillment, ri.price_factor, ri.round_up, ri.sort_order
		FROM recipe_ingredients ri
		JOIN products p ON p.id = ri.product_id
		JOIN quantity_units qu ON qu.id = ri.qu_id
		WHERE ri.recipe_id = ?
		ORDER BY ri.ingredient_group ASC, ri.sort_order ASC, ri.id ASC
	`, recipeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.RecipeIngredient{}
	for rows.Next() {
		ing, err := scanIngredient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ing)
	}
	return out, rows.Err()
}

func (s *Service) UpdateIngredient(ctx context.Context, recipeID, ingID int64, in IngredientInput) (domain.RecipeIngredient, error) {
	cur, err := s.GetIngredient(ctx, ingID)
	if err != nil {
		return domain.RecipeIngredient{}, err
	}
	if cur.RecipeID != recipeID {
		return domain.RecipeIngredient{}, domain.NotFound("recipe_ingredient", ingID)
	}
	prodID := cur.ProductID
	if in.ProductID > 0 {
		prodID = in.ProductID
	}
	amt := cur.Amount
	if in.Amount > 0 {
		amt = in.Amount
	}
	quID := cur.QUID
	if in.QUID > 0 {
		quID = in.QUID
	}
	pf := in.PriceFactor
	if pf <= 0 {
		pf = cur.PriceFactor
	}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE recipe_ingredients
			SET product_id = ?, amount = ?, qu_id = ?, ingredient_group = ?, note = ?, variable_amount = ?,
			    only_check_single_unit_in_stock = ?, not_check_stock_fulfillment = ?, price_factor = ?, round_up = ?, sort_order = ?
			WHERE id = ?
		`, prodID, amt, quID, strings.TrimSpace(in.IngredientGroup), strings.TrimSpace(in.Note), strings.TrimSpace(in.VariableAmount),
			boolToInt(in.OnlyCheckSingleUnitInStock), boolToInt(in.NotCheckStockFulfillment), pf, boolToInt(in.RoundUp), in.SortOrder, ingID)
		return domain.MapSQLiteError(err, "update recipe ingredient")
	})
	if err != nil {
		return domain.RecipeIngredient{}, err
	}
	return s.GetIngredient(ctx, ingID)
}

func (s *Service) DeleteIngredient(ctx context.Context, recipeID, ingID int64) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM recipe_ingredients WHERE id = ? AND recipe_id = ?`, ingID, recipeID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("recipe_ingredient", ingID)
		}
		return nil
	})
}

// ============================================================================
// RECIPE NESTINGS (CYCLE-SAFE DAG)
// ============================================================================

func (s *Service) AddNesting(ctx context.Context, recipeID, includesRecipeID int64, servings float64) (domain.RecipeNesting, error) {
	if recipeID == includesRecipeID {
		return domain.RecipeNesting{}, domain.CyclicReference("a recipe cannot include itself")
	}
	if servings <= 0 {
		servings = 1
	}
	if _, err := s.Get(ctx, recipeID); err != nil {
		return domain.RecipeNesting{}, err
	}
	if _, err := s.Get(ctx, includesRecipeID); err != nil {
		return domain.RecipeNesting{}, err
	}

	// DFS cycle check: ensure includesRecipeID cannot reach recipeID via existing nestings.
	if err := s.checkNestingCycle(ctx, recipeID, includesRecipeID); err != nil {
		return domain.RecipeNesting{}, err
	}

	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO recipe_nestings (recipe_id, includes_recipe_id, servings) VALUES (?, ?, ?)`,
			recipeID, includesRecipeID, servings)
		if err != nil {
			return domain.MapSQLiteError(err, "add recipe nesting")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.RecipeNesting{}, err
	}
	nests, err := s.ListNestings(ctx, recipeID)
	if err != nil {
		return domain.RecipeNesting{}, err
	}
	for _, n := range nests {
		if n.ID == id {
			return n, nil
		}
	}
	return domain.RecipeNesting{ID: id, RecipeID: recipeID, IncludesRecipeID: includesRecipeID, Servings: servings}, nil
}

func (s *Service) checkNestingCycle(ctx context.Context, parentID, childID int64) error {
	rows, err := s.store.Reader().QueryContext(ctx, `SELECT recipe_id, includes_recipe_id FROM recipe_nestings`)
	if err != nil {
		return err
	}
	defer rows.Close()
	adj := map[int64][]int64{}
	for rows.Next() {
		var from, to int64
		if err := rows.Scan(&from, &to); err == nil {
			adj[from] = append(adj[from], to)
		}
	}
	// Check if parentID is reachable starting from childID.
	visited := map[int64]bool{}
	stack := []int64{childID}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == parentID {
			return domain.CyclicReference("adding this nested recipe would create a cycle")
		}
		if visited[cur] {
			continue
		}
		visited[cur] = true
		stack = append(stack, adj[cur]...)
	}
	return nil
}

func (s *Service) ListNestings(ctx context.Context, recipeID int64) ([]domain.RecipeNesting, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT rn.id, rn.recipe_id, rn.includes_recipe_id, r.name, rn.servings
		FROM recipe_nestings rn
		JOIN recipes r ON r.id = rn.includes_recipe_id
		WHERE rn.recipe_id = ?
		ORDER BY rn.id ASC
	`, recipeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.RecipeNesting{}
	for rows.Next() {
		var n domain.RecipeNesting
		if err := rows.Scan(&n.ID, &n.RecipeID, &n.IncludesRecipeID, &n.IncludesName, &n.Servings); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Service) DeleteNesting(ctx context.Context, recipeID, nestingID int64) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM recipe_nestings WHERE id = ? AND recipe_id = ?`, nestingID, recipeID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("recipe_nesting", nestingID)
		}
		return nil
	})
}

func scanRecipe(sc interface{ Scan(dest ...any) error }) (domain.Recipe, error) {
	var r domain.Recipe
	var notCheck int
	var prodID sql.NullInt64
	var pic sql.NullString
	err := sc.Scan(&r.ID, &r.Name, &r.Description, &r.BaseServings, &r.DesiredServings,
		&notCheck, &prodID, &r.ProducesProductQty, &pic, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return domain.Recipe{}, err
	}
	r.NotCheckShoppingList = notCheck == 1
	if prodID.Valid {
		v := prodID.Int64
		r.ProducesProductID = &v
	}
	if pic.Valid && pic.String != "" {
		v := pic.String
		r.PictureFileName = &v
	}
	return r, nil
}

func scanIngredient(sc interface{ Scan(dest ...any) error }) (domain.RecipeIngredient, error) {
	var ing domain.RecipeIngredient
	var onlySingle, notCheck, roundUp int
	err := sc.Scan(&ing.ID, &ing.RecipeID, &ing.ProductID, &ing.ProductName, &ing.Amount, &ing.QUID, &ing.UnitName,
		&ing.IngredientGroup, &ing.Note, &ing.VariableAmount, &onlySingle, &notCheck, &ing.PriceFactor, &roundUp, &ing.SortOrder)
	if err != nil {
		return domain.RecipeIngredient{}, err
	}
	ing.OnlyCheckSingleUnitInStock = onlySingle == 1
	ing.NotCheckStockFulfillment = notCheck == 1
	ing.RoundUp = roundUp == 1
	return ing, nil
}
