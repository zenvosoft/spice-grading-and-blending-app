package domain

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/audit"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
)

// LotFilter narrows a list of lots.
type LotFilter struct {
	Q, State, Kind string
	Spice          int64
}

// Lots lists lots, the newest first. Without a state, only those in stock.
func (s *Service) Lots(f LotFilter) ([]LotRow, error) {
	var out []LotRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, l := range s.load(tx).rows(func(l Lot) bool { return f.State == "all" || l.Stock > 0 }) {
			ok := true
			switch f.State {
			case "open":
				ok = !l.Cleared()
			case "hold":
				ok = l.Hold != ""
			case "soon":
				ok = l.Soon
			case "free":
				ok = l.Barred() == "" && l.Free() > 0
			}
			if ok && (f.Kind == "" || l.Kind == f.Kind) && (f.Spice == 0 || l.SpiceID == f.Spice) &&
				has(strings.Join([]string{l.Number(), l.Name(), l.Spice.Code, l.Recipe.Code, l.Ref, l.Origin, l.Supplier.Label(), l.Status()}, " "), f.Q) {
				out = append(out, l)
			}
		}
		return nil
	})
	return out, err
}

// TestRow is a test with its lot.
type TestRow struct {
	Test
	Lot        LotRow
	Properties map[int64]Property
}

// Text lists the results in words.
func (t TestRow) Text() string {
	var out []string
	for _, r := range t.Results {
		mean, cv := stats(r.Values)
		p := t.Properties[r.PropertyID]
		x := fmt.Sprintf("%s %g %s", p.Name, round2(mean), p.Unit)
		if len(r.Values) > 1 {
			x += fmt.Sprintf(" (n=%d, CV %g %%)", len(r.Values), round2(cv))
		}
		out = append(out, x)
	}
	return strings.Join(out, "; ")
}

// Use is a batch or job that took from a lot.
type Use struct {
	What, Number, Link string
	On                 time.Time
	Kg                 float64
}

// Measured compares the forecast of a blend with its test.
type Measured struct {
	Finding         // the measured value
	Plan    Finding // the forecast
}

// Diff is measured - forecast.
func (m Measured) Diff() float64 { return round2(m.Value - m.Plan.Value) }

// LotView is everything on the page of a lot.
type LotView struct {
	LotRow
	Verdicts   []Verdict
	Best       Grade
	Findings   []Measured
	Mixing     string // what is wrong with the mixing test, or ""
	Properties []Property
	Tests      []TestRow
	Uses       []Use
	Dispatches []Dispatch
	Changes    []Change
	Job        Job
	Batch      Batch
	Allergens  []string
	Settings   Settings
	History    []audit.Entry
}

// LotByID returns one lot.
func (s *Service) LotByID(id int64) (LotView, error) {
	var v LotView
	err := s.db.View(func(tx *store.Tx) error {
		l, err := s.lots.Get(tx, id)
		if err != nil {
			return err
		}
		g := s.load(tx)
		v = s.lotView(tx, g, l)
		v.History = s.audit.For(tx, "lot", id)
		return nil
	})
	return v, err
}

func (s *Service) lotView(tx *store.Tx, g *graph, l Lot) LotView {
	id := l.ID
	v := LotView{LotRow: g.row(l), Settings: g.cfg, Job: g.jobs[l.JobID], Batch: g.batches[l.BatchID]}
	v.Dispatches = s.dispatches.List(tx, func(d Dispatch) bool { return d.LotID == id })
	v.Changes = s.changes.List(tx, func(c Change) bool { return c.LotID == id })
	for _, t := range g.tests[id] {
		v.Tests = append(v.Tests, TestRow{Test: t, Lot: v.LotRow, Properties: g.props})
	}
	slices.SortFunc(v.Tests, func(a, b TestRow) int { return cmp.Or(b.On.Compare(a.On), cmp.Compare(b.ID, a.ID)) })
	wanted := map[int64]bool{}
	if l.Blend() {
		v.Allergens = g.allergens(v.Recipe)
		plan := g.parts(g.lines[l.BatchID])
		for _, f := range findings(v.Recipe.Limits, v.Values, g.props) {
			v.Findings = append(v.Findings, Measured{f, forecast(plan, f.Limit, f.Property, g.moisture)})
			wanted[f.Property.ID] = true
		}
		v.Mixing = mixing(v.Recipe, v.Values, g)
		wanted[v.Recipe.TracerID] = true
	} else {
		v.Allergens = allergens([]Spice{v.Spice})
		v.Verdicts = assess(activeGrades(g.grades[l.SpiceID]), v.Values, g.props)
		v.Best, _ = best(v.Verdicts)
		for _, x := range v.Verdicts {
			for _, l := range x.Grade.Limits {
				wanted[l.PropertyID] = true
			}
		}
	}
	for _, p := range g.props {
		if p.Active {
			v.Properties = append(v.Properties, p)
		}
	}
	slices.SortFunc(v.Properties, func(a, b Property) int {
		if wanted[a.ID] != wanted[b.ID] {
			if wanted[a.ID] {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Code, b.Code)
	})
	for _, j := range g.jobs {
		if j.LotID == id && !j.Void {
			v.Uses = append(v.Uses, Use{j.Method, j.Number(), fmt.Sprintf("/jobs/%d", j.ID), j.On, j.Kg})
		}
	}
	for _, lines := range g.lines {
		for _, x := range lines {
			if x.LotID == id && x.Done() {
				b := g.batches[x.BatchID]
				v.Uses = append(v.Uses, Use{g.recipes[b.RecipeID].Label(), b.Number(), fmt.Sprintf("/batches/%d", b.ID), x.At, x.Kg})
			}
		}
	}
	slices.SortFunc(v.Uses, func(a, b Use) int { return cmp.Or(a.On.Compare(b.On), cmp.Compare(a.Number, b.Number)) })
	return v
}

func activeGrades(g []Grade) []Grade {
	return slices.DeleteFunc(slices.Clone(g), func(x Grade) bool { return !x.Active })
}

// mixing checks the coefficient of variation of the tracer property.
func mixing(r Recipe, values map[int64]Current, g *graph) string {
	if r.TracerID == 0 {
		return ""
	}
	name, c := g.props[r.TracerID].Name, values[r.TracerID]
	if int64(c.N) < g.cfg.Samples {
		return fmt.Sprintf("%s needs %d samples from different places of the batch, there are %d", name, g.cfg.Samples, c.N)
	}
	if c.CV > r.MaxCV+1e-9 {
		return fmt.Sprintf("%s varies by %g %%, allowed are %g %%: the batch is not mixed evenly", name, round2(c.CV), r.MaxCV)
	}
	return ""
}

// shelf returns the end of the shelf life, or the zero time.
func shelf(from time.Time, months int64) time.Time {
	if months == 0 {
		return time.Time{}
	}
	return from.AddDate(0, int(months), 0)
}

// Receive books a bought lot.
func (s *Service) Receive(actor string, in Lot) (Lot, error) {
	in.Ref, in.Origin = strings.TrimSpace(in.Ref), code(in.Origin)
	err := s.db.Update(func(tx *store.Tx) error {
		x, err := s.spices.Get(tx, in.SpiceID)
		if err != nil {
			return err
		}
		sup, err := s.suppliers.Get(tx, in.SupplierID)
		if err != nil {
			return err
		}
		if !x.Active || !sup.Active {
			return fault.Invalid("spice_id", "The spice or the supplier is not in use.")
		}
		if in.On.After(Today()) {
			return fault.Invalid("on", "The day is in the future.")
		}
		if _, dup := s.lots.First(tx, func(l Lot) bool {
			return l.Kind == LotBought && !l.Void && l.SupplierID == in.SupplierID && l.SpiceID == in.SpiceID && strings.EqualFold(l.Ref, in.Ref)
		}); dup {
			return fault.Invalid("ref", "Lot %s of %s is already booked.", in.Ref, sup.Name)
		}
		if in.ClaimID != 0 {
			g, err := s.grades.Get(tx, in.ClaimID)
			if err != nil {
				return err
			}
			if g.SpiceID != in.SpiceID {
				return fault.Invalid("claim_id", "Grade %s belongs to another spice.", g.Code)
			}
		}
		if in.BestBefore.IsZero() {
			in.BestBefore = shelf(in.On, x.Shelf)
		}
		in.Kind, in.Stock = LotBought, in.Kg
		return save(s, tx, s.lots, &in, actor, "lot", fmt.Sprintf("%g kg %s from %s, lot %s", in.Kg, x.Label(), sup.Label(), in.Ref))
	})
	return in, err
}

// EditLot corrects the papers of a bought lot. The weight is corrected by a count.
func (s *Service) EditLot(actor string, id int64, in Lot) error {
	return s.changeLot(id, func(tx *store.Tx, l *Lot) (string, string, error) {
		if l.Kind != LotBought || l.Void {
			return "", "", fault.Invalid("", "Only a bought lot has papers to correct.")
		}
		l.Origin, l.Crop, l.Note, l.Price, l.BestBefore, l.Bags = code(in.Origin), in.Crop, in.Note, in.Price, in.BestBefore, in.Bags
		return "updated", fmt.Sprintf("origin %s, crop %s, price %g, best before %s, bags %d", l.Origin, l.Crop, l.Price, day(l.BestBefore), l.Bags), nil
	}, actor)
}

// changeLot updates one lot and writes the audit line.
func (s *Service) changeLot(id int64, change func(*store.Tx, *Lot) (action, detail string, err error), actor string) error {
	return s.db.Update(func(tx *store.Tx) error {
		l, err := s.lots.Get(tx, id)
		if err != nil {
			return err
		}
		action, detail, err := change(tx, &l)
		if err != nil {
			return err
		}
		if err := s.lots.Update(tx, &l); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "lot", id, detail)
	})
}

// addTest books a test and looks at the grade or release of the lot again.
func (s *Service) addTest(tx *store.Tx, actor string, in *Test) (string, error) {
	l, err := s.lots.Get(tx, in.LotID)
	if err != nil {
		return "", err
	}
	if l.Void {
		return "", fault.Invalid("", "%s is cancelled.", l.Number())
	}
	if in.On.After(Today()) || in.On.Before(Midnight(l.On)) {
		return "", fault.Invalid("on", "The day of the test lies before the lot arrived, or in the future.")
	}
	if len(in.Results) == 0 {
		return "", fault.Invalid("", "Enter at least one result.")
	}
	if t, dup := s.tests.First(tx, func(t Test) bool {
		return t.LotID == in.LotID && t.Void == "" && t.Ref == in.Ref && slices.ContainsFunc(t.Results, func(r Result) bool {
			return slices.ContainsFunc(in.Results, func(x Result) bool { return x.PropertyID == r.PropertyID })
		})
	}); dup {
		return "", fault.Invalid("ref", "Report %s of %s is already booked for %s.", t.Ref, day(t.On), l.Number())
	}
	props := index(tx, s.properties)
	for _, r := range in.Results {
		p, ok := props[r.PropertyID]
		if !ok {
			return "", store.ErrNotFound
		}
		if p.Moisture && slices.Max(r.Values) > 100 {
			return "", fault.Invalid("", "Moisture is above 100 %%.")
		}
	}
	in.By = actor
	if err := s.tests.Insert(tx, in); err != nil {
		return "", err
	}
	row := TestRow{Test: *in, Properties: props}
	if err := s.audit.Add(tx, actor, "tested", "lot", in.LotID, in.Lab+" "+in.Ref+": "+row.Text()); err != nil {
		return "", err
	}
	return s.recheck(tx, actor, l)
}

// recheck puts a lot on hold when new results no longer fit the grade or the
// release it already has. It returns the reason.
func (s *Service) recheck(tx *store.Tx, actor string, l Lot) (string, error) {
	g := s.load(tx)
	row, why := g.row(l), ""
	switch {
	case l.GradeID != 0:
		if v := assess([]Grade{row.Grade}, row.Values, g.props)[0]; !v.Pass() {
			why = "grade " + row.Grade.Code + " no longer fits: " + v.Reasons()
			l.GradeID, l.GradedBy, l.GradedAt = 0, "", time.Time{}
		}
	case row.Blend() && row.Cleared():
		if open := unfit(row, g); open != "" {
			why = "results after the release: " + open
			l.ReleasedBy, l.ReleasedAt = "", time.Time{}
		}
	}
	if why == "" {
		return "", nil
	}
	if l.Hold == "" {
		l.Hold = why
	}
	if err := s.lots.Update(tx, &l); err != nil {
		return "", err
	}
	return why, s.audit.Add(tx, actor, "put on hold", "lot", l.ID, why)
}

// unfit lists what stands against the release of a blend.
func unfit(l LotRow, g *graph) string {
	why := Verdict{Findings: findings(l.Recipe.Limits, l.Values, g.props)}
	var out []string
	if len(why.Open()) > 0 {
		out = append(out, why.Reasons())
	}
	if m := mixing(l.Recipe, l.Values, g); m != "" {
		out = append(out, m)
	}
	return strings.Join(out, "; ")
}

// AddTest books a laboratory report. The text says why the lot was stopped.
func (s *Service) AddTest(actor string, in Test) (string, error) {
	why := ""
	err := s.db.Update(func(tx *store.Tx) error {
		var err error
		why, err = s.addTest(tx, actor, &in)
		return err
	})
	return why, err
}

// WithdrawTest takes a wrong report back. It stays readable.
func (s *Service) WithdrawTest(actor string, id int64, reason string) (int64, error) {
	lot := int64(0)
	err := s.db.Update(func(tx *store.Tx) error {
		t, err := s.tests.Get(tx, id)
		if err != nil {
			return err
		}
		if lot = t.LotID; t.Void != "" {
			return fault.Invalid("", "The report was already withdrawn.")
		}
		t.Void = reason
		if err := s.tests.Update(tx, &t); err != nil {
			return err
		}
		if err := s.audit.Add(tx, actor, "report withdrawn", "lot", lot, t.Ref+": "+reason); err != nil {
			return err
		}
		l, err := s.lots.Get(tx, lot)
		if err != nil {
			return err
		}
		_, err = s.recheck(tx, actor, l)
		return err
	})
	return lot, err
}

// Tests lists laboratory reports, the newest first.
func (s *Service) Tests(q string, from, to time.Time) ([]TestRow, error) {
	var out []TestRow
	err := s.db.View(func(tx *store.Tx) error {
		g := s.load(tx)
		for id, tests := range g.tests {
			l := g.row(g.lots[id])
			for _, t := range tests {
				if within(t.On, from, to) && has(l.Number()+" "+l.Name()+" "+t.Lab+" "+t.Ref, q) {
					out = append(out, TestRow{Test: t, Lot: l, Properties: g.props})
				}
			}
		}
		return nil
	})
	slices.SortFunc(out, func(a, b TestRow) int { return cmp.Or(b.On.Compare(a.On), cmp.Compare(b.ID, a.ID)) })
	return out, err
}

// ImportResults reads a list of the laboratory with the columns lot, property,
// value and optionally report. Lines of one lot and report become one test.
func (s *Service) ImportResults(actor string, raw []byte, on time.Time, lab string) (tests, lines int, err error) {
	// Lists come with the line ends of any system.
	text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(string(raw), "\ufeff"))
	r := csv.NewReader(strings.NewReader(text))
	r.TrimLeadingSpace = true
	head, _, _ := strings.Cut(text, "\n")
	for _, sep := range []rune{';', '\t'} {
		if strings.ContainsRune(head, sep) {
			r.Comma = sep
		}
	}
	names, err := r.Read()
	if err != nil {
		return 0, 0, fault.Invalid("data", "The file is empty or is not a CSV file.")
	}
	column := map[string]int{}
	for i, n := range names {
		column[strings.ToLower(strings.TrimSpace(n))] = i
	}
	for _, n := range []string{"lot", "property", "value"} {
		if _, ok := column[n]; !ok {
			return 0, 0, fault.Invalid("data", "Column %q is missing.", n)
		}
	}
	err = s.db.Update(func(tx *store.Tx) error {
		lots, props := map[string]int64{}, map[string]int64{}
		for _, l := range s.lots.List(tx, nil) {
			lots[l.Number()] = l.ID
		}
		for _, p := range s.properties.List(tx, func(p Property) bool { return p.Active }) {
			props[p.Code] = p.ID
		}
		var order []string
		found := map[string]*Test{}
		for {
			rec, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return fault.Invalid("data", "%s. Nothing was imported.", err)
			}
			line, _ := r.FieldPos(0)
			cell := func(n string) string {
				if i, ok := column[n]; ok {
					return strings.TrimSpace(rec[i])
				}
				return ""
			}
			lot, ok := lots[code(cell("lot"))]
			if !ok {
				return fault.Invalid("data", "Line %d: lot %q is unknown. Nothing was imported.", line, cell("lot"))
			}
			prop, ok := props[code(cell("property"))]
			if !ok {
				return fault.Invalid("data", "Line %d: property %q is unknown. Nothing was imported.", line, cell("property"))
			}
			v, err := ParseValues(cell("value"))
			if err != nil || len(v) != 1 {
				return fault.Invalid("data", "Line %d: value %q cannot be used. Nothing was imported.", line, cell("value"))
			}
			ref := cell("report")
			if ref == "" {
				ref = "List of " + day(on)
			}
			key := fmt.Sprint(lot, " ", ref)
			t := found[key]
			if t == nil {
				t = &Test{LotID: lot, On: on, Lab: lab, Ref: ref}
				found[key] = t
				order = append(order, key)
			}
			lines++
			if i := slices.IndexFunc(t.Results, func(x Result) bool { return x.PropertyID == prop }); i >= 0 {
				t.Results[i].Values = append(t.Results[i].Values, v[0])
			} else {
				t.Results = append(t.Results, Result{prop, v})
			}
		}
		if len(order) == 0 {
			return fault.Invalid("data", "The file has no results.")
		}
		for _, k := range order {
			if _, err := s.addTest(tx, actor, found[k]); err != nil {
				return err
			}
		}
		tests = len(order)
		return nil
	})
	return tests, lines, err
}

// GradeLot gives a lot a grade that its results allow. A lower grade than the
// best one needs a remark.
func (s *Service) GradeLot(actor string, id, grade int64, remark string) error {
	return s.changeLot(id, func(tx *store.Tx, l *Lot) (string, string, error) {
		x, err := s.grades.Get(tx, grade)
		if err != nil {
			return "", "", err
		}
		g := s.load(tx)
		row := g.row(*l)
		if l.Void || l.Blend() || !row.Spice.Graded || x.SpiceID != l.SpiceID || !x.Active {
			return "", "", fault.Invalid("", "Grade %s cannot be given to %s.", x.Code, l.Number())
		}
		verdicts := assess(activeGrades(g.grades[l.SpiceID]), row.Values, g.props)
		for _, v := range verdicts {
			if v.Grade.ID == grade && !v.Pass() {
				return "", "", fault.Invalid("", "%s does not reach grade %s: %s.", l.Number(), x.Code, v.Reasons())
			}
		}
		if b, _ := best(verdicts); b.ID != grade && remark == "" {
			return "", "", fault.Invalid("", "The results allow grade %s. Explain in the remark why it is graded lower.", b.Code)
		}
		l.GradeID, l.GradedBy, l.GradedAt = grade, actor, time.Now().UTC()
		return "graded", strings.TrimSpace(x.Code + " " + remark), nil
	}, actor)
}

// ReleaseLot clears a blend for sale after its results met the recipe.
func (s *Service) ReleaseLot(actor string, id int64) error {
	return s.changeLot(id, func(tx *store.Tx, l *Lot) (string, string, error) {
		g := s.load(tx)
		row := g.row(*l)
		if !l.Blend() || l.Void || row.Cleared() {
			return "", "", fault.Invalid("", "%s has nothing to release.", l.Number())
		}
		if l.Hold != "" {
			return "", "", fault.Invalid("", "%s %s.", l.Number(), row.Barred())
		}
		if why := unfit(row, g); why != "" {
			return "", "", fault.Invalid("", "%s cannot be released: %s.", l.Number(), why)
		}
		l.ReleasedBy, l.ReleasedAt = actor, time.Now().UTC()
		return "released", "", nil
	}, actor)
}

// HoldLot stops a lot.
func (s *Service) HoldLot(actor string, id int64, reason string) error {
	return s.changeLot(id, func(_ *store.Tx, l *Lot) (string, string, error) {
		if l.Void || l.Hold != "" {
			return "", "", fault.Invalid("", "%s is cancelled or already on hold.", l.Number())
		}
		l.Hold = reason
		return "put on hold", reason, nil
	}, actor)
}

// FreeLot lifts a hold.
func (s *Service) FreeLot(actor string, id int64, reason string) error {
	return s.changeLot(id, func(_ *store.Tx, l *Lot) (string, string, error) {
		if l.Hold == "" {
			return "", "", fault.Invalid("", "%s is not on hold.", l.Number())
		}
		was := l.Hold
		l.Hold = ""
		return "hold lifted", reason + " (was: " + was + ")", nil
	}, actor)
}

// AdjustLot books a count, waste or a return to the supplier. For a count, kg
// is the weight found, otherwise the weight that leaves.
func (s *Service) AdjustLot(actor string, id int64, kind string, kg float64, reason string) error {
	return s.changeLot(id, func(tx *store.Tx, l *Lot) (string, string, error) {
		if l.Void {
			return "", "", fault.Invalid("", "%s is cancelled.", l.Number())
		}
		if kind == Returned && l.Kind != LotBought {
			return "", "", fault.Invalid("", "Only a bought lot goes back to its supplier.")
		}
		change := round2(-kg)
		if kind == Counted {
			change = round2(kg - l.Stock)
		}
		if change == 0 {
			return "", "", fault.Invalid("", "This changes nothing.")
		}
		if err := s.take(tx, l, -change); err != nil {
			return "", "", err
		}
		if err := s.changes.Insert(tx, &Change{LotID: id, Kind: kind, Kg: change, Reason: reason, By: actor}); err != nil {
			return "", "", err
		}
		return kind, fmt.Sprintf("%+g kg: %s", change, reason), nil
	}, actor)
}

// take removes weight from the stock of a lot, or puts it back when kg is
// negative. The caller stores the lot.
func (s *Service) take(tx *store.Tx, l *Lot, kg float64) error {
	left := round2(l.Stock - kg)
	if left < 0 {
		return fault.Invalid("", "%s has only %g kg in stock.", l.Number(), l.Stock)
	}
	if free := round2(s.load(tx).row(*l).Free()); kg > free {
		return fault.Invalid("", "%s has %g kg in stock, but a batch has planned a part of it. %g kg are free.", l.Number(), l.Stock, free)
	}
	l.Stock = left
	return nil
}

// AddDispatch books a sale.
func (s *Service) AddDispatch(actor string, in Dispatch) error {
	return s.changeLot(in.LotID, func(tx *store.Tx, l *Lot) (string, string, error) {
		if why := s.load(tx).row(*l).Barred(); why != "" {
			return "", "", fault.Invalid("", "%s %s.", l.Number(), why)
		}
		if in.On.After(Today()) || in.On.Before(Midnight(l.On)) {
			return "", "", fault.Invalid("", "The day lies before the lot was made, or in the future.")
		}
		if err := s.take(tx, l, in.Kg); err != nil {
			return "", "", err
		}
		if err := s.dispatches.Insert(tx, &in); err != nil {
			return "", "", err
		}
		return "dispatched", fmt.Sprintf("%g kg to %s, %s", in.Kg, in.Customer, in.Document), nil
	}, actor)
}

// CancelDispatch takes back a sale that did not leave.
func (s *Service) CancelDispatch(actor string, lot, id int64, reason string) error {
	return s.changeLot(lot, func(tx *store.Tx, l *Lot) (string, string, error) {
		d, err := s.dispatches.Get(tx, id)
		if err != nil {
			return "", "", err
		}
		if d.LotID != lot || d.Void {
			return "", "", fault.Invalid("", "The dispatch is already cancelled.")
		}
		d.Void = true
		l.Stock = round2(l.Stock + d.Kg)
		return "dispatch cancelled", fmt.Sprintf("%g kg, %s: %s", d.Kg, d.Document, reason), s.dispatches.Update(tx, &d)
	}, actor)
}

// VoidLot cancels a bought lot that was entered by mistake.
func (s *Service) VoidLot(actor string, id int64, reason string) error {
	return s.changeLot(id, func(tx *store.Tx, l *Lot) (string, string, error) {
		if l.Kind != LotBought || l.Void || l.Stock != l.Kg || s.load(tx).planned[id] > 0 || s.changes.Count(tx, func(c Change) bool { return c.LotID == id }) > 0 {
			return "", "", fault.Invalid("", "Only a bought lot that nobody has used can be cancelled.")
		}
		l.Void, l.Stock = true, 0
		return "cancelled", reason, nil
	}, actor)
}
