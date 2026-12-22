package domain

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/audit"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
)

// JobRow is a job with its lots.
type JobRow struct {
	Job
	Lot LotRow
	Out []LotRow
}

// OutKg is the weight of the new lots.
func (x JobRow) OutKg() float64 {
	sum := 0.0
	for _, l := range x.Out {
		sum += l.Kg
	}
	return round2(sum)
}

// Yield is out ÷ in x 100.
func (x JobRow) Yield() float64 { return ratio(x.OutKg(), x.Kg) * 100 }

// Missing is what is neither product nor waste.
func (x JobRow) Missing() float64 { return round2(x.Kg - x.OutKg() - x.Waste) }

func (g *graph) jobRow(j Job) JobRow {
	out := g.rows(func(l Lot) bool { return l.JobID == j.ID })
	slices.Reverse(out)
	return JobRow{Job: j, Lot: g.row(g.lots[j.LotID]), Out: out}
}

// Jobs lists jobs, the newest first.
func (s *Service) Jobs(q, method string, from, to time.Time) ([]JobRow, error) {
	var out []JobRow
	err := s.db.View(func(tx *store.Tx) error {
		g := s.load(tx)
		for _, j := range g.jobs {
			r := g.jobRow(j)
			if (method == "" || j.Method == method) && within(j.On, from, to) && has(j.Number()+" "+r.Lot.Number()+" "+r.Lot.Name(), q) {
				out = append(out, r)
			}
		}
		return nil
	})
	slices.SortFunc(out, func(a, b JobRow) int { return cmp.Compare(b.ID, a.ID) })
	return out, err
}

// JobView is a job with its history.
type JobView struct {
	JobRow
	History []audit.Entry
}

// JobByID returns one job.
func (s *Service) JobByID(id int64) (JobView, error) {
	var v JobView
	err := s.db.View(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		v.JobRow = s.load(tx).jobRow(j)
		v.History = s.audit.For(tx, "job", id)
		return nil
	})
	return v, err
}

// Fraction is one product of a job, such as a sieve size.
type Fraction struct {
	Kg   float64
	Note string
}

// AddJob books a job. The new lots carry its whole cost, the waste carries
// none:
//
//	price = (kg taken x price of the lot + cost of the job) ÷ kg of the new lots
func (s *Service) AddJob(actor string, in Job, spice int64, out []Fraction) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		l, err := s.lots.Get(tx, in.LotID)
		if err != nil {
			return err
		}
		x, err := s.spices.Get(tx, cmp.Or(spice, l.SpiceID))
		if err != nil {
			return err
		}
		if l.Blend() || l.Void || l.Hold != "" {
			return fault.Invalid("lot_id", "%s is a blend, cancelled or on hold.", l.Number())
		}
		if in.On.After(Today()) || in.On.Before(Midnight(l.On)) {
			return fault.Invalid("on", "The day lies before the lot arrived, or in the future.")
		}
		sum := 0.0
		for _, f := range out {
			sum = round2(sum + f.Kg)
		}
		if sum == 0 {
			return fault.Invalid("kg1", "Enter the weight of at least one product.")
		}
		missing := round2(in.Kg - sum - in.Waste)
		if missing < 0 {
			return fault.Invalid("kg", "Products and waste weigh %g kg more than what was taken.", -missing)
		}
		if share := missing / in.Kg * 100; share > s.config(tx).Loss && in.Remark == "" {
			return fault.Invalid("remark", "%g kg (%.1f %%) are missing. Explain it in the remark.", missing, share)
		}
		if err := s.take(tx, &l, in.Kg); err != nil {
			return err
		}
		if err := s.lots.Update(tx, &l); err != nil {
			return err
		}
		in.By = actor
		if err := save(s, tx, s.jobs, &in, actor, "job", fmt.Sprintf("%s: %g kg of %s, products %g kg, waste %g kg", in.Method, in.Kg, l.Number(), sum, in.Waste)); err != nil {
			return err
		}
		if err := s.audit.Add(tx, actor, in.Method, "lot", l.ID, fmt.Sprintf("%g kg, %s", in.Kg, in.Number())); err != nil {
			return err
		}
		for _, f := range out {
			if f.Kg == 0 {
				continue
			}
			w := Lot{Kind: LotWorked, SpiceID: x.ID, SupplierID: l.SupplierID, Ref: l.Ref, Origin: l.Origin, Crop: l.Crop, Note: f.Note, On: in.On, BestBefore: l.BestBefore,
				Kg: f.Kg, Stock: f.Kg, Price: round4((in.Kg*l.Price + in.Cost) / sum), JobID: in.ID}
			if x.ID != l.SpiceID && x.Shelf > 0 {
				if end := shelf(in.On, x.Shelf); w.BestBefore.IsZero() || end.Before(w.BestBefore) {
					w.BestBefore = end
				}
			}
			if err := save(s, tx, s.lots, &w, actor, "lot", fmt.Sprintf("%g kg %s from %s, %s", w.Kg, x.Label(), in.Number(), f.Note)); err != nil {
				return err
			}
		}
		return nil
	})
	return in.ID, err
}

// CancelJob undoes a job as long as its products are untouched.
func (s *Service) CancelJob(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		if j.Void {
			return fault.Invalid("", "The job is already cancelled.")
		}
		planned := s.load(tx).planned
		for _, l := range s.lots.List(tx, func(l Lot) bool { return l.JobID == id }) {
			if l.Stock != l.Kg || planned[l.ID] > 0 || s.tests.Count(tx, func(t Test) bool { return t.LotID == l.ID && t.Void == "" }) > 0 {
				return fault.Invalid("", "%s was used or tested. The job stays.", l.Number())
			}
			l.Void, l.Stock = true, 0
			if err := s.lots.Update(tx, &l); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "cancelled", "lot", l.ID, j.Number()+": "+reason); err != nil {
				return err
			}
		}
		l, err := s.lots.Get(tx, j.LotID)
		if err != nil {
			return err
		}
		l.Stock = round2(l.Stock + j.Kg)
		if err := s.lots.Update(tx, &l); err != nil {
			return err
		}
		j.Void = true
		if err := s.jobs.Update(tx, &j); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "cancelled", "job", id, reason)
	})
}
