package unitgraph

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sync/atomic"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
)

const maxBFSDepth = 6

type edge struct {
	to     int64
	factor float64
}

type edgeKey struct {
	from int64
	to   int64
}

type snapshot struct {
	// global edges: direct + auto-inverted
	global map[edgeKey]float64
	// per-product explicit edges keyed by productID
	product map[int64]map[edgeKey]float64
}

// Graph converts amounts between units of measure in memory, supporting global rules,
// product-specific overrides, reverse conversions, and multi-step chains (e.g. case -> pack -> g -> kg).
type Graph struct {
	snap atomic.Pointer[snapshot]
}

// New initializes an empty Graph.
func New() *Graph {
	g := &Graph{}
	g.snap.Store(&snapshot{
		global:  make(map[edgeKey]float64),
		product: make(map[int64]map[edgeKey]float64),
	})
	return g
}

// Reload loads all rows from quantity_unit_conversions into a fresh immutable snapshot.
func (g *Graph) Reload(ctx context.Context, q db.Queryer) error {
	rows, err := q.QueryContext(ctx, `SELECT from_qu_id, to_qu_id, factor, product_id FROM quantity_unit_conversions`)
	if err != nil {
		return fmt.Errorf("reload unit conversions: %w", err)
	}
	defer rows.Close()

	var convs []domain.UnitConversion
	for rows.Next() {
		var c domain.UnitConversion
		var pid sql.NullInt64
		if err := rows.Scan(&c.FromQUID, &c.ToQUID, &c.Factor, &pid); err != nil {
			return fmt.Errorf("scan unit conversion: %w", err)
		}
		if pid.Valid {
			v := pid.Int64
			c.ProductID = &v
		}
		convs = append(convs, c)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	g.LoadSlice(convs)
	return nil
}

// LoadSlice replaces the graph snapshot from an in-memory conversion slice (useful for tests).
func (g *Graph) LoadSlice(convs []domain.UnitConversion) {
	s := &snapshot{
		global:  make(map[edgeKey]float64),
		product: make(map[int64]map[edgeKey]float64),
	}

	// First pass: direct edges
	for _, c := range convs {
		if c.Factor <= 0 || math.IsNaN(c.Factor) || math.IsInf(c.Factor, 0) || c.FromQUID == c.ToQUID {
			continue
		}
		if c.ProductID == nil {
			s.global[edgeKey{from: c.FromQUID, to: c.ToQUID}] = c.Factor
		} else {
			pid := *c.ProductID
			if s.product[pid] == nil {
				s.product[pid] = make(map[edgeKey]float64)
			}
			s.product[pid][edgeKey{from: c.FromQUID, to: c.ToQUID}] = c.Factor
		}
	}

	// Second pass: add inverse edges where no explicit reverse edge exists
	for _, c := range convs {
		if c.Factor <= 0 || math.IsNaN(c.Factor) || math.IsInf(c.Factor, 0) || c.FromQUID == c.ToQUID {
			continue
		}
		inv := edgeKey{from: c.ToQUID, to: c.FromQUID}
		if c.ProductID == nil {
			if _, exists := s.global[inv]; !exists {
				s.global[inv] = 1.0 / c.Factor
			}
		} else {
			pm := s.product[*c.ProductID]
			if _, exists := pm[inv]; !exists {
				pm[inv] = 1.0 / c.Factor
			}
		}
	}

	g.snap.Store(s)
}

// Factor resolves the conversion factor from fromQU to toQU for productID.
// Product-specific edges override global edges for the same directed pair.
func (g *Graph) Factor(productID, fromQU, toQU int64) (float64, bool) {
	if fromQU == toQU {
		return 1.0, true
	}
	s := g.snap.Load()
	if s == nil {
		return 0, false
	}

	// Fast path: direct product edge, then direct global edge.
	directKey := edgeKey{from: fromQU, to: toQU}
	if pm := s.product[productID]; pm != nil {
		if f, ok := pm[directKey]; ok {
			return f, true
		}
	}
	if f, ok := s.global[directKey]; ok {
		// Ensure product didn't define an overriding direct edge (already checked above).
		return f, true
	}

	// Build effective adjacency map: global edges overridden by product-specific edges.
	adj := make(map[int64][]edge)
	pm := s.product[productID]
	for k, f := range s.global {
		if pm != nil {
			if _, overridden := pm[k]; overridden {
				continue
			}
		}
		adj[k.from] = append(adj[k.from], edge{to: k.to, factor: f})
	}
	for k, f := range pm {
		adj[k.from] = append(adj[k.from], edge{to: k.to, factor: f})
	}

	type node struct {
		qu     int64
		factor float64
		depth  int
	}
	queue := []node{{qu: fromQU, factor: 1.0, depth: 0}}
	visited := map[int64]bool{fromQU: true}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxBFSDepth {
			continue
		}
		for _, e := range adj[cur.qu] {
			if visited[e.to] {
				continue
			}
			nextFactor := cur.factor * e.factor
			if e.to == toQU {
				return nextFactor, true
			}
			visited[e.to] = true
			queue = append(queue, node{qu: e.to, factor: nextFactor, depth: cur.depth + 1})
		}
	}

	return 0, false
}

// Convert converts amount from fromQU to toQU for productID, returning a structured
// domain error if no conversion path exists.
func (g *Graph) Convert(productID, fromQU, toQU int64, amount float64) (float64, error) {
	f, ok := g.Factor(productID, fromQU, toQU)
	if !ok {
		return 0, domain.UnitConversionMissing(productID, fromQU, toQU)
	}
	return amount * f, nil
}
