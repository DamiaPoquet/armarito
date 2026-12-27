package money

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Scale stores prices in millionths of a currency unit (e.g. $1.00 = 1_000_000)
// so small per-gram or per-mL unit prices stay accurate without rounding errors.
const Scale int64 = 1_000_000

// Micros represents an exact monetary value scaled by 1,000,000.
type Micros int64

// FromFloat converts a decimal price (e.g. 2.49) to Micros using round-half-away-from-zero.
func FromFloat(v float64) Micros {
	return Micros(math.Round(v * float64(Scale)))
}

// Float64 converts Micros to float64 for JSON/display interoperability.
func (m Micros) Float64() float64 {
	return float64(m) / float64(Scale)
}

// Multiply scales a unit price by a quantity and rounds to the nearest micro-unit.
func (m Micros) Multiply(qty float64) Micros {
	return Micros(math.Round(float64(m) * qty))
}

// Divide divides a total price by a quantity to obtain a unit price in Micros.
func (m Micros) Divide(qty float64) Micros {
	if qty == 0 {
		return 0
	}
	return Micros(math.Round(float64(m) / qty))
}

// FormatDecimal formats Micros with at least minDecimals (typically 2) and at most 6 decimals.
func (m Micros) FormatDecimal(minDecimals int) string {
	if minDecimals < 0 {
		minDecimals = 0
	}
	if minDecimals > 6 {
		minDecimals = 6
	}
	neg := m < 0
	v := int64(m)
	if neg {
		v = -v
	}
	whole := v / Scale
	frac := v % Scale
	fracStr := fmt.Sprintf("%06d", frac)
	trimmed := strings.TrimRight(fracStr, "0")
	if len(trimmed) < minDecimals {
		trimmed = fracStr[:minDecimals]
	}
	sign := ""
	if neg {
		sign = "-"
	}
	if trimmed == "" {
		return sign + strconv.FormatInt(whole, 10)
	}
	return fmt.Sprintf("%s%d.%s", sign, whole, trimmed)
}

// FormatDisplay formats a rounded 2-decimal currency display value (e.g., "12.40 USD").
func (m Micros) FormatDisplay(currency string) string {
	rounded := Micros(math.Round(float64(m)/10000.0) * 10000.0)
	s := rounded.FormatDecimal(2)
	if currency == "" {
		return s
	}
	return s + " " + currency
}

// ParseFloatPtr parses an optional decimal pointer to an optional Micros pointer.
func ParseFloatPtr(v *float64) *Micros {
	if v == nil {
		return nil
	}
	m := FromFloat(*v)
	return &m
}

// ToFloatPtr converts an optional Micros pointer to a float64 pointer.
func ToFloatPtr(m *Micros) *float64 {
	if m == nil {
		return nil
	}
	f := m.Float64()
	return &f
}
