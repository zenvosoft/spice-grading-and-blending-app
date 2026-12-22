// Package handlers connects the web pages and the API to the domain.
package handlers

import (
	"fmt"

	"zenvosoft.com/spice-grading-and-blending-app/internal/domain"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/auth"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/web"
)

type server struct {
	svc *domain.Service
}

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	s := &server{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, s.dashboard)
	app.Page("GET /trace", auth.Viewer, s.trace)
	app.Page("GET /trace/export.csv", auth.Viewer, s.traceExport)
	app.Page("POST /trace/hold", auth.Supervisor, s.traceHold)

	app.Page("GET /lots", auth.Viewer, s.lotList)
	app.Page("GET /lots/export.csv", auth.Viewer, s.lotExport)
	app.Page("GET /lots/new", auth.Operator, s.lotNew)
	app.Page("POST /lots/new", auth.Operator, s.lotCreate)
	app.Page("GET /lots/{id}", auth.Viewer, s.lotView)
	app.Page("GET /lots/{id}/edit", auth.Operator, s.lotEdit)
	app.Page("POST /lots/{id}/edit", auth.Operator, s.lotUpdate)
	app.Page("GET /lots/{id}/sheet", auth.Viewer, s.lotSheet)
	app.Page("POST /lots/{id}/tests", auth.Operator, s.lotTest)
	app.Page("POST /lots/{id}/grade", auth.Operator, s.lotGrade)
	app.Page("POST /lots/{id}/release", auth.Supervisor, s.lotRelease)
	app.Page("POST /lots/{id}/hold", auth.Operator, s.lotHold)
	app.Page("POST /lots/{id}/free", auth.Supervisor, s.lotFree)
	app.Page("POST /lots/{id}/adjust", auth.Supervisor, s.lotAdjust)
	app.Page("POST /lots/{id}/dispatch", auth.Operator, s.lotDispatch)
	app.Page("POST /lots/{id}/dispatch/{line}/cancel", auth.Supervisor, s.dispatchCancel)
	app.Page("POST /lots/{id}/void", auth.Supervisor, s.lotVoid)

	app.Page("GET /results", auth.Viewer, s.resultList)
	app.Page("GET /results/import", auth.Operator, s.resultImportForm)
	app.Page("POST /results/import", auth.Operator, s.resultImport)
	app.Page("POST /results/{id}/withdraw", auth.Supervisor, s.resultWithdraw)

	app.Page("GET /jobs", auth.Viewer, s.jobList)
	app.Page("GET /jobs/new", auth.Operator, s.jobNew)
	app.Page("POST /jobs/new", auth.Operator, s.jobCreate)
	app.Page("GET /jobs/{id}", auth.Viewer, s.jobView)
	app.Page("POST /jobs/{id}/cancel", auth.Supervisor, s.jobCancel)

	app.Page("GET /recipes", auth.Viewer, s.recipeList)
	app.Page("GET /recipes/new", auth.Supervisor, s.recipeNew)
	app.Page("POST /recipes/new", auth.Supervisor, s.recipeCreate)
	app.Page("GET /recipes/{id}", auth.Viewer, s.recipeView)
	app.Page("GET /recipes/{id}/edit", auth.Supervisor, s.recipeEdit)
	app.Page("POST /recipes/{id}/edit", auth.Supervisor, s.recipeUpdate)
	app.Page("POST /recipes/{id}/components", auth.Supervisor, s.componentSet)
	app.Page("POST /recipes/{id}/components/{line}/remove", auth.Supervisor, s.componentDrop)
	app.Page("POST /recipes/{id}/limits", auth.Supervisor, s.recipeLimitSet)
	app.Page("POST /recipes/{id}/limits/{line}/remove", auth.Supervisor, s.recipeLimitDrop)
	app.Page("POST /recipes/{id}/approve", auth.Supervisor, s.recipeApprove)
	app.Page("POST /recipes/{id}/version", auth.Supervisor, s.recipeVersion)
	app.Page("POST /recipes/{id}/retire", auth.Supervisor, s.recipeRetire)

	app.Page("GET /batches", auth.Viewer, s.batchList)
	app.Page("GET /batches/new", auth.Operator, s.batchNew)
	app.Page("POST /batches/new", auth.Operator, s.batchCreate)
	app.Page("GET /batches/{id}", auth.Viewer, s.batchView)
	app.Page("GET /batches/{id}/edit", auth.Operator, s.batchEdit)
	app.Page("POST /batches/{id}/edit", auth.Operator, s.batchUpdate)
	app.Page("GET /batches/{id}/sheet", auth.Viewer, s.batchSheet)
	app.Page("POST /batches/{id}/plan", auth.Operator, s.batchPlan)
	app.Page("POST /batches/{id}/lines", auth.Operator, s.lineAdd)
	app.Page("POST /batches/{id}/lines/{line}/remove", auth.Operator, s.lineDrop)
	app.Page("POST /batches/{id}/start", auth.Operator, s.batchStart)
	app.Page("POST /batches/{id}/replan", auth.Operator, s.batchReplan)
	app.Page("POST /batches/{id}/lines/{line}/weigh", auth.Operator, s.lineWeigh)
	app.Page("POST /batches/{id}/lines/{line}/undo", auth.Operator, s.lineUndo)
	app.Page("POST /batches/{id}/mix", auth.Operator, s.batchMix)
	app.Page("POST /batches/{id}/cancel", auth.Operator, s.batchCancel)

	app.Page("GET /spices", auth.Viewer, s.spiceList)
	app.Page("GET /spices/new", auth.Supervisor, s.spiceNew)
	app.Page("POST /spices/new", auth.Supervisor, s.spiceCreate)
	app.Page("GET /spices/{id}", auth.Viewer, s.spiceView)
	app.Page("GET /spices/{id}/edit", auth.Supervisor, s.spiceEdit)
	app.Page("POST /spices/{id}/edit", auth.Supervisor, s.spiceUpdate)
	app.Page("GET /spices/{id}/grades/new", auth.Supervisor, s.gradeNew)
	app.Page("POST /spices/{id}/grades/new", auth.Supervisor, s.gradeCreate)
	app.Page("GET /grades/{id}", auth.Viewer, s.gradeView)
	app.Page("GET /grades/{id}/edit", auth.Supervisor, s.gradeEdit)
	app.Page("POST /grades/{id}/edit", auth.Supervisor, s.gradeUpdate)
	app.Page("POST /grades/{id}/limits", auth.Supervisor, s.gradeLimitSet)
	app.Page("POST /grades/{id}/limits/{line}/remove", auth.Supervisor, s.gradeLimitDrop)
	app.Page("GET /properties", auth.Viewer, s.propertyList)
	app.Page("GET /properties/new", auth.Supervisor, s.propertyNew)
	app.Page("POST /properties/new", auth.Supervisor, s.propertyCreate)
	app.Page("GET /properties/{id}/edit", auth.Supervisor, s.propertyEdit)
	app.Page("POST /properties/{id}/edit", auth.Supervisor, s.propertyUpdate)
	app.Page("GET /suppliers", auth.Viewer, s.supplierList)
	app.Page("GET /suppliers/new", auth.Supervisor, s.supplierNew)
	app.Page("POST /suppliers/new", auth.Supervisor, s.supplierCreate)
	app.Page("GET /suppliers/{id}", auth.Viewer, s.supplierView)
	app.Page("GET /suppliers/{id}/edit", auth.Supervisor, s.supplierEdit)
	app.Page("POST /suppliers/{id}/edit", auth.Supervisor, s.supplierUpdate)

	app.Page("GET /reports", auth.Viewer, s.report)
	app.Page("GET /reports/export.csv", auth.Viewer, s.reportExport)
	app.Page("GET /settings", auth.Supervisor, s.settingsForm)
	app.Page("POST /settings", auth.Supervisor, s.settingsSave)

	app.API("GET /api/v1/lots/{number}", auth.Viewer, s.apiLot)
	app.API("GET /api/v1/batches/{number}", auth.Viewer, s.apiBatch)
	app.API("POST /api/v1/weighings", auth.Operator, s.apiWeigh)
	app.API("POST /api/v1/results", auth.Operator, s.apiResults)
}

func (s *server) dashboard(c *web.Ctx) error {
	b, err := s.svc.Dashboard()
	if err != nil {
		return err
	}
	return c.Render("dashboard", "Dashboard", b)
}

func (s *server) trace(c *web.Ctx) error {
	t, err := s.svc.TraceCode(c.Query("q"))
	if err != nil {
		return err
	}
	return c.Render("trace", "Trace", t)
}

func (s *server) traceExport(c *web.Ctx) error {
	t, err := s.svc.TraceCode(c.Query("q"))
	if err != nil {
		return err
	}
	var out [][]string
	for _, l := range t.Sources {
		out = append(out, []string{"source", l.Number(), l.Name(), l.Supplier.Name, l.Ref, web.FormatDate(l.On), fixed(l.Kg, 2)})
	}
	for _, l := range t.After {
		out = append(out, []string{"stock", l.Number(), l.Name(), "", l.Ref, web.FormatDate(l.On), fixed(l.Stock, 2)})
	}
	for _, d := range t.Dispatches {
		out = append(out, []string{"dispatch", d.Lot.Number(), d.Lot.Name(), d.Customer, d.Document, web.FormatDate(d.On), fixed(d.Kg, 2)})
	}
	return c.CSV("trace.csv", []string{"kind", "lot", "name", "partner", "reference", "day", "kg"}, out)
}

func (s *server) traceHold(c *web.Ctx) error {
	f := c.Form()
	q, reason := f.Text("q", "Number", 60, true), f.Text("reason", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	n, err := s.svc.HoldTrace(c.Actor(), q, reason)
	if err != nil {
		return err
	}
	return c.Redirect("/lots?state=hold", "ok", fmt.Sprintf("Lots put on hold: %d.", n))
}

func settingsPage(f *web.Form) (formPage, error) {
	return formPage{F: f, Title: "Settings", Action: "/settings", Back: "/dashboard", Label: "Save", Fields: []field{
		{Name: "company", Label: "Company", Kind: "text", B: "maxlength=100"},
		{Name: "mixers", Label: "Mixers, separated with commas", Kind: "text", A: "required", B: "maxlength=200"},
		{Name: "methods", Label: "Kinds of jobs, separated with commas", Kind: "text", A: "required", B: "maxlength=200"},
		number("loss", "Loss without a remark, %", "required"),
		{Name: "samples", Label: "Samples for the mixing test", Kind: "number", A: "required", B: "min=2", C: "max=50"},
		number("margin", "Margin of the cheapest mix to every limit, %", "required"),
		{Name: "warn", Label: "Warn before best before, days", Kind: "number", A: "required", B: "min=0"},
	}}, nil
}

func (s *server) settingsForm(c *web.Ctx) error {
	x, err := s.svc.Config()
	if err != nil {
		return err
	}
	return blank(c, settingsPage, map[string]string{
		"company": x.Company, "mixers": x.Mixers, "methods": x.Methods, "loss": web.FormatFloat(x.Loss), "samples": whole(x.Samples), "margin": web.FormatFloat(x.Margin), "warn": whole(x.Warn),
	})
}

func (s *server) settingsSave(c *web.Ctx) error {
	f := c.Form()
	in := domain.Settings{
		Company: f.Text("company", "Company", 100, false),
		Mixers:  f.Text("mixers", "Mixers", 200, true),
		Methods: f.Text("methods", "Kinds of jobs", 200, true),
		Loss:    f.Float("loss", "Loss", 0, 50, true),
		Samples: f.Int("samples", "Samples", 2, 50, true),
		Margin:  f.Float("margin", "Margin", 0, 20, true),
		Warn:    f.Int("warn", "Warning", 0, 1000, true),
	}
	return submit(c, f, settingsPage, func() (string, string, error) {
		return "/settings", "Settings saved.", s.svc.SaveConfig(c.Actor(), in)
	})
}
