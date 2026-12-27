package domain

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Error represents a clear, structured application error returned by both the web API and assistant tools.
type Error struct {
	Code   string         `json:"code"`
	Title  string         `json:"title"`
	Status int            `json:"status"`
	Detail string         `json:"detail"`
	Meta   map[string]any `json:"meta,omitempty"`
	Err    error          `json:"-"`
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Detail)
	}
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Code, e.Err)
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

func NotFound(entity string, id any) *Error {
	return &Error{
		Code:   "not_found",
		Title:  "Resource Not Found",
		Status: http.StatusNotFound,
		Detail: fmt.Sprintf("%s %v was not found", entity, id),
		Meta:   map[string]any{"entity": entity, "id": id},
	}
}

func InvalidInput(detail string, meta ...map[string]any) *Error {
	var m map[string]any
	if len(meta) > 0 {
		m = meta[0]
	}
	return &Error{
		Code:   "invalid_input",
		Title:  "Invalid Input",
		Status: http.StatusBadRequest,
		Detail: detail,
		Meta:   m,
	}
}

func Conflict(code, title, detail string, meta ...map[string]any) *Error {
	var m map[string]any
	if len(meta) > 0 {
		m = meta[0]
	}
	return &Error{
		Code:   code,
		Title:  title,
		Status: http.StatusConflict,
		Detail: detail,
		Meta:   m,
	}
}

func Unprocessable(code, title, detail string, meta ...map[string]any) *Error {
	var m map[string]any
	if len(meta) > 0 {
		m = meta[0]
	}
	return &Error{
		Code:   code,
		Title:  title,
		Status: http.StatusUnprocessableEntity,
		Detail: detail,
		Meta:   m,
	}
}

func Unauthorized(detail string) *Error {
	return &Error{
		Code:   "unauthorized",
		Title:  "Unauthorized",
		Status: http.StatusUnauthorized,
		Detail: detail,
	}
}

func Forbidden(detail string) *Error {
	return &Error{
		Code:   "forbidden",
		Title:  "Forbidden",
		Status: http.StatusForbidden,
		Detail: detail,
	}
}

func InsufficientStock(productID int64, productName string, requested, available float64) *Error {
	return Conflict(
		"insufficient_stock",
		"Insufficient Stock",
		fmt.Sprintf("Requested %.4g of %s, only %.4g available.", requested, productName, available),
		map[string]any{
			"product_id": productID,
			"requested":  requested,
			"available":  available,
		},
	)
}

func SubsequentBookings(lotUID string) *Error {
	return Conflict(
		"subsequent_bookings",
		"Cannot Undo Yet",
		fmt.Sprintf("Batch %s has newer changes that depend on it; undo those newer changes first.", lotUID),
		map[string]any{"lot_uid": lotUID},
	)
}

func UnitConversionMissing(productID, fromQU, toQU int64) *Error {
	return Unprocessable(
		"unit_conversion_missing",
		"Unit Conversion Not Found",
		fmt.Sprintf("No conversion path exists from quantity unit %d to %d for product %d.", fromQU, toQU, productID),
		map[string]any{"product_id": productID, "from_qu_id": fromQU, "to_qu_id": toQU},
	)
}

func FreezeForbidden(productID int64, productName string) *Error {
	return Unprocessable(
		"freeze_forbidden",
		"Product Marked Do Not Freeze",
		fmt.Sprintf("%s is configured as should_not_be_frozen; pass force_freeze=true to override.", productName),
		map[string]any{"product_id": productID},
	)
}

func CyclicReference(detail string) *Error {
	return Unprocessable("cyclic_reference", "Cyclic Reference Detected", detail)
}

// AsError extracts a *domain.Error if present in err's chain.
func AsError(err error) (*Error, bool) {
	var de *Error
	if errors.As(err, &de) {
		return de, true
	}
	return nil, false
}

// MapSQLiteError translates common SQLite constraint errors into structured domain errors.
func MapSQLiteError(err error, contextMsg string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "UNIQUE constraint failed"):
		return Conflict("duplicate_resource", "Duplicate Resource", fmt.Sprintf("%s: already exists (%s)", contextMsg, msg))
	case strings.Contains(msg, "FOREIGN KEY constraint failed"):
		return Conflict("foreign_key_violation", "Reference Constraint Violation", fmt.Sprintf("%s: referenced resource does not exist or is still in use", contextMsg))
	case strings.Contains(msg, "CHECK constraint failed"):
		return InvalidInput(fmt.Sprintf("%s: value failed validation (%s)", contextMsg, msg))
	default:
		return err
	}
}
