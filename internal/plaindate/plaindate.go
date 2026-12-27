package plaindate

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PlainDate represents a calendar date (YYYY-MM-DD) without a time or timezone,
// so expiry and meal-plan dates never shift by a day when viewed in another timezone.
type PlainDate struct {
	year  int
	month time.Month
	day   int
	valid bool
}

// ErrInvalidDate is returned when parsing an invalid YYYY-MM-DD date string.
var ErrInvalidDate = errors.New("invalid plain date: expected YYYY-MM-DD")

// New constructs a validated PlainDate.
func New(year int, month time.Month, day int) (PlainDate, error) {
	if year < 1 || year > 9999 || month < 1 || month > 12 || day < 1 || day > 31 {
		return PlainDate{}, fmt.Errorf("%w: %04d-%02d-%02d", ErrInvalidDate, year, month, day)
	}
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || t.Month() != month || t.Day() != day {
		return PlainDate{}, fmt.Errorf("%w: %04d-%02d-%02d", ErrInvalidDate, year, month, day)
	}
	return PlainDate{year: year, month: month, day: day, valid: true}, nil
}

// MustNew constructs a PlainDate and panics on invalid input (for tests/constants).
func MustNew(year int, month time.Month, day int) PlainDate {
	d, err := New(year, month, day)
	if err != nil {
		panic(err)
	}
	return d
}

// Parse reads a YYYY-MM-DD date string.
func Parse(s string) (PlainDate, error) {
	s = strings.TrimSpace(s)
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return PlainDate{}, fmt.Errorf("%w: %q", ErrInvalidDate, s)
	}
	y, ok1 := parseDigits(s[0:4])
	m, ok2 := parseDigits(s[5:7])
	d, ok3 := parseDigits(s[8:10])
	if !ok1 || !ok2 || !ok3 || y < 1 || m < 1 || m > 12 || d < 1 || d > daysInMonth(y, m) {
		return PlainDate{}, fmt.Errorf("%w: %q", ErrInvalidDate, s)
	}
	return PlainDate{year: y, month: time.Month(m), day: d, valid: true}, nil
}

func parseDigits(s string) (int, bool) {
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

func daysInMonth(year, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if (year%4 == 0 && year%100 != 0) || year%400 == 0 {
			return 29
		}
		return 28
	default:
		return 0
	}
}

// ParseOptional parses an optional YYYY-MM-DD string; empty string returns nil.
func ParseOptional(s string) (*PlainDate, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	d, err := Parse(s)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// Today returns the current local calendar date as a PlainDate.
func Today() PlainDate {
	return FromTime(time.Now())
}

// FromTime projects a time.Time in its attached location to a PlainDate.
func FromTime(t time.Time) PlainDate {
	return PlainDate{year: t.Year(), month: t.Month(), day: t.Day(), valid: true}
}

// IsZero reports whether the PlainDate is unset.
func (d PlainDate) IsZero() bool { return !d.valid }

func (d PlainDate) Year() int         { return d.year }
func (d PlainDate) Month() time.Month { return d.month }
func (d PlainDate) Day() int          { return d.day }
func (d PlainDate) Weekday() time.Weekday {
	if !d.valid {
		return time.Sunday
	}
	return d.toUTCTime().Weekday()
}

func (d PlainDate) toUTCTime() time.Time {
	return time.Date(d.year, d.month, d.day, 0, 0, 0, 0, time.UTC)
}

// String formats as YYYY-MM-DD (or empty string if zero).
func (d PlainDate) String() string {
	if !d.valid {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.year, int(d.month), d.day)
}

// ICalDate formats a date as YYYYMMDD for calendar (.ics) exports.
func (d PlainDate) ICalDate() string {
	if !d.valid {
		return ""
	}
	return fmt.Sprintf("%04d%02d%02d", d.year, int(d.month), d.day)
}

// AddDays returns a new PlainDate shifted by n calendar days.
func (d PlainDate) AddDays(n int) PlainDate {
	if !d.valid {
		return PlainDate{}
	}
	t := d.toUTCTime().AddDate(0, 0, n)
	return PlainDate{year: t.Year(), month: t.Month(), day: t.Day(), valid: true}
}

// DaysUntil returns the signed integer number of calendar days from d to target (target - d).
func (d PlainDate) DaysUntil(target PlainDate) int {
	if !d.valid || !target.valid {
		return 0
	}
	diff := target.toUTCTime().Sub(d.toUTCTime())
	return int(diff.Hours() / 24)
}

// Compare returns -1 if d < other, 0 if d == other, +1 if d > other.
func (d PlainDate) Compare(other PlainDate) int {
	if d.year != other.year {
		if d.year < other.year {
			return -1
		}
		return 1
	}
	if d.month != other.month {
		if d.month < other.month {
			return -1
		}
		return 1
	}
	if d.day != other.day {
		if d.day < other.day {
			return -1
		}
		return 1
	}
	return 0
}

// Before reports whether d is strictly earlier than other.
func (d PlainDate) Before(other PlainDate) bool { return d.Compare(other) < 0 }

// After reports whether d is strictly later than other.
func (d PlainDate) After(other PlainDate) bool { return d.Compare(other) > 0 }

// Min returns the earlier of two non-zero dates.
func Min(a, b PlainDate) PlainDate {
	if a.Compare(b) <= 0 {
		return a
	}
	return b
}

// MarshalJSON encodes as a JSON string "YYYY-MM-DD" or null if zero.
func (d PlainDate) MarshalJSON() ([]byte, error) {
	if !d.valid {
		return []byte("null"), nil
	}
	return json.Marshal(d.String())
}

// UnmarshalJSON decodes a JSON string "YYYY-MM-DD" or null.
func (d *PlainDate) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "null" || s == `""` {
		*d = PlainDate{}
		return nil
	}
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDate, err)
	}
	if strings.TrimSpace(raw) == "" {
		*d = PlainDate{}
		return nil
	}
	parsed, err := Parse(raw)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Value implements driver.Valuer.
func (d PlainDate) Value() (driver.Value, error) {
	if !d.valid {
		return nil, nil
	}
	return d.String(), nil
}

// Scan implements sql.Scanner.
func (d *PlainDate) Scan(src any) error {
	if src == nil {
		*d = PlainDate{}
		return nil
	}
	switch v := src.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			*d = PlainDate{}
			return nil
		}
		// Tolerate timestamps prefixed by YYYY-MM-DD if encountered during import.
		if len(v) > 10 && (v[10] == ' ' || v[10] == 'T') {
			v = v[:10]
		}
		parsed, err := Parse(v)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	case []byte:
		return d.Scan(string(v))
	case time.Time:
		*d = FromTime(v)
		return nil
	default:
		return fmt.Errorf("cannot scan %T into PlainDate", src)
	}
}

// Ptr returns a pointer copy of d, or nil if d is zero.
func (d PlainDate) Ptr() *PlainDate {
	if !d.valid {
		return nil
	}
	cp := d
	return &cp
}
