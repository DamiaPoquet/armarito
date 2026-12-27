package plaindate_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

func TestPlainDateParseAndArithmetic(t *testing.T) {
	d, err := plaindate.Parse("2024-02-28")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if d.AddDays(1).String() != "2024-02-29" {
		t.Fatalf("expected leap day, got %s", d.AddDays(1))
	}
	if d.AddDays(2).String() != "2024-03-01" {
		t.Fatalf("expected 2024-03-01, got %s", d.AddDays(2))
	}
	if got := d.DaysUntil(plaindate.MustNew(2024, time.March, 5)); got != 6 {
		t.Fatalf("expected 6 days until, got %d", got)
	}
	if got := d.DaysUntil(plaindate.MustNew(2024, time.February, 25)); got != -3 {
		t.Fatalf("expected -3 days until, got %d", got)
	}

	if _, err := plaindate.Parse("2025-02-29"); err == nil {
		t.Fatal("expected error for non-leap Feb 29")
	}
	if _, err := plaindate.Parse("2025-13-01"); err == nil {
		t.Fatal("expected error for month 13")
	}
}

func TestPlainDateJSONAndSQL(t *testing.T) {
	type payload struct {
		Due *plaindate.PlainDate `json:"due"`
	}
	var p payload
	if err := json.Unmarshal([]byte(`{"due":"2026-12-31"}`), &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if p.Due == nil || p.Due.String() != "2026-12-31" {
		t.Fatalf("unexpected due: %+v", p.Due)
	}
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(out) != `{"due":"2026-12-31"}` {
		t.Fatalf("unexpected json: %s", out)
	}

	var scanned plaindate.PlainDate
	if err := scanned.Scan("2026-06-15 10:20:30"); err != nil {
		t.Fatalf("scan timestamp prefix: %v", err)
	}
	if scanned.String() != "2026-06-15" {
		t.Fatalf("expected 2026-06-15, got %s", scanned)
	}
}
