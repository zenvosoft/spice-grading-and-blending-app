package domain

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/audit"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
)

// LineRow is a line with its lot.
type LineRow struct {
	Line
	Lot LotRow
}

// Share is the part of one component in a batch.
type Share struct {
	ComponentRow
	Kg, Percent float64
	OK          bool
}

// BatchRow is a batch with its recipe.
type BatchRow struct {
	Batch
	Recipe Recipe
	Lines  []LineRow
}

// Weighed counts the finished lines.
func (x BatchRow) Weighed() int {
	n := 0
	for _, l := range x.Lines {
		if l.Done() {
			n++
		}
	}
	return n
}

// InKg is the weighed weight, or the planned one before weighing.
func (x BatchRow) InKg() float64 {
	sum := 0.0
	for _, l := range x.Lines {
		sum += l.Amount()
	}
	return round2(sum)
}

// Cost is the value of the material in the batch.
func (x BatchRow) Cost() float64 {
	sum := 0.0
	for _, l := range x.Lines {
		sum += l.Amount() * l.Lot.Price
	}
	return round2(sum)
}

// BatchView is everything on the page of a batch.
type BatchView struct {
	BatchRow
	Shares    []Share
	Values    []Finding
	Problems  []string
	Allergens []string
	Offer     []LotRow // lots that fit the recipe
	Out       LotRow
	Settings  Settings
	Clean     string // why the mixer must be cleaned first
	History   []audit.Entry
}

// PerKg is the material cost of one kilogram of blend.
func (v BatchView) PerKg() float64 { return ratio(v.Cost(), v.InKg()) }

func (g *graph) parts(lines []Line) []part {
	out := make([]part, 0, len(lines))
	for _, l := range lines {
		lot := g.lots[l.LotID]
		out = append(out, part{lot.Number(), l.Amount(), current(g.tests[lot.ID])})
	}
	return out
}

func (g *graph) batchRow(b Batch) BatchRow {
	r := BatchRow{Batch: b, Recipe: g.recipes[b.RecipeID]}
	for _, l := range g.lines[b.ID] {
		r.Lines = append(r.Lines, LineRow{l, g.row(g.lots[l.LotID])})
	}
	slices.SortFunc(r.Lines, func(a, b LineRow) int { return cmp.Compare(a.ID, b.ID) })
	return r
}

// evaluate compares the lines of a batch with the recipe. slack widens the
// range of every component by a percentage of itself.
func (g *graph) evaluate(b BatchRow, slack float64) (shares []Share, values []Finding, problems []string) {
	total := b.InKg()
	for _, c := range g.components(b.Recipe) {
		x := Share{ComponentRow: c}
		for _, l := range b.Lines {
			if l.Lot.SpiceID == c.SpiceID {
				x.Kg = round2(x.Kg + l.Amount())
			}
		}
		x.Percent = ratio(x.Kg, total) * 100
		x.OK = x.Percent >= c.Min*(1-slack/100)-0.02 && x.Percent <= c.Max*(1+slack/100)+0.02
		if !x.OK {
			problems = append(problems, fmt.Sprintf("%s has a share of %.2f %%, allowed are %g to %g %%", c.Spice.Name, x.Percent, c.Min, c.Max))
		}
		shares = append(shares, x)
	}
	parts := g.parts(g.lines[b.ID])
	for _, l := range b.Recipe.Limits {
		f := forecast(parts, l, g.props[l.PropertyID], g.moisture)
		if !f.OK() {
			problems = append(problems, f.Text())
		}
		values = append(values, f)
	}
	return shares, values, problems
}

// fits says why a lot cannot be used for a recipe, or "".
func (g *graph) fits(r Recipe, l LotRow) string {
	i := slices.IndexFunc(r.Components, func(c Component) bool { return c.SpiceID == l.SpiceID })
	if i < 0 || l.Blend() {
		return "is not part of the recipe"
	}
	if why := l.Barred(); why != "" {
		return why
	}
	if low := g.grade[r.Components[i].GradeID]; low.ID != 0 && l.Grade.Rank > low.Rank {
		return fmt.Sprintf("has grade %s, the recipe asks for %s or better", l.Grade.Code, low.Code)
	}
	return ""
}

// offer lists the lots for a recipe, the earliest best-before date first.
func (g *graph) offer(r Recipe) []LotRow {
	out := g.rows(func(l Lot) bool { return l.Stock > 0 })
	out = slices.DeleteFunc(out, func(l LotRow) bool { return l.Free() <= 0 || g.fits(r, l) != "" })
	slices.SortFunc(out, func(a, b LotRow) int {
		return cmp.Or(cmp.Compare(a.Spice.Code, b.Spice.Code), endOf(a.Lot).Compare(endOf(b.Lot)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func endOf(l Lot) time.Time {
	if l.BestBefore.IsZero() {
		return time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	return l.BestBefore
}

// Batches lists batches, the newest first.
func (s *Service) Batches(q, status string, from, to time.Time) ([]BatchRow, error) {
	var out []BatchRow
	err := s.db.View(func(tx *store.Tx) error {
		g := s.load(tx)
		for _, b := range g.batches {
			r := g.batchRow(b)
			if (status == "" || b.Status == status) && within(b.On, from, to) && has(b.Number()+" "+r.Recipe.Label()+" "+b.Note, q) {
				out = append(out, r)
			}
		}
		return nil
	})
	slices.SortFunc(out, func(a, b BatchRow) int { return cmp.Compare(b.ID, a.ID) })
	return out, err
}

// BatchByID returns one batch.
func (s *Service) BatchByID(id int64) (BatchView, error) {
	var v BatchView
	err := s.db.View(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		g := s.load(tx)
		v.BatchRow, v.Settings = g.batchRow(b), g.cfg
		slack := 0.0
		if b.Status == Weighing || b.Status == Mixed {
			slack = v.Recipe.Tolerance
		}
		v.Shares, v.Values, v.Problems = g.evaluate(v.BatchRow, slack)
		v.Allergens = g.allergens(v.Recipe)
		if b.Status == Planned {
			v.Offer = g.offer(v.Recipe)
		}
		if b.LotID != 0 {
			v.Out = g.row(g.lots[b.LotID])
		}
		if b.Status == Weighing {
			for _, m := range g.cfg.MixerList() {
				if left := g.carryOver(b, m); left != "" {
					v.Clean = strings.TrimSpace(v.Clean + " " + left)
				}
			}
		}
		v.History = s.audit.For(tx, "batch", id)
		return nil
	})
	return v, err
}

// carryOver names allergens that the last batch left in a mixer and that the
// recipe does not contain.
func (g *graph) carryOver(b Batch, mixer string) string {
	var last Batch
	for _, x := range g.batches {
		if x.Status == Mixed && x.Mixer == mixer && x.ID != b.ID && (last.ID == 0 || x.MixedAt.After(last.MixedAt)) {
			last = x
		}
	}
	if last.ID == 0 {
		return ""
	}
	own := g.allergens(g.recipes[b.RecipeID])
	var left []string
	for _, a := range g.allergens(g.recipes[last.RecipeID]) {
		if !slices.ContainsFunc(own, func(o string) bool { return strings.EqualFold(o, a) }) {
			left = append(left, a)
		}
	}
	if len(left) == 0 {
		return ""
	}
	return fmt.Sprintf("%s had %s in %s.", mixer, strings.Join(left, ", "), last.Number())
}

// SaveBatch plans a batch or changes the size of a planned one.
func (s *Service) SaveBatch(actor string, id int64, in Batch) (int64, error) {
	return put(s, s.batches, actor, "batch", id, &in, fmt.Sprintf("%g kg on %s", in.Kg, day(in.On)), func(tx *store.Tx, old Batch) error {
		if id != 0 {
			in.RecipeID = old.RecipeID
			if old.Status != Planned {
				return fault.Invalid("", "The batch is %s and cannot be changed.", old.Status)
			}
		}
		r, err := s.recipes.Get(tx, in.RecipeID)
		if err != nil {
			return err
		}
		if r.Status != Approved {
			return fault.Invalid("recipe_id", "%s is not approved.", r.Label())
		}
		in.Status = Planned
		return nil
	})
}

// changeBatch updates a batch in one of the given states.
func (s *Service) changeBatch(actor string, id int64, states []string, change func(*store.Tx, *graph, *Batch) (action, detail string, err error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		if !slices.Contains(states, b.Status) {
			return fault.Invalid("", "%s is %s. This is not possible now.", b.Number(), b.Status)
		}
		action, detail, err := change(tx, s.load(tx), &b)
		if err != nil {
			return err
		}
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "batch", id, detail)
	})
}

// PlanBatch chooses lots. "oldest" takes the target shares from the lots with
// the earliest best-before date. "cheapest" finds the mix with the lowest cost
// that keeps every share and every limit of the recipe.
func (s *Service) PlanBatch(actor string, id int64, mode string) error {
	return s.changeBatch(actor, id, []string{Planned}, func(tx *store.Tx, g *graph, b *Batch) (string, string, error) {
		for _, l := range g.lines[id] {
			if err := s.lines.Delete(tx, l.ID); err != nil {
				return "", "", err
			}
		}
		g = s.load(tx)
		r := g.recipes[b.RecipeID]
		lots := g.offer(r)
		for _, c := range g.components(r) {
			need, free := c.Target, 0.0
			if mode == "cheapest" {
				need = c.Min
			}
			for _, l := range lots {
				if l.SpiceID == c.SpiceID {
					free += l.Free()
				}
			}
			if need = round2(need * b.Kg / 100); free+0.005 < need {
				return "", "", fault.Invalid("", "%s: %g kg are needed, but only %g kg are free in the right grade.", c.Spice.Name, need, round2(free))
			}
		}
		kg := oldest(r, lots, b.Kg)
		if mode == "cheapest" {
			var ok bool
			if kg, ok = cheapest(g, r, lots, b.Kg); !ok {
				if out := untested(g, r, lots); len(out) > 0 {
					return "", "", fault.Invalid("", "No mix keeps all shares and limits. These lots were left out because a result is missing: %s.", strings.Join(out, ", "))
				}
				return "", "", fault.Invalid("", "No mix of the free lots keeps all shares and limits. Buy a better lot or check the recipe.")
			}
		}
		for i, amount := range kg {
			if amount > 0 {
				if err := s.lines.Insert(tx, &Line{BatchID: id, LotID: lots[i].ID, Plan: amount}); err != nil {
					return "", "", err
				}
			}
		}
		return "lots chosen", mode, nil
	})
}

// known reports whether a lot has every result that the limits of r need.
func (g *graph) known(r Recipe, l LotRow) bool {
	for _, x := range r.Limits {
		p := g.props[x.PropertyID]
		_, dry := part{values: l.Values}.weight(p, g.moisture)
		if _, ok := l.Values[p.ID]; !ok || !dry {
			return false
		}
	}
	return true
}

// untested names the lots that cannot be planned for want of a result.
func untested(g *graph, r Recipe, lots []LotRow) []string {
	var out []string
	for _, l := range lots {
		if !g.known(r, l) {
			out = append(out, l.Number())
		}
	}
	return out
}

// oldest fills the target share of every component from its first lots.
func oldest(r Recipe, lots []LotRow, total float64) []float64 {
	out := make([]float64, len(lots))
	for _, c := range r.Components {
		need := round2(c.Target * total / 100)
		for i, l := range lots {
			if l.SpiceID == c.SpiceID && need > 0 {
				out[i] = min(need, l.Free())
				need = round2(need - out[i])
			}
		}
	}
	return out
}

// cheapest solves the mix as a linear program over the share of every lot:
//
//	lowest sum(price x share), where
//	  sum(share) = 1
//	  min <= sum(shares of a component) <= max
//	  share x batch <= free stock
//	  sum(share x mass x (value - max)) <= 0 and sum(share x mass x (value - min)) >= 0
//
// mass is 1, or the dry matter for a property on dry basis. The limits are
// narrowed by the margin of the settings, so that small differences between
// plan and scale do not break them. Lots without a needed result are left out.
func cheapest(g *graph, r Recipe, lots []LotRow, total float64) ([]float64, bool) {
	usable := make([]bool, len(lots))
	for i := range lots {
		usable[i] = g.known(r, lots[i])
	}
	fill := func(value func(int) float64) []float64 {
		a := make([]float64, len(lots))
		for i := range a {
			if usable[i] {
				a[i] = value(i)
			}
		}
		return a
	}
	one := func(int) float64 { return 1 }
	rows := []row{{fill(one), 0, 1}}
	for _, c := range r.Components {
		a := fill(func(i int) float64 {
			if lots[i].SpiceID == c.SpiceID {
				return 1
			}
			return 0
		})
		rows = append(rows, row{a, 1, c.Min / 100}, row{a, -1, c.Max / 100})
	}
	for i, l := range lots {
		if most := l.Free() / total; most < 1 {
			a := make([]float64, len(lots))
			a[i] = 1
			rows = append(rows, row{a, -1, most})
		}
	}
	bound := func(p Property, limit float64, op int) {
		scale := 1 / max(math.Abs(limit), 1)
		rows = append(rows, row{fill(func(i int) float64 {
			w, _ := part{kg: 1, values: lots[i].Values}.weight(p, g.moisture)
			return w * (lots[i].Values[p.ID].Mean - limit) * scale
		}), op, 0})
	}
	for _, l := range r.Limits {
		p := g.props[l.PropertyID]
		if l.Min != nil {
			bound(p, *l.Min*(1+g.cfg.Margin/100), 1)
		}
		if l.Max != nil {
			bound(p, *l.Max*(1-g.cfg.Margin/100), -1)
		}
	}
	x, ok := minimise(fill(func(i int) float64 { return lots[i].Price }), rows)
	if !ok {
		return nil, false
	}
	return portion(x, total), true
}

// portion turns shares into kilograms with two decimals that add up to total.
func portion(share []float64, total float64) []float64 {
	out := make([]float64, len(share))
	rest, big := total, 0
	for i, x := range share {
		out[i] = round2(x * total)
		rest -= out[i]
		if out[i] > out[big] {
			big = i
		}
	}
	if len(out) > 0 {
		out[big] = round2(out[big] + rest)
	}
	return out
}

// AddLine puts a lot on the plan by hand.
func (s *Service) AddLine(actor string, id, lot int64, kg float64) error {
	return s.changeBatch(actor, id, []string{Planned}, func(tx *store.Tx, g *graph, b *Batch) (string, string, error) {
		l, err := s.lots.Get(tx, lot)
		if err != nil {
			return "", "", err
		}
		row := g.row(l)
		if why := g.fits(g.recipes[b.RecipeID], row); why != "" {
			return "", "", fault.Invalid("", "%s %s.", l.Number(), why)
		}
		if kg > row.Free() {
			return "", "", fault.Invalid("", "%s has only %g kg free.", l.Number(), row.Free())
		}
		if slices.ContainsFunc(g.lines[id], func(x Line) bool { return x.LotID == lot }) {
			return "", "", fault.Invalid("", "%s is already on the plan. Take it off first.", l.Number())
		}
		return "lot planned", fmt.Sprintf("%g kg of %s", kg, l.Number()), s.lines.Insert(tx, &Line{BatchID: id, LotID: lot, Plan: kg})
	})
}

func (g *graph) line(batch, id int64) (Line, error) {
	for _, l := range g.lines[batch] {
		if l.ID == id {
			return l, nil
		}
	}
	return Line{}, store.ErrNotFound
}

// DropLine takes a lot off the plan.
func (s *Service) DropLine(actor string, id, line int64) error {
	return s.changeBatch(actor, id, []string{Planned}, func(tx *store.Tx, g *graph, _ *Batch) (string, string, error) {
		l, err := g.line(id, line)
		if err != nil {
			return "", "", err
		}
		return "lot taken off", g.lots[l.LotID].Number(), s.lines.Delete(tx, line)
	})
}

// StartBatch opens the weighing when the plan meets the recipe.
func (s *Service) StartBatch(actor string, id int64) error {
	return s.changeBatch(actor, id, []string{Planned}, func(_ *store.Tx, g *graph, b *Batch) (string, string, error) {
		row := g.batchRow(*b)
		if math.Abs(row.InKg()-b.Kg) > max(b.Kg*0.001, 0.05) {
			return "", "", fault.Invalid("", "The plan has %g kg, the batch %g kg.", row.InKg(), b.Kg)
		}
		if _, _, problems := g.evaluate(row, 0); len(problems) > 0 {
			return "", "", fault.Invalid("", "The plan does not meet the recipe: %s.", strings.Join(problems, "; "))
		}
		b.Status = Weighing
		return "weighing opened", "", nil
	})
}

// Replan goes back from weighing to planning as long as nothing is weighed.
func (s *Service) Replan(actor string, id int64) error {
	return s.changeBatch(actor, id, []string{Weighing}, func(_ *store.Tx, g *graph, b *Batch) (string, string, error) {
		if g.batchRow(*b).Weighed() > 0 {
			return "", "", fault.Invalid("", "Undo the weighings first.")
		}
		b.Status = Planned
		return "back to planning", "", nil
	})
}

// Weighed is one weighing by hand or from a scale.
type Weighed struct {
	Line   int64  // or
	Lot    string // the number on the bag
	Kg     float64
	Key    string
	Remark string
	Accept bool // the user may accept a weight outside the tolerance
}

// Weigh books a weighing. A repeated key with the same data changes nothing.
func (s *Service) Weigh(actor string, id int64, in Weighed) (repeated bool, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		g := s.load(tx)
		i := slices.IndexFunc(g.lines[id], func(l Line) bool {
			return l.ID == in.Line || in.Lot != "" && strings.EqualFold(g.lots[l.LotID].Number(), in.Lot)
		})
		if i < 0 {
			return fault.Invalid("", "Lot %s does not belong to %s. Do not use it.", in.Lot, b.Number())
		}
		l := g.lines[id][i]
		lot := g.lots[l.LotID]
		if in.Key != "" {
			if o, ok := s.lines.First(tx, func(x Line) bool { return x.Key == in.Key }); ok {
				if o.ID != l.ID || o.Kg != in.Kg {
					return fault.Invalid("", "The weighing %s was already used with other data.", in.Key)
				}
				repeated = true
				return nil
			}
		}
		if b.Status != Weighing || l.Done() {
			return fault.Invalid("", "%s is not waiting for %s.", b.Number(), lot.Number())
		}
		if lot.Hold != "" {
			return fault.Invalid("", "%s is on hold: %s", lot.Number(), lot.Hold)
		}
		tol := g.recipes[b.RecipeID].Tolerance
		if off := (in.Kg/l.Plan - 1) * 100; math.Abs(off) > tol+1e-6 && (!in.Accept || in.Remark == "") {
			return fault.Invalid("", "%g kg differ by %+.2f %% from the planned %g kg, allowed are %g %%. A quality manager can accept it with a remark.", in.Kg, off, l.Plan, tol)
		}
		if in.Kg > lot.Stock {
			return fault.Invalid("", "%s has only %g kg in stock. Count it first.", lot.Number(), lot.Stock)
		}
		lot.Stock = round2(lot.Stock - in.Kg)
		if err := s.lots.Update(tx, &lot); err != nil {
			return err
		}
		l.Kg, l.At, l.By, l.Key, l.Remark = in.Kg, time.Now().UTC(), actor, in.Key, in.Remark
		if err := s.lines.Update(tx, &l); err != nil {
			return err
		}
		if err := s.audit.Add(tx, actor, "weighed", "lot", lot.ID, fmt.Sprintf("%g kg into %s", in.Kg, b.Number())); err != nil {
			return err
		}
		detail := fmt.Sprintf("%g kg of %s", in.Kg, lot.Number())
		if in.Remark != "" {
			detail += ", " + in.Remark
		}
		return s.audit.Add(tx, actor, "weighed", "batch", id, detail)
	})
	return repeated, err
}

// UndoWeighing puts a weighed amount back into its bag.
func (s *Service) UndoWeighing(actor string, id, line int64) error {
	return s.changeBatch(actor, id, []string{Weighing}, func(tx *store.Tx, g *graph, _ *Batch) (string, string, error) {
		l, err := g.line(id, line)
		if err != nil {
			return "", "", err
		}
		if !l.Done() {
			return "", "", fault.Invalid("", "This lot is not weighed yet.")
		}
		lot := g.lots[l.LotID]
		detail := fmt.Sprintf("%g kg of %s", l.Kg, lot.Number())
		lot.Stock = round2(lot.Stock + l.Kg)
		if err := s.lots.Update(tx, &lot); err != nil {
			return "", "", err
		}
		l.Kg, l.At, l.By, l.Key, l.Remark = 0, time.Time{}, "", "", ""
		return "weighing undone", detail, s.lines.Update(tx, &l)
	})
}

// Mix is what the operator enters after mixing.
type Mix struct {
	Mixer   string
	Minutes int64
	Kg      float64
	Bags    int64
	Cleaned bool
	Remark  string
}

// FinishBatch books the mixed blend as a new lot, which waits for its release.
func (s *Service) FinishBatch(actor string, id int64, in Mix) error {
	return s.changeBatch(actor, id, []string{Weighing}, func(tx *store.Tx, g *graph, b *Batch) (string, string, error) {
		row := g.batchRow(*b)
		r := row.Recipe
		if row.Weighed() < len(row.Lines) {
			return "", "", fault.Invalid("", "Lots still to be weighed: %d.", len(row.Lines)-row.Weighed())
		}
		if _, _, problems := g.evaluate(row, r.Tolerance); len(problems) > 0 {
			return "", "", fault.Invalid("", "The weighed amounts do not meet the recipe: %s.", strings.Join(problems, "; "))
		}
		if !slices.Contains(g.cfg.MixerList(), in.Mixer) {
			return "", "", fault.Invalid("", "Choose a mixer.")
		}
		if in.Minutes < r.Minutes {
			return "", "", fault.Invalid("", "The recipe asks for at least %d minutes of mixing.", r.Minutes)
		}
		if left := g.carryOver(*b, in.Mixer); left != "" && !in.Cleaned {
			return "", "", fault.Invalid("", "%s Clean the mixer first and confirm it.", left)
		}
		loss := round2(row.InKg() - in.Kg)
		if loss < 0 {
			return "", "", fault.Invalid("", "More comes out (%g kg) than was weighed in (%g kg).", in.Kg, row.InKg())
		}
		if share := loss / row.InKg() * 100; share > g.cfg.Loss && in.Remark == "" {
			return "", "", fault.Invalid("", "%g kg (%.1f %%) are missing. Explain it in the remark.", loss, share)
		}
		now := time.Now().UTC()
		lot := Lot{Kind: LotBlend, RecipeID: r.ID, On: now, BestBefore: shelf(Today(), r.Shelf), Kg: in.Kg, Stock: in.Kg, Bags: in.Bags, Price: round4(row.Cost() / in.Kg), BatchID: id}
		for _, l := range row.Lines {
			if end := l.Lot.BestBefore; !end.IsZero() && (lot.BestBefore.IsZero() || end.Before(lot.BestBefore)) {
				lot.BestBefore = end
			}
		}
		if err := save(s, tx, s.lots, &lot, actor, "lot", fmt.Sprintf("%g kg %s from %s", in.Kg, r.Label(), b.Number())); err != nil {
			return "", "", err
		}
		b.Status, b.Mixer, b.Minutes, b.Cleaned, b.MixedAt, b.Remark, b.LotID = Mixed, in.Mixer, in.Minutes, in.Cleaned, now, in.Remark, lot.ID
		cleaned := ""
		if in.Cleaned {
			cleaned = ", mixer cleaned before"
		}
		return "mixed", fmt.Sprintf("%g kg in %s, %d min%s, lot %s", in.Kg, in.Mixer, in.Minutes, cleaned, lot.Number()), nil
	})
}

// CancelBatch ends a batch that will not be made.
func (s *Service) CancelBatch(actor string, id int64, reason string) error {
	return s.changeBatch(actor, id, []string{Planned, Weighing}, func(_ *store.Tx, g *graph, b *Batch) (string, string, error) {
		if g.batchRow(*b).Weighed() > 0 {
			return "", "", fault.Invalid("", "Undo the weighings first, so that the lots get their weight back.")
		}
		b.Status = Cancelled
		return "cancelled", reason, nil
	})
}
