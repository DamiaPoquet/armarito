package unitgraph_test

import (
	"math"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/unitgraph"
)

func TestUnitGraphMultiHopInverseAndProductOverride(t *testing.T) {
	const (
		quGram   int64 = 1
		quKg     int64 = 2
		quPack   int64 = 3
		quCase   int64 = 4
		quLiter  int64 = 5
		prodOats int64 = 10
		prodRice int64 = 11
	)

	pidOats := prodOats
	g := unitgraph.New()
	g.LoadSlice([]domain.UnitConversion{
		{FromQUID: quKg, ToQUID: quGram, Factor: 1000},                       // 1 kg = 1000 g (global)
		{FromQUID: quPack, ToQUID: quGram, Factor: 500},                      // 1 pack = 500 g (global default)
		{FromQUID: quPack, ToQUID: quGram, Factor: 750, ProductID: &pidOats}, // 1 pack oats = 750 g (override)
		{FromQUID: quCase, ToQUID: quPack, Factor: 6},                        // 1 case = 6 packs (global)
	})

	// Identity
	if f, ok := g.Factor(prodRice, quGram, quGram); !ok || f != 1 {
		t.Fatalf("identity expected 1, got %v %v", f, ok)
	}

	// Global inverse: g -> kg
	if f, ok := g.Factor(prodRice, quGram, quKg); !ok || math.Abs(f-0.001) > 1e-9 {
		t.Fatalf("g->kg expected 0.001, got %v %v", f, ok)
	}

	// Multi-hop global: case -> pack -> g -> kg = 6 * 500 / 1000 = 3 kg
	if f, ok := g.Factor(prodRice, quCase, quKg); !ok || math.Abs(f-3.0) > 1e-9 {
		t.Fatalf("rice case->kg expected 3.0, got %v %v", f, ok)
	}

	// Product override propagates through multi-hop: case -> pack -> g -> kg = 6 * 750 / 1000 = 4.5 kg
	if f, ok := g.Factor(prodOats, quCase, quKg); !ok || math.Abs(f-4.5) > 1e-9 {
		t.Fatalf("oats case->kg expected 4.5, got %v %v", f, ok)
	}

	// Disconnected unit
	if _, ok := g.Factor(prodOats, quLiter, quGram); ok {
		t.Fatal("expected disconnected liter->gram to fail")
	}
}
