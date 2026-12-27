package barcode

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/domain"
)

// Grocycode represents a Grocy-compatible object reference code:
//   - grcy:p:<product_id>
//   - grcy:p:<product_id>:<lot_uid>
//   - grcy:r:<recipe_id>
type Grocycode struct {
	Type   string `json:"type"` // "p" or "r"
	ID     int64  `json:"id"`
	LotUID string `json:"lot_uid,omitempty"`
}

const (
	TypeProduct = "p"
	TypeRecipe  = "r"
)

// ParseGrocycode parses a grcy:<type>:<id>[:<extra>] barcode.
func ParseGrocycode(raw string) (Grocycode, bool) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "grcy:") {
		return Grocycode{}, false
	}
	parts := strings.Split(s, ":")
	if len(parts) < 3 {
		return Grocycode{}, false
	}
	typ := parts[1]
	if typ != TypeProduct && typ != TypeRecipe {
		return Grocycode{}, false
	}
	id, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || id <= 0 {
		return Grocycode{}, false
	}
	gc := Grocycode{Type: typ, ID: id}
	if len(parts) >= 4 {
		gc.LotUID = strings.Join(parts[3:], ":")
	}
	return gc, true
}

// String serializes a Grocycode into canonical grcy:... form.
func (g Grocycode) String() string {
	if g.LotUID != "" {
		return fmt.Sprintf("grcy:%s:%d:%s", g.Type, g.ID, g.LotUID)
	}
	return fmt.Sprintf("grcy:%s:%d", g.Type, g.ID)
}

// FormatGrocycode builds a Grocycode string and validates type/id.
func FormatGrocycode(typ string, id int64, lotUID string) (string, error) {
	if (typ != TypeProduct && typ != TypeRecipe) || id <= 0 {
		return "", domain.InvalidInput("grocycode requires type p or r and positive id")
	}
	return (Grocycode{Type: typ, ID: id, LotUID: strings.TrimSpace(lotUID)}).String(), nil
}
