package domain

import (
	"github.com/DamiaPoquet/armarito/internal/money"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

// DueType controls whether a product passing its due date is "overdue" (best_before)
// or "expired" (expiration / use-by).
type DueType string

const (
	DueTypeBestBefore DueType = "best_before"
	DueTypeExpiration DueType = "expiration"
)

// TransactionType enumerates canonical stock ledger mutation types.
type TransactionType string

const (
	TxPurchase            TransactionType = "purchase"
	TxConsume             TransactionType = "consume"
	TxOpen                TransactionType = "open"
	TxTransferFrom        TransactionType = "transfer_from"
	TxTransferTo          TransactionType = "transfer_to"
	TxInventoryCorrection TransactionType = "inventory_correction"
	TxSelfProduction      TransactionType = "self_production"
	TxEditOld             TransactionType = "edit_old"
	TxEditNew             TransactionType = "edit_new"
)

// UserRole defines coarse RBAC roles.
type UserRole string

const (
	RoleAdmin    UserRole = "admin"
	RoleMember   UserRole = "member"
	RoleReadOnly UserRole = "readonly"
)

// User represents a household user account.
type User struct {
	ID          int64    `json:"id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Role        UserRole `json:"role"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// APIKey represents a scoped bearer API/MCP key (secret is only shown at creation).
type APIKey struct {
	ID         int64    `json:"id"`
	UserID     int64    `json:"user_id"`
	Name       string   `json:"name"`
	KeyPrefix  string   `json:"key_prefix"`
	Scopes     []string `json:"scopes"`
	LastUsedAt *string  `json:"last_used_at"`
	ExpiresAt  *string  `json:"expires_at"`
	CreatedAt  string   `json:"created_at"`
}

// Location is a storage place (Pantry, Fridge, Chest Freezer, etc.).
type Location struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	IsFreezer   bool   `json:"is_freezer"`
	Active      bool   `json:"active"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// ProductGroup categorizes products (Produce, Dairy, Grains, Spices, etc.).
type ProductGroup struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	Active      bool   `json:"active"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// ShoppingLocation represents a grocery store or supplier.
type ShoppingLocation struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      bool   `json:"active"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// QuantityUnit represents a unit of measure (Piece, Gram, Kilogram, Liter, Pack).
type QuantityUnit struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	NamePlural  string `json:"name_plural"`
	Description string `json:"description"`
	Active      bool   `json:"active"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// FormatName returns singular for amount == 1 and plural otherwise.
func (q QuantityUnit) FormatName(amount float64) string {
	if amount == 1 || q.NamePlural == "" {
		return q.Name
	}
	return q.NamePlural
}

// UnitConversion maps 1 FromQU = Factor * ToQU globally or for a single product.
type UnitConversion struct {
	ID        int64   `json:"id"`
	FromQUID  int64   `json:"from_qu_id"`
	ToQUID    int64   `json:"to_qu_id"`
	Factor    float64 `json:"factor"`
	ProductID *int64  `json:"product_id"`
	CreatedAt string  `json:"created_at"`
}

// Product defines an item in your catalog along with its storage, unit, and shelf-life defaults.
type Product struct {
	ID                                 int64   `json:"id"`
	Name                               string  `json:"name"`
	Description                        string  `json:"description"`
	Active                             bool    `json:"active"`
	ParentProductID                    *int64  `json:"parent_product_id"`
	ProductGroupID                     *int64  `json:"product_group_id"`
	LocationID                         int64   `json:"location_id"`
	DefaultConsumeLocationID           *int64  `json:"default_consume_location_id"`
	MoveOnOpen                         bool    `json:"move_on_open"`
	ShoppingLocationID                 *int64  `json:"shopping_location_id"`
	QUIDStock                          int64   `json:"qu_id_stock"`
	QUIDPurchase                       int64   `json:"qu_id_purchase"`
	QUIDConsume                        int64   `json:"qu_id_consume"`
	QUIDPrice                          int64   `json:"qu_id_price"`
	MinStockAmount                     float64 `json:"min_stock_amount"`
	CumulateMinStockOfChildren         bool    `json:"cumulate_min_stock_of_children"`
	DueType                            DueType `json:"due_type"`
	DefaultBestBeforeDays              int     `json:"default_best_before_days"`
	DefaultBestBeforeDaysAfterOpen     int     `json:"default_best_before_days_after_open"`
	DefaultBestBeforeDaysAfterFreezing int     `json:"default_best_before_days_after_freezing"`
	DefaultBestBeforeDaysAfterThawing  int     `json:"default_best_before_days_after_thawing"`
	ShouldNotBeFrozen                  bool    `json:"should_not_be_frozen"`
	TreatOpenedAsOutOfStock            bool    `json:"treat_opened_as_out_of_stock"`
	DisableOpen                        bool    `json:"disable_open"`
	NoOwnStock                         bool    `json:"no_own_stock"`
	HideOnStockOverview                bool    `json:"hide_on_stock_overview"`
	NotCheckStockFulfillmentForRecipes bool    `json:"not_check_stock_fulfillment_for_recipes"`
	EnableTareWeight                   bool    `json:"enable_tare_weight"`
	TareWeight                         float64 `json:"tare_weight"`
	Calories                           float64 `json:"calories"`
	QuickConsumeAmount                 float64 `json:"quick_consume_amount"`
	QuickOpenAmount                    float64 `json:"quick_open_amount"`
	PictureFileName                    *string `json:"picture_file_name"`
	CreatedAt                          string  `json:"created_at"`
	UpdatedAt                          string  `json:"updated_at"`
}

// ProductBarcode associates an external/custom barcode with a product.
type ProductBarcode struct {
	ID                 int64         `json:"id"`
	ProductID          int64         `json:"product_id"`
	Barcode            string        `json:"barcode"`
	QUID               *int64        `json:"qu_id"`
	Amount             *float64      `json:"amount"`
	ShoppingLocationID *int64        `json:"shopping_location_id"`
	LastPriceMicros    *money.Micros `json:"last_price_micros,omitempty"`
	LastPrice          *float64      `json:"last_price,omitempty"`
	Note               string        `json:"note"`
	CreatedAt          string        `json:"created_at"`
}

// StockLot is a tracked physical lot currently on hand.
type StockLot struct {
	ID                 int64                `json:"id"`
	LotUID             string               `json:"lot_uid"`
	ProductID          int64                `json:"product_id"`
	LocationID         int64                `json:"location_id"`
	LocationName       string               `json:"location_name,omitempty"`
	ShoppingLocationID *int64               `json:"shopping_location_id"`
	Amount             float64              `json:"amount"`
	BestBeforeDate     *plaindate.PlainDate `json:"best_before_date"`
	PurchasedDate      plaindate.PlainDate  `json:"purchased_date"`
	PriceMicros        *money.Micros        `json:"price_micros,omitempty"`
	UnitPrice          *float64             `json:"unit_price,omitempty"`
	Opened             bool                 `json:"opened"`
	OpenedDate         *plaindate.PlainDate `json:"opened_date"`
	Note               string               `json:"note"`
	CreatedAt          string               `json:"created_at"`
}

// StockLedgerEntry is an immutable audit record of a stock mutation.
type StockLedgerEntry struct {
	ID                 int64                `json:"id"`
	TransactionID      string               `json:"transaction_id"`
	CorrelationID      *string              `json:"correlation_id,omitempty"`
	LotUID             string               `json:"lot_uid"`
	ProductID          int64                `json:"product_id"`
	ProductName        string               `json:"product_name,omitempty"`
	LocationID         *int64               `json:"location_id,omitempty"`
	ShoppingLocationID *int64               `json:"shopping_location_id,omitempty"`
	RecipeID           *int64               `json:"recipe_id,omitempty"`
	UserID             *int64               `json:"user_id,omitempty"`
	TransactionType    TransactionType      `json:"transaction_type"`
	Amount             float64              `json:"amount"`
	BestBeforeDate     *plaindate.PlainDate `json:"best_before_date,omitempty"`
	PurchasedDate      *plaindate.PlainDate `json:"purchased_date,omitempty"`
	UsedDate           *plaindate.PlainDate `json:"used_date,omitempty"`
	OpenedDate         *plaindate.PlainDate `json:"opened_date,omitempty"`
	PriceMicros        *money.Micros        `json:"price_micros,omitempty"`
	UnitPrice          *float64             `json:"unit_price,omitempty"`
	Spoiled            bool                 `json:"spoiled"`
	Note               string               `json:"note"`
	Undone             bool                 `json:"undone"`
	UndoneAt           *string              `json:"undone_at,omitempty"`
	CreatedAt          string               `json:"created_at"`
}

// FreshnessStatus categorizes a product's nearest due date.
type FreshnessStatus string

const (
	FreshnessFresh   FreshnessStatus = "fresh"
	FreshnessDueSoon FreshnessStatus = "due_soon"
	FreshnessOverdue FreshnessStatus = "overdue"
	FreshnessExpired FreshnessStatus = "expired"
	FreshnessNone    FreshnessStatus = "none"
)

// StockOverviewItem summarizes on-hand stock for one product (with child aggregation).
type StockOverviewItem struct {
	ProductID              int64                `json:"product_id"`
	Product                Product              `json:"product"`
	StockUnit              QuantityUnit         `json:"stock_unit"`
	LocationName           string               `json:"location_name"`
	ActualLocations        []string             `json:"-"`
	GroupName              string               `json:"group_name,omitempty"`
	Amount                 float64              `json:"amount"`
	AmountAggregated       float64              `json:"amount_aggregated"`
	AmountOpened           float64              `json:"amount_opened"`
	AmountOpenedAggregated float64              `json:"amount_opened_aggregated"`
	EffectiveMinStock      float64              `json:"effective_min_stock"`
	IsAggregated           bool                 `json:"is_aggregated"`
	IsBelowMinStock        bool                 `json:"is_below_min_stock"`
	OnShoppingList         bool                 `json:"on_shopping_list"`
	NextDueDate            *plaindate.PlainDate `json:"next_due_date"`
	DaysUntilDue           *int                 `json:"days_until_due,omitempty"`
	Freshness              FreshnessStatus      `json:"freshness"`
	EstimatedValueMicros   money.Micros         `json:"estimated_value_micros"`
	EstimatedValue         float64              `json:"estimated_value"`
}

// MissingProductItem describes a product below its minimum stock threshold.
type MissingProductItem struct {
	ProductID       int64        `json:"product_id"`
	ProductName     string       `json:"product_name"`
	StockUnit       QuantityUnit `json:"stock_unit"`
	CurrentAmount   float64      `json:"current_amount"`
	MinStockAmount  float64      `json:"min_stock_amount"`
	AmountMissing   float64      `json:"amount_missing"`
	OnShoppingList  float64      `json:"on_shopping_list"`
	IsPartlyInStock bool         `json:"is_partly_in_stock"`
}

// VolatileStock groups products needing kitchen attention.
type VolatileStock struct {
	DueSoonDays int                  `json:"due_soon_days"`
	DueProducts []StockOverviewItem  `json:"due_products"`
	Overdue     []StockOverviewItem  `json:"overdue_products"`
	Expired     []StockOverviewItem  `json:"expired_products"`
	Missing     []MissingProductItem `json:"missing_products"`
}

// PricePoint represents a historical purchase price entry.
type PricePoint struct {
	Date               plaindate.PlainDate `json:"date"`
	PriceMicros        money.Micros        `json:"price_micros"`
	UnitPrice          float64             `json:"unit_price"`
	ShoppingLocationID *int64              `json:"shopping_location_id,omitempty"`
	StoreName          string              `json:"store_name,omitempty"`
}

// ProductDetails combines full catalog info, stock totals, pricing, and shelf-life analytics.
type ProductDetails struct {
	Product               Product              `json:"product"`
	Barcodes              []ProductBarcode     `json:"barcodes"`
	StockUnit             QuantityUnit         `json:"stock_unit"`
	PurchaseUnit          QuantityUnit         `json:"purchase_unit"`
	ConsumeUnit           QuantityUnit         `json:"consume_unit"`
	PriceUnit             QuantityUnit         `json:"price_unit"`
	DefaultLocation       Location             `json:"default_location"`
	Lots                  []StockLot           `json:"lots"`
	StockAmount           float64              `json:"stock_amount"`
	StockAmountAggregated float64              `json:"stock_amount_aggregated"`
	StockAmountOpened     float64              `json:"stock_amount_opened"`
	NextDueDate           *plaindate.PlainDate `json:"next_due_date"`
	LastPurchased         *plaindate.PlainDate `json:"last_purchased"`
	LastUsed              *plaindate.PlainDate `json:"last_used"`
	LastPriceMicros       *money.Micros        `json:"last_price_micros,omitempty"`
	LastPrice             *float64             `json:"last_price,omitempty"`
	AvgPriceMicros        *money.Micros        `json:"avg_price_micros,omitempty"`
	AvgPrice              *float64             `json:"avg_price,omitempty"`
	CurrentPriceMicros    *money.Micros        `json:"current_price_micros,omitempty"`
	CurrentPrice          *float64             `json:"current_price,omitempty"`
	OldestPriceMicros     *money.Micros        `json:"oldest_price_micros,omitempty"`
	OldestPrice           *float64             `json:"oldest_price,omitempty"`
	AverageShelfLifeDays  float64              `json:"average_shelf_life_days"`
	SpoilRatePercent      float64              `json:"spoil_rate_percent"`
	HasChildren           bool                 `json:"has_children"`
	FactorPurchaseToStock float64              `json:"factor_purchase_to_stock"`
	FactorPriceToStock    float64              `json:"factor_price_to_stock"`
}

// ShoppingList is a named shopping list.
type ShoppingList struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ItemCount   int    `json:"item_count,omitempty"`
	DoneCount   int    `json:"done_count,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// ShoppingListItem is a product or freeform note on a shopping list.
type ShoppingListItem struct {
	ID             int64   `json:"id"`
	ShoppingListID int64   `json:"shopping_list_id"`
	ProductID      *int64  `json:"product_id"`
	ProductName    string  `json:"product_name,omitempty"`
	GroupName      string  `json:"group_name,omitempty"`
	Amount         float64 `json:"amount"`
	QUID           *int64  `json:"qu_id"`
	UnitName       string  `json:"unit_name,omitempty"`
	Note           string  `json:"note"`
	Done           bool    `json:"done"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// Recipe models a cooking recipe (never polluted by meal plan shadow rows).
type Recipe struct {
	ID                   int64   `json:"id"`
	Name                 string  `json:"name"`
	Description          string  `json:"description"`
	BaseServings         float64 `json:"base_servings"`
	DesiredServings      float64 `json:"desired_servings"`
	NotCheckShoppingList bool    `json:"not_check_shopping_list"`
	ProducesProductID    *int64  `json:"produces_product_id"`
	ProducesProductQty   float64 `json:"produces_product_qty"`
	PictureFileName      *string `json:"picture_file_name"`
	CreatedAt            string  `json:"created_at"`
	UpdatedAt            string  `json:"updated_at"`
}

// RecipeIngredient is a single ingredient line inside a recipe.
type RecipeIngredient struct {
	ID                         int64   `json:"id"`
	RecipeID                   int64   `json:"recipe_id"`
	ProductID                  int64   `json:"product_id"`
	ProductName                string  `json:"product_name,omitempty"`
	Amount                     float64 `json:"amount"`
	QUID                       int64   `json:"qu_id"`
	UnitName                   string  `json:"unit_name,omitempty"`
	IngredientGroup            string  `json:"ingredient_group"`
	Note                       string  `json:"note"`
	VariableAmount             string  `json:"variable_amount"`
	OnlyCheckSingleUnitInStock bool    `json:"only_check_single_unit_in_stock"`
	NotCheckStockFulfillment   bool    `json:"not_check_stock_fulfillment"`
	PriceFactor                float64 `json:"price_factor"`
	RoundUp                    bool    `json:"round_up"`
	SortOrder                  int     `json:"sort_order"`
}

// RecipeNesting includes a sub-recipe inside a parent recipe.
type RecipeNesting struct {
	ID               int64   `json:"id"`
	RecipeID         int64   `json:"recipe_id"`
	IncludesRecipeID int64   `json:"includes_recipe_id"`
	IncludesName     string  `json:"includes_recipe_name,omitempty"`
	Servings         float64 `json:"servings"`
}

// RecipeIngredientFulfillment holds computed stock/shopping fulfillment for one ingredient.
type RecipeIngredientFulfillment struct {
	Freshness                  FreshnessStatus `json:"-"`
	ProductID                  int64           `json:"product_id"`
	ProductName                string          `json:"product_name"`
	StockUnit                  QuantityUnit    `json:"stock_unit"`
	RequiredAmountStock        float64         `json:"required_amount_stock"`
	StockAmount                float64         `json:"stock_amount"`
	AmountOnShoppingList       float64         `json:"amount_on_shopping_list"`
	MissingAmount              float64         `json:"missing_amount"`
	Fulfilled                  bool            `json:"fulfilled"`
	FulfilledWithShoppingList  bool            `json:"fulfilled_with_shopping_list"`
	NotCheckStockFulfillment   bool            `json:"not_check_stock_fulfillment"`
	OnlyCheckSingleUnitInStock bool            `json:"only_check_single_unit_in_stock"`
	UsesExpiringSoon           bool            `json:"uses_expiring_soon"`
	EstimatedCostMicros        money.Micros    `json:"estimated_cost_micros"`
	Calories                   float64         `json:"calories"`
	IngredientGroup            string          `json:"ingredient_group,omitempty"`
	Note                       string          `json:"note,omitempty"`
	VariableAmount             string          `json:"variable_amount,omitempty"`
}

// RecipeFulfillment summarizes whether a recipe can be cooked with current stock.
type RecipeFulfillment struct {
	PictureFileName           *string                       `json:"-"`
	RecipeID                  int64                         `json:"recipe_id"`
	RecipeName                string                        `json:"recipe_name"`
	Servings                  float64                       `json:"servings"`
	NeedFulfilled             bool                          `json:"need_fulfilled"`
	NeedFulfilledWithShopping bool                          `json:"need_fulfilled_with_shopping_list"`
	MissingProductsCount      int                           `json:"missing_products_count"`
	ExpiringIngredientsUsed   int                           `json:"expiring_ingredients_used"`
	EstimatedCostMicros       money.Micros                  `json:"estimated_cost_micros"`
	EstimatedCost             float64                       `json:"estimated_cost"`
	CaloriesTotal             float64                       `json:"calories_total"`
	CaloriesPerServing        float64                       `json:"calories_per_serving"`
	Ingredients               []RecipeIngredientFulfillment `json:"ingredients,omitempty"`
}

// RecipeDetails bundles a recipe with its ingredients, nestings, and live fulfillment.
type RecipeDetails struct {
	Recipe      Recipe             `json:"recipe"`
	Ingredients []RecipeIngredient `json:"ingredients"`
	Nestings    []RecipeNesting    `json:"nestings"`
	Fulfillment RecipeFulfillment  `json:"fulfillment"`
}

// MealPlanEntryType enumerates meal plan entry variants.
type MealPlanEntryType string

const (
	MealPlanTypeRecipe  MealPlanEntryType = "recipe"
	MealPlanTypeProduct MealPlanEntryType = "product"
	MealPlanTypeNote    MealPlanEntryType = "note"
)

// MealPlanSection represents a meal slot (Breakfast, Lunch, Dinner, Snacks).
type MealPlanSection struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
	TimeInfo  string `json:"time_info"`
}

// MealPlanEntry is a single scheduled meal, product, or note on a given PlainDate.
type MealPlanEntry struct {
	ID             int64               `json:"id"`
	Day            plaindate.PlainDate `json:"day"`
	SectionID      *int64              `json:"section_id"`
	SectionName    string              `json:"section_name,omitempty"`
	EntryType      MealPlanEntryType   `json:"entry_type"`
	RecipeID       *int64              `json:"recipe_id"`
	RecipeName     string              `json:"recipe_name,omitempty"`
	RecipeServings *float64            `json:"recipe_servings"`
	ProductID      *int64              `json:"product_id"`
	ProductName    string              `json:"product_name,omitempty"`
	ProductAmount  *float64            `json:"product_amount"`
	ProductQUID    *int64              `json:"product_qu_id"`
	Note           string              `json:"note"`
	Done           bool                `json:"done"`
	CreatedAt      string              `json:"created_at"`
}

// MealPlanDaySummary aggregates meals, nutrition, cost, and fulfillment for one day.
type MealPlanDaySummary struct {
	Day                 plaindate.PlainDate `json:"day"`
	Entries             []MealPlanEntry     `json:"entries"`
	CaloriesTotal       float64             `json:"calories_total"`
	EstimatedCostMicros money.Micros        `json:"estimated_cost_micros"`
	EstimatedCost       float64             `json:"estimated_cost"`
	MissingCount        int                 `json:"missing_count"`
}

// MealPlanRangeSummary summarizes scheduled meals, nutrition, cost, and missing items for a date range.
type MealPlanRangeSummary struct {
	From               plaindate.PlainDate           `json:"from"`
	To                 plaindate.PlainDate           `json:"to"`
	Sections           []MealPlanSection             `json:"sections"`
	Days               []MealPlanDaySummary          `json:"days"`
	TotalCalories      float64                       `json:"total_calories"`
	TotalCostMicros    money.Micros                  `json:"total_cost_micros"`
	TotalCost          float64                       `json:"total_cost"`
	MissingIngredients []RecipeIngredientFulfillment `json:"missing_ingredients"`
}

// CalendarEvent represents an event in the unified kitchen calendar and iCal feed.
type CalendarEvent struct {
	ID       string              `json:"id"`
	Category string              `json:"category"` // "stock_due", "stock_expiration", "meal_plan"
	Title    string              `json:"title"`
	Date     plaindate.PlainDate `json:"date"`
	TimeInfo string              `json:"time_info,omitempty"` // Optional HH:MM
	AllDay   bool                `json:"all_day"`
	Link     string              `json:"link"`
	Detail   string              `json:"detail,omitempty"`
}

// SearchResults holds matching products, recipes, and barcodes from a search query.
type SearchResults struct {
	Query    string           `json:"query"`
	Products []Product        `json:"products"`
	Recipes  []Recipe         `json:"recipes"`
	Barcodes []ProductBarcode `json:"barcodes"`
}

// AnalyticsFreshnessBucket summarizes current on-hand lots in one freshness state.
type AnalyticsFreshnessBucket struct {
	Status       string       `json:"status"` // "fresh", "due_soon", "past_date", "no_date"
	LotCount     int          `json:"lot_count"`
	ProductCount int          `json:"product_count"`
	ValueMicros  money.Micros `json:"value_micros"`
	Value        float64      `json:"value"`
	LotSharePct  float64      `json:"lot_share_percent"`
}

// AnalyticsSummary aggregates headline spending, waste, pantry valuation, and kitchen activity.
type AnalyticsSummary struct {
	TotalSpendMicros      money.Micros `json:"total_spend_micros"`
	TotalSpend            float64      `json:"total_spend"`
	AvgWeeklySpendMicros  money.Micros `json:"avg_weekly_spend_micros"`
	AvgWeeklySpend        float64      `json:"avg_weekly_spend"`
	PrevSpendMicros       money.Micros `json:"prev_spend_micros"`
	PrevSpend             float64      `json:"prev_spend"`
	SpendChangePercent    *float64     `json:"spend_change_percent,omitempty"`
	PurchaseCount         int          `json:"purchase_count"`
	PricedPurchaseCount   int          `json:"priced_purchase_count"`
	UnpricedPurchaseCount int          `json:"unpriced_purchase_count"`

	WasteValueMicros      money.Micros `json:"waste_value_micros"`
	WasteValue            float64      `json:"waste_value"`
	PrevWasteValueMicros  money.Micros `json:"prev_waste_value_micros"`
	PrevWasteValue        float64      `json:"prev_waste_value"`
	WasteChangePercent    *float64     `json:"waste_change_percent,omitempty"`
	WasteCount            int          `json:"waste_count"`
	UnpricedWasteCount    int          `json:"unpriced_waste_count"`
	ConsumedValueMicros   money.Micros `json:"consumed_value_micros"`
	ConsumedValue         float64      `json:"consumed_value"`
	ConsumedCount         int          `json:"consumed_count"`
	WasteValueRatePercent float64      `json:"waste_value_rate_percent"`
	WasteEventRatePercent float64      `json:"waste_event_rate_percent"`
	CaloriesConsumed      float64      `json:"calories_consumed"`
	CaloriesWasted        float64      `json:"calories_wasted"`

	PantryValueMicros   money.Micros `json:"pantry_value_micros"`
	PantryValue         float64      `json:"pantry_value"`
	PantryProductCount  int          `json:"pantry_product_count"`
	PantryLotCount      int          `json:"pantry_lot_count"`
	PricedLotCount      int          `json:"priced_lot_count"`
	UnpricedLotCount    int          `json:"unpriced_lot_count"`
	AtRiskValueMicros   money.Micros `json:"at_risk_value_micros"`
	AtRiskValue         float64      `json:"at_risk_value"`
	AtRiskLotCount      int          `json:"at_risk_lot_count"`
	DueSoonLotCount     int          `json:"due_soon_lot_count"`
	PastDateLotCount    int          `json:"past_date_lot_count"`
	RecipesCookedCount  int          `json:"recipes_cooked_count"`
	MealsCompletedCount int          `json:"meals_completed_count"`
	SelfProducedCount   int          `json:"self_produced_count"`
	TransactionsCount   int          `json:"transactions_count"`
}

// AnalyticsTimeBucket holds spending, consumption, and waste totals for one chart interval.
type AnalyticsTimeBucket struct {
	Key                 string              `json:"key"`
	StartDate           plaindate.PlainDate `json:"start_date"`
	EndDate             plaindate.PlainDate `json:"end_date"`
	SpendMicros         money.Micros        `json:"spend_micros"`
	Spend               float64             `json:"spend"`
	WasteValueMicros    money.Micros        `json:"waste_value_micros"`
	WasteValue          float64             `json:"waste_value"`
	ConsumedValueMicros money.Micros        `json:"consumed_value_micros"`
	ConsumedValue       float64             `json:"consumed_value"`
	PurchaseCount       int                 `json:"purchase_count"`
	WasteCount          int                 `json:"waste_count"`
	ConsumeCount        int                 `json:"consume_count"`
}

// CategorySpendStat breaks down spending and waste by product group.
type CategorySpendStat struct {
	GroupID          *int64       `json:"group_id,omitempty"`
	GroupName        string       `json:"group_name"`
	SpendMicros      money.Micros `json:"spend_micros"`
	Spend            float64      `json:"spend"`
	SharePercent     float64      `json:"share_percent"`
	PurchaseCount    int          `json:"purchase_count"`
	WasteValueMicros money.Micros `json:"waste_value_micros"`
	WasteValue       float64      `json:"waste_value"`
	WasteCount       int          `json:"waste_count"`
}

// StoreSpendStat breaks down spending by shopping location / store.
type StoreSpendStat struct {
	StoreID       *int64       `json:"store_id,omitempty"`
	StoreName     string       `json:"store_name"`
	SpendMicros   money.Micros `json:"spend_micros"`
	Spend         float64      `json:"spend"`
	SharePercent  float64      `json:"share_percent"`
	PurchaseCount int          `json:"purchase_count"`
}

// ProductExpenseStat ranks products by total purchase spend in the period.
type ProductExpenseStat struct {
	ProductID          int64        `json:"product_id"`
	ProductName        string       `json:"product_name"`
	GroupName          string       `json:"group_name,omitempty"`
	PictureFileName    *string      `json:"picture_file_name,omitempty"`
	StockUnit          QuantityUnit `json:"stock_unit"`
	PriceUnit          QuantityUnit `json:"price_unit"`
	FactorPriceToStock float64      `json:"factor_price_to_stock"`
	TotalAmount        float64      `json:"total_amount"`
	SpendMicros        money.Micros `json:"spend_micros"`
	Spend              float64      `json:"spend"`
	AvgPriceMicros     money.Micros `json:"avg_price_micros"`
	AvgPrice           float64      `json:"avg_price"`
	PurchaseCount      int          `json:"purchase_count"`
	SharePercent       float64      `json:"share_percent"`
}

// ProductWasteStat ranks products by food waste recorded in the period.
type ProductWasteStat struct {
	ProductID        int64        `json:"product_id"`
	ProductName      string       `json:"product_name"`
	GroupName        string       `json:"group_name,omitempty"`
	PictureFileName  *string      `json:"picture_file_name,omitempty"`
	StockUnit        QuantityUnit `json:"stock_unit"`
	WastedAmount     float64      `json:"wasted_amount"`
	ConsumedAmount   float64      `json:"consumed_amount"`
	SpoilRatePercent float64      `json:"spoil_rate_percent"`
	WasteValueMicros money.Micros `json:"waste_value_micros"`
	WasteValue       float64      `json:"waste_value"`
	WasteCount       int          `json:"waste_count"`
	CaloriesWasted   float64      `json:"calories_wasted"`
}

// LocationAnalyticsStat combines live stock valuation, risk, and period waste per storage location.
type LocationAnalyticsStat struct {
	LocationID        int64        `json:"location_id"`
	LocationName      string       `json:"location_name"`
	IsFreezer         bool         `json:"is_freezer"`
	OnHandValueMicros money.Micros `json:"on_hand_value_micros"`
	OnHandValue       float64      `json:"on_hand_value"`
	OnHandLots        int          `json:"on_hand_lots"`
	AtRiskValueMicros money.Micros `json:"at_risk_value_micros"`
	AtRiskValue       float64      `json:"at_risk_value"`
	AtRiskLots        int          `json:"at_risk_lots"`
	WasteValueMicros  money.Micros `json:"waste_value_micros"`
	WasteValue        float64      `json:"waste_value"`
	WasteCount        int          `json:"waste_count"`
}

// ProductConsumptionStat ranks the most frequently used ingredients.
type ProductConsumptionStat struct {
	ProductID           int64        `json:"product_id"`
	ProductName         string       `json:"product_name"`
	GroupName           string       `json:"group_name,omitempty"`
	PictureFileName     *string      `json:"picture_file_name,omitempty"`
	StockUnit           QuantityUnit `json:"stock_unit"`
	AmountConsumed      float64      `json:"amount_consumed"`
	ConsumeCount        int          `json:"consume_count"`
	ConsumedValueMicros money.Micros `json:"consumed_value_micros"`
	ConsumedValue       float64      `json:"consumed_value"`
	CaloriesConsumed    float64      `json:"calories_consumed"`
}

// ProductPriceTrend tracks purchase unit price movement over time.
type ProductPriceTrend struct {
	ProductID          int64               `json:"product_id"`
	ProductName        string              `json:"product_name"`
	PictureFileName    *string             `json:"picture_file_name,omitempty"`
	PriceUnit          QuantityUnit        `json:"price_unit"`
	FactorPriceToStock float64             `json:"factor_price_to_stock"`
	FirstPriceMicros   money.Micros        `json:"first_price_micros"`
	FirstPrice         float64             `json:"first_price"`
	LatestPriceMicros  money.Micros        `json:"latest_price_micros"`
	LatestPrice        float64             `json:"latest_price"`
	MinPriceMicros     money.Micros        `json:"min_price_micros"`
	MaxPriceMicros     money.Micros        `json:"max_price_micros"`
	ChangePercent      float64             `json:"change_percent"`
	FirstDate          plaindate.PlainDate `json:"first_date"`
	LatestDate         plaindate.PlainDate `json:"latest_date"`
	SampleCount        int                 `json:"sample_count"`
}

// RecipeActivityStat summarizes cooking frequency and estimated ingredient cost for one recipe.
type RecipeActivityStat struct {
	RecipeID          int64        `json:"recipe_id"`
	RecipeName        string       `json:"recipe_name"`
	PictureFileName   *string      `json:"picture_file_name,omitempty"`
	CookCount         int          `json:"cook_count"`
	TotalCostMicros   money.Micros `json:"total_cost_micros"`
	TotalCost         float64      `json:"total_cost"`
	AvgCookCostMicros money.Micros `json:"avg_cook_cost_micros"`
	AvgCookCost       float64      `json:"avg_cook_cost"`
}

// KitchenAnalytics bundles spending, food waste, inventory valuation, price trends, and kitchen activity.
type KitchenAnalytics struct {
	Period            string                     `json:"period"`
	From              plaindate.PlainDate        `json:"from"`
	To                plaindate.PlainDate        `json:"to"`
	Days              int                        `json:"days"`
	HasPreviousPeriod bool                       `json:"has_previous_period"`
	DueSoonDays       int                        `json:"due_soon_days"`
	Granularity       string                     `json:"granularity"` // "week", "month", "quarter"
	Summary           AnalyticsSummary           `json:"summary"`
	Timeline          []AnalyticsTimeBucket      `json:"timeline"`
	Freshness         []AnalyticsFreshnessBucket `json:"freshness"`
	SpendByGroup      []CategorySpendStat        `json:"spend_by_group"`
	SpendByStore      []StoreSpendStat           `json:"spend_by_store"`
	LocationStats     []LocationAnalyticsStat    `json:"location_stats"`
	TopExpenses       []ProductExpenseStat       `json:"top_expenses"`
	TopWasted         []ProductWasteStat         `json:"top_wasted"`
	MostConsumed      []ProductConsumptionStat   `json:"most_consumed"`
	PriceTrends       []ProductPriceTrend        `json:"price_trends"`
	TopRecipes        []RecipeActivityStat       `json:"top_recipes"`
}
