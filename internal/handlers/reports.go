package handlers

import (
	"slices"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/web"
)

var reportKinds = []web.Option{
	{Value: "stock", Label: "Stock by grade"}, {Value: "suppliers", Label: "Bought grade and given grade"}, {Value: "batches", Label: "Blend batches"},
	{Value: "accuracy", Label: "Forecast and test of blends"}, {Value: "jobs", Label: "Yield of cleaning and grinding"},
}

// sheet is a report as text, the same on the page and in the file.
type sheet struct {
	Head  []string
	Left  int // columns with text, the others hold numbers
	Rows  [][]string
	Total []string
	Hint  string
}

// reportSheet works out one report. The limit to is exclusive.
func (s *server) reportSheet(kind string, from, to time.Time) (sheet, error) {
	r, err := s.svc.Report(from, to)
	if err != nil {
		return sheet{}, err
	}
	switch kind {
	case "suppliers":
		x := sheet{Head: []string{"Supplier", "Spice", "Lots", "Kg", "As bought or better, kg", "Below, kg", "Not tested, kg", "As bought %"}, Left: 2,
			Hint: "Lots with a bought grade that arrived in the period. The best grade that the results allow is compared with the bought one. As bought % = as bought or better ÷ (as bought or better + below) × 100."}
		for _, v := range r.Suppliers {
			x.Rows = append(x.Rows, []string{v.Supplier.Label(), v.Spice.Label(), whole(v.Lots), fixed(v.Kg, 2), fixed(v.Good, 2), fixed(v.Below, 2), fixed(v.Not, 2), fixed(v.Share(), 1)})
		}
		return x, nil
	case "batches":
		x := sheet{Head: []string{"Batch", "Recipe", "Mixer", "Lot", "Status", "Weighed, kg", "Out, kg", "Loss %", "Material cost", "Cost per kg"}, Left: 5,
			Hint: "Batches mixed in the period. Cost per kg = material cost ÷ kg out."}
		var in, out, cost float64
		for _, v := range r.Batches {
			loss := (v.InKg() - v.Out.Kg) / max(v.InKg(), 0.01) * 100
			x.Rows = append(x.Rows, []string{v.Number(), v.Recipe.Label(), v.Mixer, v.Out.Number(), v.Out.Status(), fixed(v.InKg(), 2), fixed(v.Out.Kg, 2), fixed(loss, 2), fixed(v.Cost(), 2), fixed(v.Out.Price, 4)})
			in, out, cost = in+v.InKg(), out+v.Out.Kg, cost+v.Cost()
		}
		x.Total = []string{"Total", "", "", "", "", fixed(in, 2), fixed(out, 2), fixed((in-out)/max(in, 0.01)*100, 2), fixed(cost, 2), fixed(cost/max(out, 0.01), 4)}
		return x, nil
	case "accuracy":
		x := sheet{Head: []string{"Lot", "Recipe", "Property", "Unit", "Limit", "Forecast", "Test", "Difference"}, Left: 5,
			Hint: "Blends made in the period. A difference that always has the same sign points to a loss during mixing or to an error of a test method."}
		for _, v := range r.Accuracy {
			x.Rows = append(x.Rows, []string{v.Lot.Number(), v.Lot.Recipe.Label(), v.Property.Name, v.Property.Unit, v.Limit.Text(), fixed(v.Plan.Value, 3), fixed(v.Value, 3), fixed(v.Diff(), 2)})
		}
		return x, nil
	case "jobs":
		x := sheet{Head: []string{"Job", "Kind", "Lot", "Spice", "Taken, kg", "Products, kg", "Waste, kg", "Missing, kg", "Yield %"}, Left: 4, Hint: "Yield = products ÷ taken × 100."}
		var sum [4]float64
		for _, v := range r.Jobs {
			x.Rows = append(x.Rows, []string{v.Number(), v.Method, v.Lot.Number(), v.Lot.Name(), fixed(v.Kg, 2), fixed(v.OutKg(), 2), fixed(v.Waste, 2), fixed(v.Missing(), 2), fixed(v.Yield(), 1)})
			for i, n := range []float64{v.Kg, v.OutKg(), v.Waste, v.Missing()} {
				sum[i] += n
			}
		}
		x.Total = []string{"Total", "", "", "", fixed(sum[0], 2), fixed(sum[1], 2), fixed(sum[2], 2), fixed(sum[3], 2), fixed(sum[1]/max(sum[0], 0.01)*100, 1)}
		return x, nil
	}
	x := sheet{Head: []string{"Spice or blend", "Status", "Lots", "Stock, kg", "Planned, kg", "Value"}, Left: 2, Hint: "Stock of this moment, whatever the period. Planned = in batches that are not weighed yet. Value = kg × cost per kg."}
	var kg, planned, value float64
	for _, v := range r.Stock {
		x.Rows = append(x.Rows, []string{v.Name, v.Grade, whole(v.Lots), fixed(v.Kg, 2), fixed(v.Planned, 2), fixed(v.Value, 2)})
		kg, planned, value = kg+v.Kg, planned+v.Planned, value+v.Value
	}
	x.Total = []string{"Total", "", "", fixed(kg, 2), fixed(planned, 2), fixed(value, 2)}
	return x, nil
}

type reportPage struct {
	sheet
	F      *web.Form
	Kinds  []web.Option
	Export string
}

func reportKind(c *web.Ctx) string {
	kind := c.Query("kind")
	if !slices.ContainsFunc(reportKinds, func(o web.Option) bool { return o.Value == kind }) {
		return "stock"
	}
	return kind
}

func (s *server) report(c *web.Ctx) error {
	from, to := period(c)
	kind := reportKind(c)
	x, err := s.reportSheet(kind, from, dayAfter(to))
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"kind": kind, "from": web.FormatDate(from), "to": web.FormatDate(to)})
	return c.Render("reports", "Reports", reportPage{x, f, reportKinds, exportLink(c, "/reports/export.csv")})
}

func (s *server) reportExport(c *web.Ctx) error {
	from, to := period(c)
	kind := reportKind(c)
	x, err := s.reportSheet(kind, from, dayAfter(to))
	if err != nil {
		return err
	}
	return c.CSV(kind+"-report.csv", x.Head, x.Rows)
}
