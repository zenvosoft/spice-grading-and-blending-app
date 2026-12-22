package domain

import (
	"cmp"
	"slices"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
)

// graph holds the records that lists, plans and traces read together.
type graph struct {
	cfg       Settings
	props     map[int64]Property
	spices    map[int64]Spice
	grades    map[int64][]Grade // by spice, the best first
	grade     map[int64]Grade
	suppliers map[int64]Supplier
	recipes   map[int64]Recipe
	batches   map[int64]Batch
	lots      map[int64]Lot
	jobs      map[int64]Job
	tests     map[int64][]Test
	lines     map[int64][]Line // by batch
	planned   map[int64]float64
	moisture  int64
}

func (s *Service) load(tx *store.Tx) *graph {
	g := &graph{
		cfg: s.config(tx), props: index(tx, s.properties), spices: index(tx, s.spices), grade: index(tx, s.grades), suppliers: index(tx, s.suppliers),
		recipes: index(tx, s.recipes), batches: index(tx, s.batches), lots: index(tx, s.lots), jobs: index(tx, s.jobs),
		grades: map[int64][]Grade{}, tests: map[int64][]Test{}, lines: map[int64][]Line{}, planned: map[int64]float64{},
	}
	for _, p := range g.props {
		if p.Moisture {
			g.moisture = p.ID
		}
	}
	for _, x := range g.grade {
		g.grades[x.SpiceID] = append(g.grades[x.SpiceID], x)
	}
	for _, x := range g.grades {
		slices.SortFunc(x, func(a, b Grade) int { return cmp.Compare(a.Rank, b.Rank) })
	}
	for _, t := range s.tests.List(tx, nil) {
		g.tests[t.LotID] = append(g.tests[t.LotID], t)
	}
	for _, l := range s.lines.List(tx, nil) {
		g.lines[l.BatchID] = append(g.lines[l.BatchID], l)
		if st := g.batches[l.BatchID].Status; !l.Done() && (st == Planned || st == Weighing) {
			g.planned[l.LotID] += l.Plan
		}
	}
	return g
}

// LotRow is a lot with everything it refers to.
type LotRow struct {
	Lot
	Spice    Spice
	Recipe   Recipe
	Supplier Supplier
	Grade    Grade
	Claim    Grade
	Planned  float64 // in batches that are not weighed yet
	Values   map[int64]Current
	Soon     bool
}

func (g *graph) row(l Lot) LotRow {
	return LotRow{
		Lot: l, Spice: g.spices[l.SpiceID], Recipe: g.recipes[l.RecipeID], Supplier: g.suppliers[l.SupplierID], Grade: g.grade[l.GradeID], Claim: g.grade[l.ClaimID],
		Planned: round2(g.planned[l.ID]), Values: current(g.tests[l.ID]), Soon: l.Stock > 0 && !l.BestBefore.IsZero() && days(Today(), l.BestBefore) <= g.cfg.Warn,
	}
}

// rows returns lots, the newest first.
func (g *graph) rows(keep func(Lot) bool) []LotRow {
	var out []LotRow
	for _, l := range g.lots {
		if keep(l) {
			out = append(out, g.row(l))
		}
	}
	slices.SortFunc(out, func(a, b LotRow) int { return cmp.Compare(b.ID, a.ID) })
	return out
}

// Name is what the lot is.
func (x LotRow) Name() string {
	if x.Blend() {
		return x.Recipe.Name
	}
	return x.Spice.Name
}

// Free is the stock that no batch has planned.
func (x LotRow) Free() float64 { return max(round2(x.Stock-x.Planned), 0) }

// Cleared reports whether the quality of the lot was accepted.
func (x LotRow) Cleared() bool {
	if x.Blend() {
		return !x.ReleasedAt.IsZero()
	}
	return x.GradeID != 0 || !x.Spice.Graded
}

// Barred says why the lot must not be used or sold, or "".
func (x LotRow) Barred() string {
	switch {
	case x.Void:
		return "is cancelled"
	case x.Hold != "":
		return "is on hold: " + x.Hold
	case x.Blend() && !x.Cleared():
		return "is not released"
	case !x.Cleared():
		return "has no grade"
	case x.Over():
		return "is past its best-before date"
	}
	return ""
}

// Status is the word shown in lists.
func (x LotRow) Status() string {
	switch {
	case x.Void:
		return "cancelled"
	case x.Hold != "":
		return "on hold"
	case x.Blend() && x.Cleared():
		return "released"
	case x.Blend():
		return "to release"
	case x.GradeID != 0:
		return "grade " + x.Grade.Code
	case x.Spice.Graded:
		return "to grade"
	}
	return "free"
}

// StatusKind is the colour of the status.
func (x LotRow) StatusKind() string {
	switch {
	case x.Void:
		return "muted"
	case x.Hold != "":
		return "bad"
	case !x.Cleared():
		return "warn"
	}
	return "good"
}

// allergens lists what a recipe contains.
func (g *graph) allergens(r Recipe) []string {
	var spices []Spice
	for _, c := range r.Components {
		spices = append(spices, g.spices[c.SpiceID])
	}
	return allergens(spices)
}
