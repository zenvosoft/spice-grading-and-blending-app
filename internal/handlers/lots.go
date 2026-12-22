package handlers

import (
	"fmt"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/domain"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/web"
)

var (
	lotStates = []web.Option{
		{Value: "open", Label: "To grade or release"}, {Value: "free", Label: "Free for use or sale"}, {Value: "hold", Label: "On hold"},
		{Value: "soon", Label: "Best before is near"}, {Value: "all", Label: "Also used-up lots"},
	}
	lotKinds    = []web.Option{{Value: domain.LotBought, Label: "Bought"}, {Value: domain.LotWorked, Label: "Cleaned or ground"}, {Value: domain.LotBlend, Label: "Blends"}}
	changeKinds = []web.Option{{Value: domain.Counted, Label: "Count"}, {Value: domain.Destroyed, Label: "Destroyed"}, {Value: domain.Returned, Label: "Back to the supplier"}}
)

type lotListPage struct {
	listPage[domain.LotRow]
	States, Kinds, Spices []web.Option
	Export                string
	Stock, Value          float64
}

func (s *server) lotRows(c *web.Ctx) ([]domain.LotRow, error) {
	return s.svc.Lots(domain.LotFilter{Q: c.Query("q"), State: c.Query("state"), Kind: c.Query("kind"), Spice: queryID(c, "spice")})
}

func (s *server) lotList(c *web.Ctx) error {
	rows, err := s.lotRows(c)
	if err != nil {
		return err
	}
	d := lotListPage{States: lotStates, Kinds: lotKinds, Export: exportLink(c, "/lots/export.csv")}
	if d.Spices, err = s.spiceOptions(); err != nil {
		return err
	}
	d.F = queryForm(c, "q", "state", "kind", "spice")
	for _, l := range rows {
		d.Stock, d.Value = d.Stock+l.Stock, d.Value+l.Stock*l.Price
	}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("lots", "Lots", d)
}

func (s *server) lotExport(c *web.Ctx) error {
	rows, err := s.lotRows(c)
	if err != nil {
		return err
	}
	var out [][]string
	for _, l := range rows {
		out = append(out, []string{
			l.Number(), l.Kind, l.Name(), l.Supplier.Code, l.Ref, l.Origin, l.Crop, web.FormatDate(l.On), web.FormatDate(l.BestBefore), l.Claim.Code, l.Grade.Code, l.Status(), l.Hold,
			fixed(l.Kg, 2), fixed(l.Stock, 2), fixed(l.Planned, 2), fixed(l.Price, 4),
		})
	}
	return c.CSV("lots.csv", []string{"lot", "kind", "name", "supplier", "supplier_lot", "origin", "crop", "day", "best_before", "bought_as", "grade", "status", "hold", "kg", "stock_kg", "planned_kg", "cost_per_kg"}, out)
}

func (s *server) lotPage(f *web.Form) (formPage, error) {
	p := formPage{F: f, Title: "Receive a lot", Action: "/lots/new", Back: "/lots", Label: "Book", Hint: "Without a best-before date, the shelf life of the spice counts from the day of arrival."}
	spices, err := s.spiceOptions()
	if err != nil {
		return p, err
	}
	grades, err := s.gradeOptions()
	if err != nil {
		return p, err
	}
	suppliers, err := s.svc.Suppliers("", true)
	p.Fields = append([]field{
		{Name: "spice_id", Label: "Spice", Kind: "choose", Options: spices, A: "required"},
		{Name: "supplier_id", Label: "Supplier", Kind: "choose", Options: pick(suppliers, func(x domain.Supplier) (int64, string) { return x.ID, x.Label() }), A: "required"},
		{Name: "ref", Label: "Lot number of the supplier", Kind: "text", A: "required", B: "maxlength=60"},
		{Name: "on", Label: "Arrived on", Kind: "date", A: "required"},
		number("kg", "Net weight, kg", "required"),
		{Name: "claim_id", Label: "Bought as grade", Kind: "choose", Options: grades},
	}, paperFields...)
	return p, err
}

// paperFields can be corrected after the lot was booked.
var paperFields = []field{
	number("price", "Price with freight, per kg"),
	{Name: "origin", Label: "Country of origin", Kind: "text", B: "maxlength=3"},
	{Name: "crop", Label: "Crop", Kind: "text", B: "maxlength=20"},
	{Name: "bags", Label: "Bags", Kind: "number", A: "min=0"},
	{Name: "best_before", Label: "Best before", Kind: "date"},
	{Name: "note", Label: "Note", Kind: "text", B: "maxlength=200"},
}

func readPapers(f *web.Form) domain.Lot {
	return domain.Lot{
		Price:      f.Float("price", "Price", 0, 1e6, false),
		Origin:     f.Text("origin", "Origin", 3, false),
		Crop:       f.Text("crop", "Crop", 20, false),
		Bags:       f.Int("bags", "Bags", 0, 1_000_000, false),
		BestBefore: f.Date("best_before", "Best before", false),
		Note:       f.Text("note", "Note", 200, false),
	}
}

func (s *server) lotNew(c *web.Ctx) error {
	return blank(c, s.lotPage, map[string]string{"spice_id": c.Query("spice"), "on": web.FormatDate(time.Now())})
}

func (s *server) lotCreate(c *web.Ctx) error {
	f := c.Form()
	in := readPapers(f)
	in.SpiceID = f.ID("spice_id", "Spice", true)
	in.SupplierID = f.ID("supplier_id", "Supplier", true)
	in.Ref = f.Text("ref", "Lot number of the supplier", 60, true)
	in.On = f.Date("on", "Arrived on", true)
	in.Kg = f.Float("kg", "Net weight", 0.01, 1e7, true)
	in.ClaimID = f.ID("claim_id", "Grade", false)
	return submit(c, f, s.lotPage, func() (string, string, error) {
		l, err := s.svc.Receive(c.Actor(), in)
		return fmt.Sprintf("/lots/%d", l.ID), "Lot " + l.Number() + " booked.", err
	})
}

func paperPage(id int64) builder {
	return func(f *web.Form) (formPage, error) {
		page := fmt.Sprintf("/lots/%d", id)
		return formPage{F: f, Title: "Correct the papers of a lot", Action: page + "/edit", Back: page, Label: "Save", Fields: paperFields}, nil
	}
}

func (s *server) lotEdit(c *web.Ctx) error {
	return edit(c, paperPage, func(id int64) (map[string]string, error) {
		x, err := s.svc.LotByID(id)
		return map[string]string{"price": web.FormatFloat(x.Price), "origin": x.Origin, "crop": x.Crop, "bags": whole(x.Bags), "best_before": web.FormatDate(x.BestBefore), "note": x.Note}, err
	})
}

func (s *server) lotUpdate(c *web.Ctx) error {
	return update(c, func(c *web.Ctx, id int64) error {
		f := c.Form()
		in := readPapers(f)
		return submit(c, f, paperPage(id), func() (string, string, error) {
			return fmt.Sprintf("/lots/%d", id), "Lot saved.", s.svc.EditLot(c.Actor(), id, in)
		})
	})
}

type lotData struct {
	domain.LotView
	Changing []web.Option
	Today    string
}

func (s *server) lotShow(c *web.Ctx, page string) error {
	return view(c, page, func(id int64) (lotData, error) {
		v, err := s.svc.LotByID(id)
		return lotData{v, changeKinds, web.FormatDate(time.Now())}, err
	}, func(d lotData) string { return d.Number() })
}

func (s *server) lotView(c *web.Ctx) error  { return s.lotShow(c, "lot") }
func (s *server) lotSheet(c *web.Ctx) error { return s.lotShow(c, "sheet") }

func (s *server) lotTest(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	props, err := s.svc.Properties("", true)
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.Test{LotID: id, On: f.Date("on", "Day of the test", true), Lab: f.Text("lab", "Laboratory", 100, true), Ref: f.Text("ref", "Report number", 60, true)}
	for _, p := range props {
		values, err := domain.ParseValues(f.Text("p"+web.IDString(p.ID), p.Name, 500, false))
		if err != nil {
			return err
		}
		if len(values) > 0 {
			in.Results = append(in.Results, domain.Result{PropertyID: p.ID, Values: values})
		}
	}
	if err := formFault(f); err != nil {
		return err
	}
	why, err := s.svc.AddTest(c.Actor(), in)
	if err != nil {
		return err
	}
	page := fmt.Sprintf("/lots/%d", id)
	if why != "" {
		return c.Redirect(page, "ok", "Results recorded. The lot was put on hold, see below.")
	}
	return c.Redirect(page, "ok", "Results recorded.")
}

func (s *server) lotGrade(c *web.Ctx) error {
	f := c.Form()
	grade, remark := f.ID("grade_id", "Grade", true), f.Text("remark", "Remark", 200, false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/lots/%d", "Grade recorded.", func(id int64) error { return s.svc.GradeLot(c.Actor(), id, grade, remark) })
}

func (s *server) lotRelease(c *web.Ctx) error {
	return act(c, "/lots/%d", "Blend released.", func(id int64) error { return s.svc.ReleaseLot(c.Actor(), id) })
}

func (s *server) lotHold(c *web.Ctx) error {
	return withReason(c, "/lots/%d", "Lot put on hold.", func(id int64, why string) error { return s.svc.HoldLot(c.Actor(), id, why) })
}

func (s *server) lotFree(c *web.Ctx) error {
	return withReason(c, "/lots/%d", "Hold lifted.", func(id int64, why string) error { return s.svc.FreeLot(c.Actor(), id, why) })
}

func (s *server) lotVoid(c *web.Ctx) error {
	return withReason(c, "/lots/%d", "Lot cancelled.", func(id int64, why string) error { return s.svc.VoidLot(c.Actor(), id, why) })
}

func (s *server) lotAdjust(c *web.Ctx) error {
	f := c.Form()
	kind, kg := f.Choice("kind", "What happened", changeKinds, true), f.Float("kg", "Weight", 0, 1e7, true)
	if err := formFault(f); err != nil {
		return err
	}
	return withReason(c, "/lots/%d", "Stock changed.", func(id int64, why string) error { return s.svc.AdjustLot(c.Actor(), id, kind, kg, why) })
}

func (s *server) lotDispatch(c *web.Ctx) error {
	f := c.Form()
	in := domain.Dispatch{
		On: f.Date("on", "Day", true), Customer: f.Text("customer", "Customer", 100, true), Document: f.Text("document", "Delivery note", 60, true), Kg: f.Float("kg", "Weight", 0.01, 1e7, true),
	}
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/lots/%d", "Dispatch recorded.", func(id int64) error {
		in.LotID = id
		return s.svc.AddDispatch(c.Actor(), in)
	})
}

func (s *server) dispatchCancel(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return withReason(c, "/lots/%d", "Dispatch cancelled.", func(id int64, why string) error { return s.svc.CancelDispatch(c.Actor(), id, line, why) })
}

func (s *server) resultList(c *web.Ctx) error {
	rows, err := s.svc.Tests(c.Query("q"), queryDate(c, "from"), dayAfter(queryDate(c, "to")))
	if err != nil {
		return err
	}
	d := listPage[domain.TestRow]{F: queryForm(c, "q", "from", "to")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("results", "Lab results", d)
}

func (s *server) resultWithdraw(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	reason := f.Text("reason", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	lot, err := s.svc.WithdrawTest(c.Actor(), id, reason)
	if err != nil {
		return err
	}
	return c.Redirect(fmt.Sprintf("/lots/%d", lot), "ok", "Report withdrawn.")
}

type importPage struct {
	F          *web.Form
	Properties []domain.Property
}

func (s *server) importShow(c *web.Ctx, f *web.Form) error {
	props, err := s.svc.Properties("", true)
	if err != nil {
		return err
	}
	if f.OK() {
		return c.Render("import", "Import lab results", importPage{f, props})
	}
	return c.RenderInvalid("import", "Import lab results", importPage{f, props})
}

func (s *server) resultImportForm(c *web.Ctx) error {
	return s.importShow(c, web.NewForm(map[string]string{"on": web.FormatDate(time.Now())}))
}

func (s *server) resultImport(c *web.Ctx) error {
	f := c.Form()
	on, lab := f.Date("on", "Day of the test", true), f.Text("lab", "Laboratory", 100, true)
	raw := []byte(f.Values.Get("data"))
	if f.Get("data") == "" {
		var err error
		if raw, err = c.Upload("file"); err != nil && !f.Absorb(err) {
			return err
		}
	}
	if f.OK() {
		tests, lines, err := s.svc.ImportResults(c.Actor(), raw, on, lab)
		if err == nil {
			return c.Redirect("/results", "ok", fmt.Sprintf("Lines read: %d. Reports booked: %d.", lines, tests))
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return s.importShow(c, f)
}

type jobListPage struct {
	listPage[domain.JobRow]
	Methods []web.Option
}

func (s *server) jobList(c *web.Ctx) error {
	rows, err := s.svc.Jobs(c.Query("q"), c.Query("method"), queryDate(c, "from"), dayAfter(queryDate(c, "to")))
	if err != nil {
		return err
	}
	cfg, err := s.svc.Config()
	if err != nil {
		return err
	}
	d := jobListPage{Methods: options(cfg.MethodList())}
	d.F = queryForm(c, "q", "method", "from", "to")
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("jobs", "Cleaning and grinding", d)
}

func (s *server) jobView(c *web.Ctx) error {
	return view(c, "job", s.svc.JobByID, func(v domain.JobView) string { return v.Number() })
}

func (s *server) jobPage(f *web.Form) (formPage, error) {
	p := formPage{F: f, Title: "Record a job", Action: "/jobs/new", Back: "/jobs", Label: "Book",
		Hint: "Every product becomes a new lot, which needs its own test and grade. Cost of the new lots = (kg taken × cost per kg + cost of the job) ÷ kg of the products."}
	cfg, err := s.svc.Config()
	if err != nil {
		return p, err
	}
	lots, err := s.svc.Lots(domain.LotFilter{})
	if err != nil {
		return p, err
	}
	var free []domain.LotRow
	for _, l := range lots {
		if !l.Blend() && l.Hold == "" && l.Free() > 0 {
			free = append(free, l)
		}
	}
	spices, err := s.spiceOptions()
	p.Fields = []field{
		{Name: "method", Label: "Job", Kind: "choose", Options: options(cfg.MethodList()), A: "required"},
		{Name: "lot_id", Label: "Lot", Kind: "choose", Options: pick(free, func(l domain.LotRow) (int64, string) {
			return l.ID, fmt.Sprintf("%s %s, %g kg free", l.Number(), l.Name(), l.Free())
		}), A: "required"},
		{Name: "on", Label: "Day", Kind: "date", A: "required"},
		number("kg", "Taken, kg", "required"),
		{Name: "spice_id", Label: "Becomes (empty = the same spice)", Kind: "choose", Options: spices},
		number("cost", "Cost of the job"),
		{Kind: "head", Label: "Products and waste"},
	}
	for i := 1; i <= 3; i++ {
		n := whole(i)
		p.Fields = append(p.Fields, number("kg"+n, "Product "+n+", kg"), field{Name: "note" + n, Label: "Size or remark " + n, Kind: "text", B: "maxlength=60"})
	}
	p.Fields = append(p.Fields, number("waste", "Waste, kg"), field{Name: "remark", Label: "Remark", Kind: "text", B: "maxlength=200"})
	return p, err
}

func (s *server) jobNew(c *web.Ctx) error {
	return blank(c, s.jobPage, map[string]string{"lot_id": c.Query("lot"), "on": web.FormatDate(time.Now())})
}

func (s *server) jobCreate(c *web.Ctx) error {
	cfg, err := s.svc.Config()
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.Job{
		Method: f.Choice("method", "Job", options(cfg.MethodList()), true),
		LotID:  f.ID("lot_id", "Lot", true),
		On:     f.Date("on", "Day", true),
		Kg:     f.Float("kg", "Taken", 0.01, 1e7, true),
		Waste:  f.Float("waste", "Waste", 0, 1e7, false),
		Cost:   f.Float("cost", "Cost", 0, 1e9, false),
		Remark: f.Text("remark", "Remark", 200, false),
	}
	spice := f.ID("spice_id", "Spice", false)
	var out []domain.Fraction
	for i := 1; i <= 3; i++ {
		n := whole(i)
		out = append(out, domain.Fraction{Kg: f.Float("kg"+n, "Product "+n, 0, 1e7, false), Note: f.Text("note"+n, "Remark "+n, 60, false)})
	}
	return submit(c, f, s.jobPage, func() (string, string, error) {
		id, err := s.svc.AddJob(c.Actor(), in, spice, out)
		return fmt.Sprintf("/jobs/%d", id), "Job booked.", err
	})
}

func (s *server) jobCancel(c *web.Ctx) error {
	return withReason(c, "/jobs/%d", "Job cancelled.", func(id int64, why string) error { return s.svc.CancelJob(c.Actor(), id, why) })
}
