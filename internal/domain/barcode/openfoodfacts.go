package barcode

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/catalog"
)

// ExternalLookupResult represents normalized product metadata from OpenFoodFacts.
type ExternalLookupResult struct {
	Barcode      string  `json:"barcode"`
	Provider     string  `json:"provider"`
	Found        bool    `json:"found"`
	Cached       bool    `json:"cached"`
	Name         string  `json:"name,omitempty"`
	Brand        string  `json:"brand,omitempty"`
	Quantity     string  `json:"quantity,omitempty"`
	Calories100g float64 `json:"calories_100g,omitempty"`
	ImageURL     string  `json:"image_url,omitempty"`
	Categories   string  `json:"categories,omitempty"`
}

// ResolvedBarcode represents local resolution of either a Grocycode or product barcode.
type ResolvedBarcode struct {
	Code     string                 `json:"code"`
	Kind     string                 `json:"kind"` // "grocycode_product", "grocycode_recipe", "product_barcode", "unknown"
	Product  *domain.Product        `json:"product,omitempty"`
	Barcode  *domain.ProductBarcode `json:"barcode,omitempty"`
	LotUID   string                 `json:"lot_uid,omitempty"`
	RecipeID *int64                 `json:"recipe_id,omitempty"`
}

// Service handles Grocycodes, local barcode resolution, cached OpenFoodFacts lookup, and SVG label rendering.
type Service struct {
	store      *db.Store
	catalog    *catalog.Service
	baseURL    string
	httpClient *http.Client
}

func NewService(store *db.Store, cat *catalog.Service, openFoodFactsURL string) *Service {
	if strings.TrimSpace(openFoodFactsURL) == "" {
		openFoodFactsURL = "https://world.openfoodfacts.org"
	}
	return &Service{
		store:   store,
		catalog: cat,
		baseURL: strings.TrimRight(openFoodFactsURL, "/"),
		httpClient: &http.Client{
			Timeout: 6 * time.Second,
		},
	}
}

// Resolve resolves a scanned code locally (Grocycode first, then product_barcodes).
func (s *Service) Resolve(ctx context.Context, code string) (ResolvedBarcode, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return ResolvedBarcode{}, domain.InvalidInput("barcode is required")
	}

	if gc, ok := ParseGrocycode(code); ok {
		if gc.Type == TypeProduct {
			prod, err := s.catalog.GetProduct(ctx, gc.ID)
			if err != nil {
				return ResolvedBarcode{}, err
			}
			return ResolvedBarcode{
				Code:    code,
				Kind:    "grocycode_product",
				Product: &prod,
				LotUID:  gc.LotUID,
			}, nil
		}
		if gc.Type == TypeRecipe {
			id := gc.ID
			return ResolvedBarcode{
				Code:     code,
				Kind:     "grocycode_recipe",
				RecipeID: &id,
			}, nil
		}
	}

	pb, err := s.catalog.FindByBarcode(ctx, code)
	if err != nil {
		// UPC-A (12 digits) and leading-zero EAN-13 (13 digits) represent the same physical barcode.
		if alt, ok := upcEanAlternate(code); ok {
			pb, err = s.catalog.FindByBarcode(ctx, alt)
		}
	}
	if err == nil {
		prod, err := s.catalog.GetProduct(ctx, pb.ProductID)
		if err != nil {
			return ResolvedBarcode{}, err
		}
		return ResolvedBarcode{
			Code:    code,
			Kind:    "product_barcode",
			Product: &prod,
			Barcode: &pb,
		}, nil
	}

	return ResolvedBarcode{Code: code, Kind: "unknown"}, nil
}

func upcEanAlternate(code string) (string, bool) {
	if len(code) != 12 && len(code) != 13 {
		return "", false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return "", false
		}
	}
	if len(code) == 13 && code[0] == '0' {
		return code[1:], true
	}
	if len(code) == 12 {
		return "0" + code, true
	}
	return "", false
}

// LookupExternal queries local SQLite cache first, then OpenFoodFacts v2 API politely.
func (s *Service) LookupExternal(ctx context.Context, code string) (ExternalLookupResult, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return ExternalLookupResult{}, domain.InvalidInput("barcode is required")
	}

	// 1. Check local SQLite cache (valid for 7 days).
	var payloadJSON, fetchedAt string
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT payload_json, fetched_at FROM external_barcode_cache WHERE barcode = ?`, code,
	).Scan(&payloadJSON, &fetchedAt)
	if err == nil {
		if ts, err := time.Parse(time.RFC3339Nano, fetchedAt); err == nil && time.Since(ts) < 7*24*time.Hour {
			var cached ExternalLookupResult
			if err := json.Unmarshal([]byte(payloadJSON), &cached); err == nil {
				cached.Cached = true
				return cached, nil
			}
		}
	}

	// 2. Call OpenFoodFacts v2 API.
	endpoint := fmt.Sprintf("%s/api/v2/product/%s.json?fields=product_name,product_name_es,product_name_en,generic_name,generic_name_es,brands,quantity,categories,image_front_small_url,nutriments",
		s.baseURL, url.PathEscape(code))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ExternalLookupResult{}, err
	}
	req.Header.Set("User-Agent", "Armarito (https://github.com/DamiaPoquet/armarito; self-hosted pantry)")
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return ExternalLookupResult{}, fmt.Errorf("openfoodfacts request failed: %w", err)
	}
	defer resp.Body.Close()

	res := ExternalLookupResult{
		Barcode:  code,
		Provider: "openfoodfacts",
		Found:    false,
	}

	if resp.StatusCode == http.StatusOK {
		var body struct {
			Status  int `json:"status"`
			Product struct {
				ProductName   string `json:"product_name"`
				ProductNameES string `json:"product_name_es"`
				ProductNameEN string `json:"product_name_en"`
				GenericName   string `json:"generic_name"`
				GenericNameES string `json:"generic_name_es"`
				Brands        string `json:"brands"`
				Quantity      string `json:"quantity"`
				Categories    string `json:"categories"`
				ImageURL      string `json:"image_front_small_url"`
				Nutriments    struct {
					EnergyKcal100g float64 `json:"energy-kcal_100g"`
					EnergyKJ100g   float64 `json:"energy-kj_100g"`
				} `json:"nutriments"`
			} `json:"product"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err == nil && body.Status == 1 {
			res.Found = true
			res.Name = firstNonEmpty(
				body.Product.ProductName,
				body.Product.ProductNameES,
				body.Product.ProductNameEN,
				body.Product.GenericName,
				body.Product.GenericNameES,
			)
			res.Brand = strings.TrimSpace(body.Product.Brands)
			res.Quantity = strings.TrimSpace(body.Product.Quantity)
			res.Categories = strings.TrimSpace(body.Product.Categories)
			res.ImageURL = strings.TrimSpace(body.Product.ImageURL)
			res.Calories100g = body.Product.Nutriments.EnergyKcal100g
			if res.Calories100g <= 0 && body.Product.Nutriments.EnergyKJ100g > 0 {
				res.Calories100g = math.Round((body.Product.Nutriments.EnergyKJ100g/4.184)*10) / 10
			}
		}
	}

	// 3. Cache result in SQLite.
	if raw, err := json.Marshal(res); err == nil {
		_ = s.store.WithTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO external_barcode_cache (barcode, provider, payload_json, fetched_at)
				VALUES (?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
				ON CONFLICT(barcode) DO UPDATE SET payload_json = excluded.payload_json, fetched_at = excluded.fetched_at
			`, code, res.Provider, string(raw))
			return err
		})
	}

	return res, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
