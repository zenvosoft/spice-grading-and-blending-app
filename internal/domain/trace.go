package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
)

// DispatchRow is a sale with its lot.
type DispatchRow struct {
	Dispatch
	Lot LotRow
}

// Trace follows lots in both directions.
type Trace struct {
	Query      string
	Start      []LotRow
	Sources    []LotRow // bought lots behind them
	After      []LotRow // the lots and everything made of them
	Dispatches []DispatchRow
	Stock      float64
	Sold       float64
}

func (g *graph) before(id int64) []int64 {
	l := g.lots[id]
	var out []int64
	if l.JobID != 0 {
		out = append(out, g.jobs[l.JobID].LotID)
	}
	if l.BatchID != 0 {
		for _, x := range g.lines[l.BatchID] {
			out = append(out, x.LotID)
		}
	}
	return out
}

// reach collects everything that next leads to, with the start.
func reach(start []int64, next func(int64) []int64) map[int64]bool {
	seen := map[int64]bool{}
	for todo := start; len(todo) > 0; {
		id := todo[0]
		todo = todo[1:]
		if !seen[id] {
			seen[id] = true
			todo = append(todo, next(id)...)
		}
	}
	return seen
}

func (s *Service) trace(tx *store.Tx, q string) Trace {
	t := Trace{Query: strings.TrimSpace(q)}
	if t.Query == "" {
		return t
	}
	g := s.load(tx)
	same := func(v string) bool { return v != "" && strings.EqualFold(v, t.Query) }
	var start []int64
	for id, l := range g.lots {
		if same(l.Number()) || same(l.Ref) || l.BatchID != 0 && same(g.batches[l.BatchID].Number()) {
			start = append(start, id)
		}
	}
	all := s.dispatches.List(tx, func(d Dispatch) bool { return !d.Void })
	for _, d := range all {
		if same(d.Document) {
			start = append(start, d.LotID)
		}
	}
	after := map[int64][]int64{}
	for id := range g.lots {
		for _, b := range g.before(id) {
			after[b] = append(after[b], id)
		}
	}
	back, on := reach(start, g.before), reach(start, func(id int64) []int64 { return after[id] })
	t.Start = g.rows(func(l Lot) bool { return slices.Contains(start, l.ID) })
	t.Sources = g.rows(func(l Lot) bool { return back[l.ID] && l.Kind == LotBought })
	t.After = g.rows(func(l Lot) bool { return on[l.ID] && !l.Void })
	for _, l := range t.After {
		t.Stock = round2(t.Stock + l.Stock)
	}
	for _, d := range all {
		if on[d.LotID] {
			t.Dispatches = append(t.Dispatches, DispatchRow{d, g.row(g.lots[d.LotID])})
			t.Sold = round2(t.Sold + d.Kg)
		}
	}
	slices.SortFunc(t.Dispatches, func(a, b DispatchRow) int { return cmp.Compare(a.Customer, b.Customer) })
	return t
}

// TraceCode follows a lot, a supplier lot, a batch or a delivery note.
func (s *Service) TraceCode(q string) (Trace, error) {
	var t Trace
	err := s.db.View(func(tx *store.Tx) error { t = s.trace(tx, q); return nil })
	return t, err
}

// HoldTrace stops everything of a trace that is still in stock.
func (s *Service) HoldTrace(actor, q, reason string) (int, error) {
	n := 0
	err := s.db.Update(func(tx *store.Tx) error {
		for _, x := range s.trace(tx, q).After {
			l := x.Lot
			if l.Stock == 0 || l.Hold != "" {
				continue
			}
			l.Hold = reason
			if err := s.lots.Update(tx, &l); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "put on hold", "lot", l.ID, "trace of "+q+": "+reason); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return fault.Invalid("", "Nothing is left here that can be put on hold.")
		}
		return nil
	})
	return n, err
}

// SupplierScore compares the bought grade with the grade given here.
type SupplierScore struct {
	Supplier             Supplier
	Spice                Spice
	Lots                 int
	Kg, Good, Below, Not float64
}

// Share is the part that reached the bought grade, of the graded weight.
func (x SupplierScore) Share() float64 { return ratio(x.Good, x.Good+x.Below) * 100 }

// StockLine is the stock of one spice and grade, or of one recipe.
type StockLine struct {
	Name, Grade        string
	Lots               int
	Kg, Planned, Value float64
}

// Accuracy is the forecast of a blend beside its test.
type Accuracy struct {
	Lot LotRow
	Measured
}

// Reports holds all report data of a period. The stock is that of now.
type Reports struct {
	Suppliers []SupplierScore
	Stock     []StockLine
	Batches   []BatchView
	Accuracy  []Accuracy
	Jobs      []JobRow
}

// Report works out the reports. The limit to is exclusive.
func (s *Service) Report(from, to time.Time) (Reports, error) {
	var r Reports
	err := s.db.View(func(tx *store.Tx) error {
		g := s.load(tx)
		scores, stock := map[string]*SupplierScore{}, map[string]*StockLine{}
		for _, l := range g.rows(func(l Lot) bool { return !l.Void }) {
			if l.Kind == LotBought && l.Spice.Graded && l.ClaimID != 0 && within(l.On, from, to) {
				key := l.Supplier.Code + "\x00" + l.Spice.Code
				x := scores[key]
				if x == nil {
					x = &SupplierScore{Supplier: l.Supplier, Spice: l.Spice}
					scores[key] = x
				}
				x.Lots++
				x.Kg += l.Kg
				reached, _ := best(assess(activeGrades(g.grades[l.SpiceID]), l.Values, g.props))
				switch {
				case len(l.Values) == 0:
					x.Not += l.Kg
				case reached.ID != 0 && reached.Rank <= l.Claim.Rank:
					x.Good += l.Kg
				default:
					x.Below += l.Kg
				}
			}
			if l.Stock > 0 {
				name := l.Spice.Label()
				if l.Blend() {
					name = l.Recipe.Label()
				}
				key := l.Kind[:2] + name + "\x00" + fmt.Sprintf("%03d", l.Grade.Rank) + l.Status()
				x := stock[key]
				if x == nil {
					x = &StockLine{Name: name, Grade: l.Status()}
					stock[key] = x
				}
				x.Lots++
				x.Kg, x.Planned, x.Value = x.Kg+l.Stock, x.Planned+l.Planned, x.Value+l.Stock*l.Price
			}
			if l.Blend() && within(l.On, from, to) {
				b := g.batchRow(g.batches[l.BatchID])
				r.Batches = append(r.Batches, BatchView{BatchRow: b, Out: l})
				for _, m := range s.lotView(tx, g, l.Lot).Findings {
					if m.Known && m.Plan.Known {
						r.Accuracy = append(r.Accuracy, Accuracy{l, m})
					}
				}
			}
		}
		for _, k := range sorted(scores) {
			r.Suppliers = append(r.Suppliers, *scores[k])
		}
		for _, k := range sorted(stock) {
			r.Stock = append(r.Stock, *stock[k])
		}
		for _, j := range g.jobs {
			if !j.Void && within(j.On, from, to) {
				r.Jobs = append(r.Jobs, g.jobRow(j))
			}
		}
		slices.SortFunc(r.Jobs, func(a, b JobRow) int { return cmp.Compare(a.ID, b.ID) })
		return nil
	})
	return r, err
}

func sorted[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Board is the dashboard.
type Board struct {
	Ready                bool
	Spices, Blends, Held float64
	Value                float64
	ToGrade, ToRelease   []LotRow
	Holds, Soon          []LotRow
	Batches              []BatchRow
	Stock                []StockLine
	Settings             Settings
}

// Dashboard collects what needs attention.
func (s *Service) Dashboard() (Board, error) {
	var b Board
	err := s.db.View(func(tx *store.Tx) error {
		g := s.load(tx)
		b.Settings, b.Ready = g.cfg, len(g.spices) > 0 && len(g.props) > 0
		for _, l := range g.rows(func(l Lot) bool { return l.Stock > 0 }) {
			b.Value += l.Stock * l.Price
			switch {
			case l.Hold != "":
				b.Holds, b.Held = append(b.Holds, l), b.Held+l.Stock
			case l.Cleared():
			case l.Blend():
				b.ToRelease = append(b.ToRelease, l)
			default:
				b.ToGrade = append(b.ToGrade, l)
			}
			if l.Soon {
				b.Soon = append(b.Soon, l)
			}
			if l.Blend() {
				b.Blends += l.Stock
			} else {
				b.Spices += l.Stock
			}
		}
		for _, x := range g.batches {
			if x.Status == Planned || x.Status == Weighing {
				b.Batches = append(b.Batches, g.batchRow(x))
			}
		}
		slices.SortFunc(b.Batches, func(a, b BatchRow) int { return cmp.Or(a.On.Compare(b.On), cmp.Compare(a.ID, b.ID)) })
		return nil
	})
	return b, err
}
