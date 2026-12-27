package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
	"github.com/DamiaPoquet/armarito/internal/money"
)

// Service manages products, locations, categories, stores, units, conversions, barcodes, and search.
type Service struct {
	store  *db.Store
	graph  *unitgraph.Graph
	events *events.Hub
}

func NewService(store *db.Store, graph *unitgraph.Graph, hub *events.Hub) *Service {
	return &Service{
		store:  store,
		graph:  graph,
		events: hub,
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

// ============================================================================
// LOCATIONS
// ============================================================================

type LocationInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	IsFreezer   bool   `json:"is_freezer"`
	Active      *bool  `json:"active"`
}

func (s *Service) CreateLocation(ctx context.Context, in LocationInput) (domain.Location, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.Location{}, domain.InvalidInput("location name is required")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO locations (name, description, is_freezer, active) VALUES (?, ?, ?, ?)`,
			name, strings.TrimSpace(in.Description), boolToInt(in.IsFreezer), boolToInt(active))
		if err != nil {
			return domain.MapSQLiteError(err, "create location")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.Location{}, err
	}
	loc, err := s.GetLocation(ctx, id)
	if err == nil {
		s.publish("catalog.location.created", loc)
	}
	return loc, err
}

func (s *Service) GetLocation(ctx context.Context, id int64) (domain.Location, error) {
	var l domain.Location
	var isFreezer, active int
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, name, description, is_freezer, active, created_at, updated_at FROM locations WHERE id = ?`, id,
	).Scan(&l.ID, &l.Name, &l.Description, &isFreezer, &active, &l.CreatedAt, &l.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Location{}, domain.NotFound("location", id)
	}
	l.IsFreezer = isFreezer == 1
	l.Active = active == 1
	return l, err
}

func (s *Service) ListLocations(ctx context.Context, includeInactive bool) ([]domain.Location, error) {
	q := `SELECT id, name, description, is_freezer, active, created_at, updated_at FROM locations`
	if !includeInactive {
		q += ` WHERE active = 1`
	}
	q += ` ORDER BY name COLLATE NOCASE ASC`
	rows, err := s.store.Reader().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Location{}
	for rows.Next() {
		var l domain.Location
		var isFreezer, active int
		if err := rows.Scan(&l.ID, &l.Name, &l.Description, &isFreezer, &active, &l.CreatedAt, &l.UpdatedAt); err != nil {
			return nil, err
		}
		l.IsFreezer = isFreezer == 1
		l.Active = active == 1
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Service) UpdateLocation(ctx context.Context, id int64, in LocationInput) (domain.Location, error) {
	cur, err := s.GetLocation(ctx, id)
	if err != nil {
		return domain.Location{}, err
	}
	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	active := cur.Active
	if in.Active != nil {
		active = *in.Active
	}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE locations SET name = ?, description = ?, is_freezer = ?, active = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			name, strings.TrimSpace(in.Description), boolToInt(in.IsFreezer), boolToInt(active), id)
		return domain.MapSQLiteError(err, "update location")
	})
	if err != nil {
		return domain.Location{}, err
	}
	loc, err := s.GetLocation(ctx, id)
	if err == nil {
		s.publish("catalog.location.updated", loc)
	}
	return loc, err
}

func (s *Service) DeleteLocation(ctx context.Context, id int64) error {
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM locations WHERE id = ?`, id)
		if err != nil {
			return domain.MapSQLiteError(err, "delete location")
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("location", id)
		}
		return nil
	})
	if err == nil {
		s.publish("catalog.location.deleted", map[string]any{"id": id})
	}
	return err
}

// ============================================================================
// PRODUCT GROUPS
// ============================================================================

type ProductGroupInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	Active      *bool  `json:"active"`
}

func (s *Service) CreateProductGroup(ctx context.Context, in ProductGroupInput) (domain.ProductGroup, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.ProductGroup{}, domain.InvalidInput("product group name is required")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO product_groups (name, description, sort_order, active) VALUES (?, ?, ?, ?)`,
			name, strings.TrimSpace(in.Description), in.SortOrder, boolToInt(active))
		if err != nil {
			return domain.MapSQLiteError(err, "create product group")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.ProductGroup{}, err
	}
	g, err := s.GetProductGroup(ctx, id)
	if err == nil {
		s.publish("catalog.group.created", g)
	}
	return g, err
}

func (s *Service) GetProductGroup(ctx context.Context, id int64) (domain.ProductGroup, error) {
	var g domain.ProductGroup
	var active int
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, name, description, sort_order, active, created_at, updated_at FROM product_groups WHERE id = ?`, id,
	).Scan(&g.ID, &g.Name, &g.Description, &g.SortOrder, &active, &g.CreatedAt, &g.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProductGroup{}, domain.NotFound("product_group", id)
	}
	g.Active = active == 1
	return g, err
}

func (s *Service) ListProductGroups(ctx context.Context, includeInactive bool) ([]domain.ProductGroup, error) {
	q := `SELECT id, name, description, sort_order, active, created_at, updated_at FROM product_groups`
	if !includeInactive {
		q += ` WHERE active = 1`
	}
	q += ` ORDER BY sort_order ASC, name COLLATE NOCASE ASC`
	rows, err := s.store.Reader().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ProductGroup{}
	for rows.Next() {
		var g domain.ProductGroup
		var active int
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.SortOrder, &active, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, err
		}
		g.Active = active == 1
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Service) UpdateProductGroup(ctx context.Context, id int64, in ProductGroupInput) (domain.ProductGroup, error) {
	cur, err := s.GetProductGroup(ctx, id)
	if err != nil {
		return domain.ProductGroup{}, err
	}
	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	active := cur.Active
	if in.Active != nil {
		active = *in.Active
	}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE product_groups SET name = ?, description = ?, sort_order = ?, active = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			name, strings.TrimSpace(in.Description), in.SortOrder, boolToInt(active), id)
		return domain.MapSQLiteError(err, "update product group")
	})
	if err != nil {
		return domain.ProductGroup{}, err
	}
	g, err := s.GetProductGroup(ctx, id)
	if err == nil {
		s.publish("catalog.group.updated", g)
	}
	return g, err
}

func (s *Service) DeleteProductGroup(ctx context.Context, id int64) error {
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM product_groups WHERE id = ?`, id)
		if err != nil {
			return domain.MapSQLiteError(err, "delete product group")
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("product_group", id)
		}
		return nil
	})
	if err == nil {
		s.publish("catalog.group.deleted", map[string]any{"id": id})
	}
	return err
}

// ============================================================================
// SHOPPING LOCATIONS (STORES)
// ============================================================================

type ShoppingLocationInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      *bool  `json:"active"`
}

func (s *Service) CreateShoppingLocation(ctx context.Context, in ShoppingLocationInput) (domain.ShoppingLocation, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.ShoppingLocation{}, domain.InvalidInput("shopping location name is required")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO shopping_locations (name, description, active) VALUES (?, ?, ?)`,
			name, strings.TrimSpace(in.Description), boolToInt(active))
		if err != nil {
			return domain.MapSQLiteError(err, "create shopping location")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.ShoppingLocation{}, err
	}
	return s.GetShoppingLocation(ctx, id)
}

func (s *Service) GetShoppingLocation(ctx context.Context, id int64) (domain.ShoppingLocation, error) {
	var sl domain.ShoppingLocation
	var active int
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, name, description, active, created_at, updated_at FROM shopping_locations WHERE id = ?`, id,
	).Scan(&sl.ID, &sl.Name, &sl.Description, &active, &sl.CreatedAt, &sl.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ShoppingLocation{}, domain.NotFound("shopping_location", id)
	}
	sl.Active = active == 1
	return sl, err
}

func (s *Service) ListShoppingLocations(ctx context.Context, includeInactive bool) ([]domain.ShoppingLocation, error) {
	q := `SELECT id, name, description, active, created_at, updated_at FROM shopping_locations`
	if !includeInactive {
		q += ` WHERE active = 1`
	}
	q += ` ORDER BY name COLLATE NOCASE ASC`
	rows, err := s.store.Reader().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ShoppingLocation{}
	for rows.Next() {
		var sl domain.ShoppingLocation
		var active int
		if err := rows.Scan(&sl.ID, &sl.Name, &sl.Description, &active, &sl.CreatedAt, &sl.UpdatedAt); err != nil {
			return nil, err
		}
		sl.Active = active == 1
		out = append(out, sl)
	}
	return out, rows.Err()
}

func (s *Service) UpdateShoppingLocation(ctx context.Context, id int64, in ShoppingLocationInput) (domain.ShoppingLocation, error) {
	cur, err := s.GetShoppingLocation(ctx, id)
	if err != nil {
		return domain.ShoppingLocation{}, err
	}
	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	active := cur.Active
	if in.Active != nil {
		active = *in.Active
	}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE shopping_locations SET name = ?, description = ?, active = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			name, strings.TrimSpace(in.Description), boolToInt(active), id)
		return domain.MapSQLiteError(err, "update shopping location")
	})
	if err != nil {
		return domain.ShoppingLocation{}, err
	}
	return s.GetShoppingLocation(ctx, id)
}

func (s *Service) DeleteShoppingLocation(ctx context.Context, id int64) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM shopping_locations WHERE id = ?`, id)
		if err != nil {
			return domain.MapSQLiteError(err, "delete shopping location")
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("shopping_location", id)
		}
		return nil
	})
}

// ============================================================================
// QUANTITY UNITS & CONVERSIONS
// ============================================================================

type QuantityUnitInput struct {
	Name        string `json:"name"`
	NamePlural  string `json:"name_plural"`
	Description string `json:"description"`
	Active      *bool  `json:"active"`
}

func (s *Service) CreateQuantityUnit(ctx context.Context, in QuantityUnitInput) (domain.QuantityUnit, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.QuantityUnit{}, domain.InvalidInput("quantity unit name is required")
	}
	plural := strings.TrimSpace(in.NamePlural)
	if plural == "" {
		plural = name
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO quantity_units (name, name_plural, description, active) VALUES (?, ?, ?, ?)`,
			name, plural, strings.TrimSpace(in.Description), boolToInt(active))
		if err != nil {
			return domain.MapSQLiteError(err, "create quantity unit")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.QuantityUnit{}, err
	}
	u, err := s.GetQuantityUnit(ctx, id)
	if err == nil {
		s.publish("catalog.unit.created", u)
	}
	return u, err
}

func (s *Service) GetQuantityUnit(ctx context.Context, id int64) (domain.QuantityUnit, error) {
	var q domain.QuantityUnit
	var active int
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, name, name_plural, description, active, created_at, updated_at FROM quantity_units WHERE id = ?`, id,
	).Scan(&q.ID, &q.Name, &q.NamePlural, &q.Description, &active, &q.CreatedAt, &q.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.QuantityUnit{}, domain.NotFound("quantity_unit", id)
	}
	q.Active = active == 1
	return q, err
}

func (s *Service) ListQuantityUnits(ctx context.Context, includeInactive bool) ([]domain.QuantityUnit, error) {
	q := `SELECT id, name, name_plural, description, active, created_at, updated_at FROM quantity_units`
	if !includeInactive {
		q += ` WHERE active = 1`
	}
	q += ` ORDER BY name COLLATE NOCASE ASC`
	rows, err := s.store.Reader().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.QuantityUnit{}
	for rows.Next() {
		var u domain.QuantityUnit
		var active int
		if err := rows.Scan(&u.ID, &u.Name, &u.NamePlural, &u.Description, &active, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.Active = active == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Service) UpdateQuantityUnit(ctx context.Context, id int64, in QuantityUnitInput) (domain.QuantityUnit, error) {
	cur, err := s.GetQuantityUnit(ctx, id)
	if err != nil {
		return domain.QuantityUnit{}, err
	}
	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	plural := cur.NamePlural
	if strings.TrimSpace(in.NamePlural) != "" {
		plural = strings.TrimSpace(in.NamePlural)
	}
	active := cur.Active
	if in.Active != nil {
		active = *in.Active
	}
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE quantity_units SET name = ?, name_plural = ?, description = ?, active = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			name, plural, strings.TrimSpace(in.Description), boolToInt(active), id)
		return domain.MapSQLiteError(err, "update quantity unit")
	})
	if err != nil {
		return domain.QuantityUnit{}, err
	}
	u, err := s.GetQuantityUnit(ctx, id)
	if err == nil {
		s.publish("catalog.unit.updated", u)
	}
	return u, err
}

func (s *Service) DeleteQuantityUnit(ctx context.Context, id int64) error {
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM quantity_units WHERE id = ?`, id)
		if err != nil {
			return domain.MapSQLiteError(err, "delete quantity unit")
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("quantity_unit", id)
		}
		return nil
	})
	if err == nil {
		if s.graph != nil {
			_ = s.graph.Reload(ctx, s.store.Reader())
		}
		s.publish("catalog.unit.deleted", map[string]any{"id": id})
	}
	return err
}

type UnitConversionInput struct {
	FromQUID  int64   `json:"from_qu_id"`
	ToQUID    int64   `json:"to_qu_id"`
	Factor    float64 `json:"factor"`
	ProductID *int64  `json:"product_id"`
}

func (s *Service) CreateUnitConversion(ctx context.Context, in UnitConversionInput) (domain.UnitConversion, error) {
	if in.FromQUID <= 0 || in.ToQUID <= 0 {
		return domain.UnitConversion{}, domain.InvalidInput("from_qu_id and to_qu_id are required")
	}
	if in.FromQUID == in.ToQUID {
		return domain.UnitConversion{}, domain.InvalidInput("from_qu_id and to_qu_id must differ")
	}
	if in.Factor <= 0 {
		return domain.UnitConversion{}, domain.InvalidInput("factor must be > 0")
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO quantity_unit_conversions (from_qu_id, to_qu_id, factor, product_id) VALUES (?, ?, ?, ?)`,
			in.FromQUID, in.ToQUID, in.Factor, in.ProductID)
		if err != nil {
			return domain.MapSQLiteError(err, "create unit conversion")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.UnitConversion{}, err
	}
	if s.graph != nil {
		_ = s.graph.Reload(ctx, s.store.Reader())
	}
	c, err := s.GetUnitConversion(ctx, id)
	if err == nil {
		s.publish("catalog.conversion.created", c)
	}
	return c, err
}

func (s *Service) GetUnitConversion(ctx context.Context, id int64) (domain.UnitConversion, error) {
	var c domain.UnitConversion
	var pid sql.NullInt64
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, from_qu_id, to_qu_id, factor, product_id, created_at FROM quantity_unit_conversions WHERE id = ?`, id,
	).Scan(&c.ID, &c.FromQUID, &c.ToQUID, &c.Factor, &pid, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.UnitConversion{}, domain.NotFound("unit_conversion", id)
	}
	if pid.Valid {
		v := pid.Int64
		c.ProductID = &v
	}
	return c, err
}

func (s *Service) ListUnitConversions(ctx context.Context, productID *int64) ([]domain.UnitConversion, error) {
	var rows *sql.Rows
	var err error
	if productID != nil {
		rows, err = s.store.Reader().QueryContext(ctx,
			`SELECT id, from_qu_id, to_qu_id, factor, product_id, created_at FROM quantity_unit_conversions WHERE product_id = ? OR product_id IS NULL ORDER BY product_id DESC, id ASC`, *productID)
	} else {
		rows, err = s.store.Reader().QueryContext(ctx,
			`SELECT id, from_qu_id, to_qu_id, factor, product_id, created_at FROM quantity_unit_conversions ORDER BY product_id ASC, id ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.UnitConversion{}
	for rows.Next() {
		var c domain.UnitConversion
		var pid sql.NullInt64
		if err := rows.Scan(&c.ID, &c.FromQUID, &c.ToQUID, &c.Factor, &pid, &c.CreatedAt); err != nil {
			return nil, err
		}
		if pid.Valid {
			v := pid.Int64
			c.ProductID = &v
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) DeleteUnitConversion(ctx context.Context, id int64) error {
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM quantity_unit_conversions WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("unit_conversion", id)
		}
		return nil
	})
	if err == nil && s.graph != nil {
		_ = s.graph.Reload(ctx, s.store.Reader())
		s.publish("catalog.conversion.deleted", map[string]any{"id": id})
	}
	return err
}

// ============================================================================
// PRODUCTS
// ============================================================================

type ProductInput struct {
	Name                               string         `json:"name"`
	Description                        string         `json:"description"`
	Active                             *bool          `json:"active"`
	ParentProductID                    *int64         `json:"parent_product_id"`
	ProductGroupID                     *int64         `json:"product_group_id"`
	LocationID                         int64          `json:"location_id"`
	DefaultConsumeLocationID           *int64         `json:"default_consume_location_id"`
	MoveOnOpen                         bool           `json:"move_on_open"`
	ShoppingLocationID                 *int64         `json:"shopping_location_id"`
	QUIDStock                          int64          `json:"qu_id_stock"`
	QUIDPurchase                       int64          `json:"qu_id_purchase"`
	QUIDConsume                        int64          `json:"qu_id_consume"`
	QUIDPrice                          int64          `json:"qu_id_price"`
	MinStockAmount                     float64        `json:"min_stock_amount"`
	CumulateMinStockOfChildren         bool           `json:"cumulate_min_stock_of_children"`
	DueType                            domain.DueType `json:"due_type"`
	DefaultBestBeforeDays              int            `json:"default_best_before_days"`
	DefaultBestBeforeDaysAfterOpen     int            `json:"default_best_before_days_after_open"`
	DefaultBestBeforeDaysAfterFreezing int            `json:"default_best_before_days_after_freezing"`
	DefaultBestBeforeDaysAfterThawing  int            `json:"default_best_before_days_after_thawing"`
	ShouldNotBeFrozen                  bool           `json:"should_not_be_frozen"`
	TreatOpenedAsOutOfStock            *bool          `json:"treat_opened_as_out_of_stock"`
	DisableOpen                        bool           `json:"disable_open"`
	NoOwnStock                         bool           `json:"no_own_stock"`
	HideOnStockOverview                bool           `json:"hide_on_stock_overview"`
	NotCheckStockFulfillmentForRecipes bool           `json:"not_check_stock_fulfillment_for_recipes"`
	EnableTareWeight                   bool           `json:"enable_tare_weight"`
	TareWeight                         float64        `json:"tare_weight"`
	Calories                           float64        `json:"calories"`
	QuickConsumeAmount                 float64        `json:"quick_consume_amount"`
	QuickOpenAmount                    float64        `json:"quick_open_amount"`
	PictureFileName                    *string        `json:"picture_file_name"`
	Barcode                            string         `json:"barcode,omitempty"`
}

const productSelectCols = `
	id, name, description, active, parent_product_id, product_group_id,
	location_id, default_consume_location_id, move_on_open, shopping_location_id,
	qu_id_stock, qu_id_purchase, qu_id_consume, qu_id_price,
	min_stock_amount, cumulate_min_stock_of_children, due_type,
	default_best_before_days, default_best_before_days_after_open,
	default_best_before_days_after_freezing, default_best_before_days_after_thawing,
	should_not_be_frozen, treat_opened_as_out_of_stock, disable_open, no_own_stock,
	hide_on_stock_overview, not_check_stock_fulfillment_for_recipes,
	enable_tare_weight, tare_weight, calories, quick_consume_amount, quick_open_amount,
	picture_file_name, created_at, updated_at
`

func scanProduct(sc interface{ Scan(dest ...any) error }) (domain.Product, error) {
	var p domain.Product
	var active, moveOnOpen, cumulate, shouldNotFreeze, treatOpened, disableOpen, noOwn, hideOverview, notCheckRecipe, enableTare int
	var parentID, groupID, consumeLocID, shopLocID sql.NullInt64
	var pic sql.NullString
	err := sc.Scan(
		&p.ID, &p.Name, &p.Description, &active, &parentID, &groupID,
		&p.LocationID, &consumeLocID, &moveOnOpen, &shopLocID,
		&p.QUIDStock, &p.QUIDPurchase, &p.QUIDConsume, &p.QUIDPrice,
		&p.MinStockAmount, &cumulate, &p.DueType,
		&p.DefaultBestBeforeDays, &p.DefaultBestBeforeDaysAfterOpen,
		&p.DefaultBestBeforeDaysAfterFreezing, &p.DefaultBestBeforeDaysAfterThawing,
		&shouldNotFreeze, &treatOpened, &disableOpen, &noOwn,
		&hideOverview, &notCheckRecipe,
		&enableTare, &p.TareWeight, &p.Calories, &p.QuickConsumeAmount, &p.QuickOpenAmount,
		&pic, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return domain.Product{}, err
	}
	p.Active = active == 1
	p.MoveOnOpen = moveOnOpen == 1
	p.CumulateMinStockOfChildren = cumulate == 1
	p.ShouldNotBeFrozen = shouldNotFreeze == 1
	p.TreatOpenedAsOutOfStock = treatOpened == 1
	p.DisableOpen = disableOpen == 1
	p.NoOwnStock = noOwn == 1
	p.HideOnStockOverview = hideOverview == 1
	p.NotCheckStockFulfillmentForRecipes = notCheckRecipe == 1
	p.EnableTareWeight = enableTare == 1
	if parentID.Valid {
		v := parentID.Int64
		p.ParentProductID = &v
	}
	if groupID.Valid {
		v := groupID.Int64
		p.ProductGroupID = &v
	}
	if consumeLocID.Valid {
		v := consumeLocID.Int64
		p.DefaultConsumeLocationID = &v
	}
	if shopLocID.Valid {
		v := shopLocID.Int64
		p.ShoppingLocationID = &v
	}
	if pic.Valid && pic.String != "" {
		v := pic.String
		p.PictureFileName = &v
	}
	return p, nil
}

func (s *Service) CreateProduct(ctx context.Context, in ProductInput) (domain.Product, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.Product{}, domain.InvalidInput("product name is required")
	}
	if in.LocationID <= 0 || in.QUIDStock <= 0 {
		return domain.Product{}, domain.InvalidInput("location_id and qu_id_stock are required")
	}
	if in.QUIDPurchase <= 0 {
		in.QUIDPurchase = in.QUIDStock
	}
	if in.QUIDConsume <= 0 {
		in.QUIDConsume = in.QUIDStock
	}
	if in.QUIDPrice <= 0 {
		in.QUIDPrice = in.QUIDPurchase
	}
	if in.DueType == "" {
		in.DueType = domain.DueTypeBestBefore
	}
	if in.DueType != domain.DueTypeBestBefore && in.DueType != domain.DueTypeExpiration {
		return domain.Product{}, domain.InvalidInput("due_type must be best_before or expiration")
	}
	if in.QuickConsumeAmount <= 0 {
		in.QuickConsumeAmount = 1
	}
	if in.QuickOpenAmount <= 0 {
		in.QuickOpenAmount = 1
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	treatOpened := true
	if in.TreatOpenedAsOutOfStock != nil {
		treatOpened = *in.TreatOpenedAsOutOfStock
	}

	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO products (
				name, description, active, parent_product_id, product_group_id,
				location_id, default_consume_location_id, move_on_open, shopping_location_id,
				qu_id_stock, qu_id_purchase, qu_id_consume, qu_id_price,
				min_stock_amount, cumulate_min_stock_of_children, due_type,
				default_best_before_days, default_best_before_days_after_open,
				default_best_before_days_after_freezing, default_best_before_days_after_thawing,
				should_not_be_frozen, treat_opened_as_out_of_stock, disable_open, no_own_stock,
				hide_on_stock_overview, not_check_stock_fulfillment_for_recipes,
				enable_tare_weight, tare_weight, calories, quick_consume_amount, quick_open_amount,
				picture_file_name
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			name, strings.TrimSpace(in.Description), boolToInt(active), in.ParentProductID, in.ProductGroupID,
			in.LocationID, in.DefaultConsumeLocationID, boolToInt(in.MoveOnOpen), in.ShoppingLocationID,
			in.QUIDStock, in.QUIDPurchase, in.QUIDConsume, in.QUIDPrice,
			in.MinStockAmount, boolToInt(in.CumulateMinStockOfChildren), string(in.DueType),
			in.DefaultBestBeforeDays, in.DefaultBestBeforeDaysAfterOpen,
			in.DefaultBestBeforeDaysAfterFreezing, in.DefaultBestBeforeDaysAfterThawing,
			boolToInt(in.ShouldNotBeFrozen), boolToInt(treatOpened), boolToInt(in.DisableOpen), boolToInt(in.NoOwnStock),
			boolToInt(in.HideOnStockOverview), boolToInt(in.NotCheckStockFulfillmentForRecipes),
			boolToInt(in.EnableTareWeight), in.TareWeight, in.Calories, in.QuickConsumeAmount, in.QuickOpenAmount,
			in.PictureFileName,
		)
		if err != nil {
			return domain.MapSQLiteError(err, "create product")
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		if code := strings.TrimSpace(in.Barcode); code != "" {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO product_barcodes (product_id, barcode, note) VALUES (?, ?, '')`,
				id, code); err != nil {
				return domain.MapSQLiteError(err, "create barcode")
			}
		}
		return nil
	})
	if err != nil {
		return domain.Product{}, err
	}
	p, err := s.GetProduct(ctx, id)
	if err == nil {
		s.publish("catalog.product.created", p)
	}
	return p, err
}

func (s *Service) GetProduct(ctx context.Context, id int64) (domain.Product, error) {
	row := s.store.Reader().QueryRowContext(ctx, `SELECT `+productSelectCols+` FROM products WHERE id = ?`, id)
	p, err := scanProduct(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Product{}, domain.NotFound("product", id)
	}
	return p, err
}

func (s *Service) ListProducts(ctx context.Context, includeInactive bool) ([]domain.Product, error) {
	q := `SELECT ` + productSelectCols + ` FROM products`
	if !includeInactive {
		q += ` WHERE active = 1`
	}
	q += ` ORDER BY name COLLATE NOCASE ASC`
	rows, err := s.store.Reader().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Product{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) UpdateProduct(ctx context.Context, id int64, in ProductInput) (domain.Product, error) {
	cur, err := s.GetProduct(ctx, id)
	if err != nil {
		return domain.Product{}, err
	}
	// Check parent cycle if parent_product_id is specified.
	if in.ParentProductID != nil {
		if *in.ParentProductID == id {
			return domain.Product{}, domain.CyclicReference("product cannot be its own parent")
		}
		if err := s.checkParentCycle(ctx, id, *in.ParentProductID); err != nil {
			return domain.Product{}, err
		}
	}

	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	locID := cur.LocationID
	if in.LocationID > 0 {
		locID = in.LocationID
	}
	quStock := cur.QUIDStock
	if in.QUIDStock > 0 {
		quStock = in.QUIDStock
	}
	quPurchase := cur.QUIDPurchase
	if in.QUIDPurchase > 0 {
		quPurchase = in.QUIDPurchase
	}
	quConsume := cur.QUIDConsume
	if in.QUIDConsume > 0 {
		quConsume = in.QUIDConsume
	}
	quPrice := cur.QUIDPrice
	if in.QUIDPrice > 0 {
		quPrice = in.QUIDPrice
	}
	dueType := cur.DueType
	if in.DueType != "" {
		dueType = in.DueType
	}
	active := cur.Active
	if in.Active != nil {
		active = *in.Active
	}
	treatOpened := cur.TreatOpenedAsOutOfStock
	if in.TreatOpenedAsOutOfStock != nil {
		treatOpened = *in.TreatOpenedAsOutOfStock
	}
	quickConsume := in.QuickConsumeAmount
	if quickConsume <= 0 {
		quickConsume = cur.QuickConsumeAmount
	}
	quickOpen := in.QuickOpenAmount
	if quickOpen <= 0 {
		quickOpen = cur.QuickOpenAmount
	}

	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE products SET
				name = ?, description = ?, active = ?, parent_product_id = ?, product_group_id = ?,
				location_id = ?, default_consume_location_id = ?, move_on_open = ?, shopping_location_id = ?,
				qu_id_stock = ?, qu_id_purchase = ?, qu_id_consume = ?, qu_id_price = ?,
				min_stock_amount = ?, cumulate_min_stock_of_children = ?, due_type = ?,
				default_best_before_days = ?, default_best_before_days_after_open = ?,
				default_best_before_days_after_freezing = ?, default_best_before_days_after_thawing = ?,
				should_not_be_frozen = ?, treat_opened_as_out_of_stock = ?, disable_open = ?, no_own_stock = ?,
				hide_on_stock_overview = ?, not_check_stock_fulfillment_for_recipes = ?,
				enable_tare_weight = ?, tare_weight = ?, calories = ?, quick_consume_amount = ?, quick_open_amount = ?,
				picture_file_name = COALESCE(?, picture_file_name),
				updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE id = ?
		`,
			name, strings.TrimSpace(in.Description), boolToInt(active), in.ParentProductID, in.ProductGroupID,
			locID, in.DefaultConsumeLocationID, boolToInt(in.MoveOnOpen), in.ShoppingLocationID,
			quStock, quPurchase, quConsume, quPrice,
			in.MinStockAmount, boolToInt(in.CumulateMinStockOfChildren), string(dueType),
			in.DefaultBestBeforeDays, in.DefaultBestBeforeDaysAfterOpen,
			in.DefaultBestBeforeDaysAfterFreezing, in.DefaultBestBeforeDaysAfterThawing,
			boolToInt(in.ShouldNotBeFrozen), boolToInt(treatOpened), boolToInt(in.DisableOpen), boolToInt(in.NoOwnStock),
			boolToInt(in.HideOnStockOverview), boolToInt(in.NotCheckStockFulfillmentForRecipes),
			boolToInt(in.EnableTareWeight), in.TareWeight, in.Calories, quickConsume, quickOpen,
			in.PictureFileName, id,
		)
		return domain.MapSQLiteError(err, "update product")
	})
	if err != nil {
		return domain.Product{}, err
	}
	p, err := s.GetProduct(ctx, id)
	if err == nil {
		s.publish("catalog.product.updated", p)
	}
	return p, err
}

func (s *Service) checkParentCycle(ctx context.Context, productID, candidateParentID int64) error {
	seen := map[int64]bool{productID: true}
	cur := candidateParentID
	for cur > 0 {
		if seen[cur] {
			return domain.CyclicReference("parent_product_id would introduce a product hierarchy cycle")
		}
		seen[cur] = true
		var next sql.NullInt64
		err := s.store.Reader().QueryRowContext(ctx, `SELECT parent_product_id FROM products WHERE id = ?`, cur).Scan(&next)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFound("parent_product", cur)
		}
		if err != nil {
			return err
		}
		if !next.Valid {
			return nil
		}
		cur = next.Int64
	}
	return nil
}

func (s *Service) CopyProduct(ctx context.Context, id int64) (domain.Product, error) {
	src, err := s.GetProduct(ctx, id)
	if err != nil {
		return domain.Product{}, err
	}
	active := src.Active
	treat := src.TreatOpenedAsOutOfStock
	newName := src.Name + " (Copy)"
	for suffix := 2; suffix < 100; suffix++ {
		var exists int
		_ = s.store.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE name = ?`, newName).Scan(&exists)
		if exists == 0 {
			break
		}
		newName = fmt.Sprintf("%s (Copy %d)", src.Name, suffix)
	}
	return s.CreateProduct(ctx, ProductInput{
		Name:                               newName,
		Description:                        src.Description,
		Active:                             &active,
		ParentProductID:                    src.ParentProductID,
		ProductGroupID:                     src.ProductGroupID,
		LocationID:                         src.LocationID,
		DefaultConsumeLocationID:           src.DefaultConsumeLocationID,
		MoveOnOpen:                         src.MoveOnOpen,
		ShoppingLocationID:                 src.ShoppingLocationID,
		QUIDStock:                          src.QUIDStock,
		QUIDPurchase:                       src.QUIDPurchase,
		QUIDConsume:                        src.QUIDConsume,
		QUIDPrice:                          src.QUIDPrice,
		MinStockAmount:                     src.MinStockAmount,
		CumulateMinStockOfChildren:         src.CumulateMinStockOfChildren,
		DueType:                            src.DueType,
		DefaultBestBeforeDays:              src.DefaultBestBeforeDays,
		DefaultBestBeforeDaysAfterOpen:     src.DefaultBestBeforeDaysAfterOpen,
		DefaultBestBeforeDaysAfterFreezing: src.DefaultBestBeforeDaysAfterFreezing,
		DefaultBestBeforeDaysAfterThawing:  src.DefaultBestBeforeDaysAfterThawing,
		ShouldNotBeFrozen:                  src.ShouldNotBeFrozen,
		TreatOpenedAsOutOfStock:            &treat,
		DisableOpen:                        src.DisableOpen,
		NoOwnStock:                         src.NoOwnStock,
		HideOnStockOverview:                src.HideOnStockOverview,
		NotCheckStockFulfillmentForRecipes: src.NotCheckStockFulfillmentForRecipes,
		EnableTareWeight:                   src.EnableTareWeight,
		TareWeight:                         src.TareWeight,
		Calories:                           src.Calories,
		QuickConsumeAmount:                 src.QuickConsumeAmount,
		QuickOpenAmount:                    src.QuickOpenAmount,
	})
}

func (s *Service) DeleteProduct(ctx context.Context, id int64) error {
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM products WHERE id = ?`, id)
		if err != nil {
			return domain.MapSQLiteError(err, "delete product")
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("product", id)
		}
		return nil
	})
	if err == nil {
		s.publish("catalog.product.deleted", map[string]any{"id": id})
	}
	return err
}

// SetProductPicture attaches or clears a product's picture filename.
func (s *Service) SetProductPicture(ctx context.Context, id int64, filename *string) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE products SET picture_file_name = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, filename, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("product", id)
		}
		return nil
	})
}

// ============================================================================
// PRODUCT BARCODES
// ============================================================================

type BarcodeInput struct {
	Barcode            string   `json:"barcode"`
	QUID               *int64   `json:"qu_id"`
	Amount             *float64 `json:"amount"`
	ShoppingLocationID *int64   `json:"shopping_location_id"`
	LastPrice          *float64 `json:"last_price"`
	Note               string   `json:"note"`
}

func (s *Service) CreateBarcode(ctx context.Context, productID int64, in BarcodeInput) (domain.ProductBarcode, error) {
	code := strings.TrimSpace(in.Barcode)
	if code == "" {
		return domain.ProductBarcode{}, domain.InvalidInput("barcode is required")
	}
	var priceMicros *money.Micros
	if in.LastPrice != nil {
		m := money.FromFloat(*in.LastPrice)
		priceMicros = &m
	}
	var id int64
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO product_barcodes (product_id, barcode, qu_id, amount, shopping_location_id, last_price_micros, note) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			productID, code, in.QUID, in.Amount, in.ShoppingLocationID, priceMicros, strings.TrimSpace(in.Note))
		if err != nil {
			return domain.MapSQLiteError(err, "create barcode")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.ProductBarcode{}, err
	}
	return s.GetBarcode(ctx, id)
}

func (s *Service) GetBarcode(ctx context.Context, id int64) (domain.ProductBarcode, error) {
	return s.scanOneBarcode(s.store.Reader().QueryRowContext(ctx,
		`SELECT id, product_id, barcode, qu_id, amount, shopping_location_id, last_price_micros, note, created_at FROM product_barcodes WHERE id = ?`, id), id)
}

func (s *Service) FindByBarcode(ctx context.Context, code string) (domain.ProductBarcode, error) {
	code = strings.TrimSpace(code)
	return s.scanOneBarcode(s.store.Reader().QueryRowContext(ctx,
		`SELECT id, product_id, barcode, qu_id, amount, shopping_location_id, last_price_micros, note, created_at FROM product_barcodes WHERE barcode = ?`, code), code)
}

func (s *Service) ListProductBarcodes(ctx context.Context, productID int64) ([]domain.ProductBarcode, error) {
	rows, err := s.store.Reader().QueryContext(ctx,
		`SELECT id, product_id, barcode, qu_id, amount, shopping_location_id, last_price_micros, note, created_at FROM product_barcodes WHERE product_id = ? ORDER BY id ASC`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ProductBarcode{}
	for rows.Next() {
		b, err := scanBarcodeRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Service) DeleteBarcode(ctx context.Context, id int64) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM product_barcodes WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("product_barcode", id)
		}
		return nil
	})
}

func (s *Service) scanOneBarcode(row *sql.Row, key any) (domain.ProductBarcode, error) {
	b, err := scanBarcodeRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProductBarcode{}, domain.NotFound("barcode", key)
	}
	return b, err
}

func scanBarcodeRow(sc interface{ Scan(dest ...any) error }) (domain.ProductBarcode, error) {
	var b domain.ProductBarcode
	var quID, shopLocID, priceMicros sql.NullInt64
	var amount sql.NullFloat64
	err := sc.Scan(&b.ID, &b.ProductID, &b.Barcode, &quID, &amount, &shopLocID, &priceMicros, &b.Note, &b.CreatedAt)
	if err != nil {
		return domain.ProductBarcode{}, err
	}
	if quID.Valid {
		v := quID.Int64
		b.QUID = &v
	}
	if amount.Valid {
		v := amount.Float64
		b.Amount = &v
	}
	if shopLocID.Valid {
		v := shopLocID.Int64
		b.ShoppingLocationID = &v
	}
	if priceMicros.Valid {
		m := money.Micros(priceMicros.Int64)
		b.LastPriceMicros = &m
		f := m.Float64()
		b.LastPrice = &f
	}
	return b, nil
}

// ============================================================================
// SEARCH
// ============================================================================

// Search finds matching products, recipes, and barcodes by prefix or keyword.
func (s *Service) Search(ctx context.Context, rawQuery string, limit int) (domain.SearchResults, error) {
	q := strings.TrimSpace(rawQuery)
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	res := domain.SearchResults{
		Query:    q,
		Products: []domain.Product{},
		Recipes:  []domain.Recipe{},
		Barcodes: []domain.ProductBarcode{},
	}
	if q == "" {
		return res, nil
	}

	ftsExpr := buildFTSQuery(q)

	// 1. Products via FTS5
	if ftsExpr != "" {
		pRows, err := s.store.Reader().QueryContext(ctx, `
			SELECT `+prefixCols("p", productSelectCols)+`
			FROM products_fts f
			JOIN products p ON p.id = f.rowid
			WHERE products_fts MATCH ? AND p.active = 1
			ORDER BY bm25(products_fts) ASC
			LIMIT ?
		`, ftsExpr, limit)
		if err == nil {
			for pRows.Next() {
				if p, err := scanProduct(pRows); err == nil {
					res.Products = append(res.Products, p)
				}
			}
			_ = pRows.Close()
		}

		// 2. Recipes via FTS5
		rRows, err := s.store.Reader().QueryContext(ctx, `
			SELECT r.id, r.name, r.description, r.base_servings, r.desired_servings,
			       r.not_check_shopping_list, r.produces_product_id, r.produces_product_qty,
			       r.picture_file_name, r.created_at, r.updated_at
			FROM recipes_fts f
			JOIN recipes r ON r.id = f.rowid
			WHERE recipes_fts MATCH ?
			ORDER BY bm25(recipes_fts) ASC
			LIMIT ?
		`, ftsExpr, limit)
		if err == nil {
			for rRows.Next() {
				var r domain.Recipe
				var notCheck int
				var prodID sql.NullInt64
				var pic sql.NullString
				if err := rRows.Scan(&r.ID, &r.Name, &r.Description, &r.BaseServings, &r.DesiredServings,
					&notCheck, &prodID, &r.ProducesProductQty, &pic, &r.CreatedAt, &r.UpdatedAt); err == nil {
					r.NotCheckShoppingList = notCheck == 1
					if prodID.Valid {
						v := prodID.Int64
						r.ProducesProductID = &v
					}
					if pic.Valid && pic.String != "" {
						v := pic.String
						r.PictureFileName = &v
					}
					res.Recipes = append(res.Recipes, r)
				}
			}
			_ = rRows.Close()
		}
	}

	// 3. Barcode prefix/exact match
	bRows, err := s.store.Reader().QueryContext(ctx, `
		SELECT id, product_id, barcode, qu_id, amount, shopping_location_id, last_price_micros, note, created_at
		FROM product_barcodes
		WHERE barcode LIKE ?
		ORDER BY (barcode = ?) DESC, barcode ASC
		LIMIT ?
	`, q+"%", q, limit)
	if err == nil {
		for bRows.Next() {
			if b, err := scanBarcodeRow(bRows); err == nil {
				res.Barcodes = append(res.Barcodes, b)
			}
		}
		_ = bRows.Close()
	}

	return res, nil
}

func buildFTSQuery(input string) string {
	tokens := strings.Fields(input)
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		cleaned := strings.ReplaceAll(tok, `"`, "")
		cleaned = strings.TrimSpace(cleaned)
		if cleaned == "" {
			continue
		}
		parts = append(parts, `"`+cleaned+`"*`)
	}
	return strings.Join(parts, " ")
}

func prefixCols(alias, cols string) string {
	fields := strings.Split(cols, ",")
	for i, f := range fields {
		fields[i] = alias + "." + strings.TrimSpace(f)
	}
	return strings.Join(fields, ", ")
}
