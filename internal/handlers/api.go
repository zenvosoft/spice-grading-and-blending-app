package handlers

import (
	"slices"
	"strings"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/domain"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/web"
)

// lotNumber finds the lot behind a printed number.
func (s *server) lotNumber(number string) (domain.LotRow, error) {
	rows, err := s.svc.Lots(domain.LotFilter{Q: number, State: "all"})
	for _, l := range rows {
		if strings.EqualFold(l.Number(), strings.TrimSpace(number)) {
			return l, err
		}
	}
	if err == nil {
		err = store.ErrNotFound
	}
	return domain.LotRow{}, err
}

func (s *server) batchNumber(number string) (domain.BatchRow, error) {
	rows, err := s.svc.Batches(number, "", time.Time{}, time.Time{})
	for _, b := range rows {
		if strings.EqualFold(b.Number(), strings.TrimSpace(number)) {
			return b, err
		}
	}
	if err == nil {
		err = store.ErrNotFound
	}
	return domain.BatchRow{}, err
}

// unknown turns a missing record of a posted body into an ordinary refusal.
func unknown(err error, what, number string) error {
	if err == store.ErrNotFound {
		return fault.Invalid("", "%s %q is unknown.", what, number)
	}
	return err
}

func (s *server) apiLot(c *web.Ctx) error {
	l, err := s.lotNumber(c.R.PathValue("number"))
	if err != nil {
		return err
	}
	props, err := s.svc.Properties("", false)
	if err != nil {
		return err
	}
	type value struct {
		Property string  `json:"property"`
		Unit     string  `json:"unit"`
		Mean     float64 `json:"mean"`
		Samples  int     `json:"samples"`
		CV       float64 `json:"cv_percent"`
		On       string  `json:"tested"`
	}
	values := []value{}
	for _, p := range props {
		if v, ok := l.Values[p.ID]; ok {
			values = append(values, value{p.Code, p.Unit, v.Mean, v.N, v.CV, web.FormatDate(v.On)})
		}
	}
	return c.JSON(200, map[string]any{
		"lot": l.Number(), "kind": l.Kind, "name": l.Name(), "status": l.Status(), "grade": l.Grade.Code, "hold": l.Hold, "usable": l.Barred() == "", "stock_kg": l.Stock, "free_kg": l.Free(),
		"supplier": l.Supplier.Name, "supplier_lot": l.Ref, "origin": l.Origin, "best_before": web.FormatDate(l.BestBefore), "results": values,
	})
}

func (s *server) apiBatch(c *web.Ctx) error {
	b, err := s.batchNumber(c.R.PathValue("number"))
	if err != nil {
		return err
	}
	type line struct {
		Lot     string  `json:"lot"`
		Name    string  `json:"name"`
		Plan    float64 `json:"plan_kg"`
		Lowest  float64 `json:"min_kg"`
		Highest float64 `json:"max_kg"`
		Kg      float64 `json:"weighed_kg"`
		Done    bool    `json:"done"`
	}
	lines := []line{}
	for _, l := range b.Lines {
		tol := l.Plan * b.Recipe.Tolerance / 100
		lines = append(lines, line{l.Lot.Number(), l.Lot.Name(), l.Plan, l.Plan - tol, l.Plan + tol, l.Kg, l.Done()})
	}
	return c.JSON(200, map[string]any{"batch": b.Number(), "recipe": b.Recipe.Label(), "status": b.Status, "kg": b.Kg, "lines": lines})
}

// apiWeigh books the weight of a scale. It answers 201, or 200 when the same
// weighing was booked before.
func (s *server) apiWeigh(c *web.Ctx) error {
	var in struct {
		ID    string  `json:"id"`
		Batch string  `json:"batch"`
		Lot   string  `json:"lot"`
		Kg    float64 `json:"kg"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	if in.ID == "" || len(in.ID) > 60 || in.Lot == "" || !(in.Kg > 0 && in.Kg <= 1e6) {
		return fault.Invalid("", "Send id (at most 60 characters), batch, lot and kg above 0.")
	}
	b, err := s.batchNumber(in.Batch)
	if err != nil {
		return unknown(err, "Batch", in.Batch)
	}
	repeated, err := s.svc.Weigh(c.Actor(), b.ID, domain.Weighed{Lot: in.Lot, Kg: in.Kg, Key: in.ID})
	if err != nil {
		return err
	}
	out := map[string]any{"id": in.ID, "batch": b.Number(), "lot": strings.ToUpper(in.Lot), "kg": in.Kg, "repeated": repeated}
	if repeated {
		return c.JSON(200, out)
	}
	return c.JSON(201, out)
}

// apiResults books a report of a laboratory system or instrument.
func (s *server) apiResults(c *web.Ctx) error {
	var in struct {
		Lot     string               `json:"lot"`
		On      string               `json:"tested"`
		Lab     string               `json:"lab"`
		Report  string               `json:"report"`
		Results map[string][]float64 `json:"results"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	on, err := time.ParseInLocation("2006-01-02", in.On, time.Local)
	if err != nil || in.Lab == "" || len(in.Lab) > 100 || in.Report == "" || len(in.Report) > 60 {
		return fault.Invalid("", "Send tested as YYYY-MM-DD, lab and report.")
	}
	l, err := s.lotNumber(in.Lot)
	if err != nil {
		return unknown(err, "Lot", in.Lot)
	}
	props, err := s.svc.Properties("", true)
	if err != nil {
		return err
	}
	t := domain.Test{LotID: l.ID, On: on, Lab: in.Lab, Ref: in.Report}
	for _, p := range props {
		v, ok := in.Results[p.Code]
		if !ok {
			continue
		}
		if len(v) == 0 || slices.ContainsFunc(v, func(x float64) bool { return !(x >= 0 && x <= 1e9) }) {
			return fault.Invalid("", "The results of %s must be numbers from 0 up.", p.Code)
		}
		t.Results = append(t.Results, domain.Result{PropertyID: p.ID, Values: v})
	}
	if len(t.Results) != len(in.Results) {
		return fault.Invalid("", "The report names a property that is unknown or not in use.")
	}
	why, err := s.svc.AddTest(c.Actor(), t)
	if err != nil {
		return err
	}
	return c.JSON(201, map[string]any{"lot": l.Number(), "report": in.Report, "results": len(t.Results), "hold": why})
}
