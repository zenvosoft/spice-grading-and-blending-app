package handlers

import (
	"fmt"

	"zenvosoft.com/spice-grading-and-blending-app/internal/domain"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/web"
)

type listPage[T any] struct {
	F     *web.Form
	Rows  []T
	Pager web.Pager
}

// builder makes a form page of filled values.
type builder func(*web.Form) (formPage, error)

// target returns the action and the title of an add (id 0) or edit page.
func target(base, noun string, id int64) (action, title string) {
	if id == 0 {
		return base + "/new", "Add " + noun
	}
	return fmt.Sprintf("%s/%d/edit", base, id), "Edit " + noun
}

// blank shows an add page with start values.
func blank(c *web.Ctx, page builder, values map[string]string) error {
	p, err := page(web.NewForm(values))
	if err != nil {
		return err
	}
	return p.show(c)
}

// edit shows the edit page of the record in the address.
func edit(c *web.Ctx, page func(id int64) builder, read func(id int64) (map[string]string, error)) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	values, err := read(id)
	if err != nil {
		return err
	}
	return blank(c, page(id), values)
}

// update runs a save function for the record in the address.
func update(c *web.Ctx, save func(*web.Ctx, int64) error) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return save(c, id)
}

// view shows the page of the record in the address.
func view[T any](c *web.Ctx, page string, read func(int64) (T, error), title func(T) string) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := read(id)
	if err != nil {
		return err
	}
	return c.Render(page, title(v), v)
}

func pick[T any](rows []T, option func(T) (int64, string)) []web.Option {
	out := make([]web.Option, 0, len(rows))
	for _, r := range rows {
		id, label := option(r)
		out = append(out, web.Option{Value: web.IDString(id), Label: label})
	}
	return out
}

func (s *server) spiceOptions() ([]web.Option, error) {
	rows, err := s.svc.Spices("", true)
	return pick(rows, func(x domain.SpiceRow) (int64, string) { return x.ID, x.Label() }), err
}

func (s *server) propertyOptions() ([]web.Option, error) {
	rows, err := s.svc.Properties("", true)
	return pick(rows, func(x domain.Property) (int64, string) { return x.ID, x.Label() + ", " + x.Unit }), err
}

// gradeOptions lists the grades of all spices in use.
func (s *server) gradeOptions() ([]web.Option, error) {
	rows, err := s.svc.Spices("", true)
	var out []web.Option
	for _, x := range rows {
		for _, g := range x.Grades {
			if g.Active {
				out = append(out, web.Option{Value: web.IDString(g.ID), Label: x.Name + ": " + g.Code + " " + g.Name})
			}
		}
	}
	return out, err
}

func (s *server) spiceList(c *web.Ctx) error {
	rows, err := s.svc.Spices(c.Query("q"), false)
	if err != nil {
		return err
	}
	d := listPage[domain.SpiceRow]{F: queryForm(c, "q")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("spices", "Spices and grades", d)
}

func (s *server) spiceView(c *web.Ctx) error {
	return view(c, "spice", s.svc.SpiceByID, func(v domain.SpiceView) string { return v.Label() })
}

func spicePage(id int64) builder {
	return func(f *web.Form) (formPage, error) {
		action, title := target("/spices", "spice", id)
		return formPage{F: f, Title: title, Action: action, Back: "/spices", Label: "Save",
			Hint: "One record for each form, for example whole and ground turmeric. Salt, carriers and other ingredients are used without a grade.",
			Fields: []field{
				{Name: "code", Label: "Code", Kind: "text", A: "required", B: "maxlength=20"},
				{Name: "name", Label: "Name with form", Kind: "text", A: "required", B: "maxlength=80"},
				{Name: "latin", Label: "Botanical name", Kind: "text", B: "maxlength=80"},
				{Name: "allergen", Label: "Allergens, separated with commas", Kind: "text", B: "maxlength=100"},
				{Name: "shelf", Label: "Shelf life, months", Kind: "number", A: "min=0"},
				{Name: "graded", Label: "Lots need a grade", Kind: "check"},
				{Name: "active", Label: "In use", Kind: "check"},
			}}, nil
	}
}

func (s *server) spiceNew(c *web.Ctx) error {
	return blank(c, spicePage(0), map[string]string{"active": "on", "graded": "on", "shelf": "24"})
}

func (s *server) spiceEdit(c *web.Ctx) error {
	return edit(c, spicePage, func(id int64) (map[string]string, error) {
		x, err := s.svc.SpiceByID(id)
		return map[string]string{"code": x.Code, "name": x.Name, "latin": x.Latin, "allergen": x.Allergen, "shelf": whole(x.Shelf), "graded": web.Checked(x.Graded), "active": web.Checked(x.Active)}, err
	})
}

func (s *server) spiceSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Spice{
		Code:     f.Text("code", "Code", 20, true),
		Name:     f.Text("name", "Name", 80, true),
		Latin:    f.Text("latin", "Botanical name", 80, false),
		Allergen: f.Text("allergen", "Allergens", 100, false),
		Shelf:    f.Int("shelf", "Shelf life", 0, 120, false),
		Graded:   f.Bool("graded"),
		Active:   f.Bool("active"),
	}
	return submit(c, f, spicePage(id), func() (string, string, error) {
		id, err := s.svc.SaveSpice(c.Actor(), id, in)
		return fmt.Sprintf("/spices/%d", id), in.Name + " saved.", err
	})
}

func (s *server) spiceCreate(c *web.Ctx) error { return s.spiceSave(c, 0) }
func (s *server) spiceUpdate(c *web.Ctx) error { return update(c, s.spiceSave) }

type gradePage struct {
	domain.GradeView
	Offer []web.Option
}

func (s *server) gradeView(c *web.Ctx) error {
	return view(c, "grade", func(id int64) (gradePage, error) {
		v, err := s.svc.GradeByID(id)
		if err != nil {
			return gradePage{}, err
		}
		offer, err := s.propertyOptions()
		return gradePage{v, offer}, err
	}, func(p gradePage) string { return p.Spice.Name + " " + p.Code })
}

// gradeForm builds the page of a grade. back is the page of its spice.
func gradeForm(action, title, back string) builder {
	return func(f *web.Form) (formPage, error) {
		return formPage{F: f, Title: title, Action: action, Back: back, Label: "Save",
			Hint: "Rank 1 is the best grade. The limits are entered on the page of the grade.",
			Fields: []field{
				{Name: "code", Label: "Code", Kind: "text", A: "required", B: "maxlength=20"},
				{Name: "name", Label: "Name", Kind: "text", A: "required", B: "maxlength=60"},
				{Name: "rank", Label: "Rank", Kind: "number", A: "required", B: "min=1"},
				{Name: "source", Label: "Standard or contract", Kind: "text", B: "maxlength=100"},
				{Name: "active", Label: "In use", Kind: "check"},
			}}, nil
	}
}

func readGrade(f *web.Form) domain.Grade {
	return domain.Grade{
		Code:   f.Text("code", "Code", 20, true),
		Name:   f.Text("name", "Name", 60, true),
		Rank:   f.Int("rank", "Rank", 1, 99, true),
		Source: f.Text("source", "Standard or contract", 100, false),
		Active: f.Bool("active"),
	}
}

func (s *server) gradeNew(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.SpiceByID(id)
	if err != nil {
		return err
	}
	page := fmt.Sprintf("/spices/%d", id)
	return blank(c, gradeForm(page+"/grades/new", "Add grade of "+x.Name, page), map[string]string{"active": "on", "rank": whole(len(x.Grades) + 1)})
}

func (s *server) gradeCreate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := readGrade(f)
	in.SpiceID = id
	page := fmt.Sprintf("/spices/%d", id)
	return submit(c, f, gradeForm(page+"/grades/new", "Add grade", page), func() (string, string, error) {
		id, err := s.svc.SaveGrade(c.Actor(), 0, in)
		return fmt.Sprintf("/grades/%d", id), "Grade saved. Now enter its limits.", err
	})
}

func gradeEditForm(id int64) builder {
	page := fmt.Sprintf("/grades/%d", id)
	return gradeForm(page+"/edit", "Edit grade", page)
}

func (s *server) gradeEdit(c *web.Ctx) error {
	return edit(c, gradeEditForm, func(id int64) (map[string]string, error) {
		x, err := s.svc.GradeByID(id)
		return map[string]string{"code": x.Code, "name": x.Name, "rank": whole(x.Rank), "source": x.Source, "active": web.Checked(x.Active)}, err
	})
}

func (s *server) gradeUpdate(c *web.Ctx) error {
	return update(c, func(c *web.Ctx, id int64) error {
		f := c.Form()
		in := readGrade(f)
		return submit(c, f, gradeEditForm(id), func() (string, string, error) {
			_, err := s.svc.SaveGrade(c.Actor(), id, in)
			return fmt.Sprintf("/grades/%d", id), "Grade saved.", err
		})
	})
}

// readLimit reads a limit. An empty bound stays open.
func readLimit(c *web.Ctx) (domain.Limit, error) {
	f := c.Form()
	bound := func(name, label string) *float64 {
		if f.Get(name) == "" {
			return nil
		}
		v := f.Float(name, label, 0, 1e9, true)
		return &v
	}
	l := domain.Limit{PropertyID: f.ID("property_id", "Property", true), Min: bound("min", "Lowest value"), Max: bound("max", "Highest value")}
	return l, formFault(f)
}

func (s *server) gradeLimitSet(c *web.Ctx) error {
	l, err := readLimit(c)
	if err != nil {
		return err
	}
	return act(c, "/grades/%d", "Limit saved.", func(id int64) error { return s.svc.SetGradeLimit(c.Actor(), id, l) })
}

func (s *server) gradeLimitDrop(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/grades/%d", "Limit removed.", func(id int64) error { return s.svc.DropGradeLimit(c.Actor(), id, line) })
}

func (s *server) propertyList(c *web.Ctx) error {
	rows, err := s.svc.Properties(c.Query("q"), false)
	if err != nil {
		return err
	}
	d := listPage[domain.Property]{F: queryForm(c, "q")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("properties", "Test properties", d)
}

func propertyPage(id int64) builder {
	return func(f *web.Form) (formPage, error) {
		action, title := target("/properties", "test property", id)
		return formPage{F: f, Title: title, Action: action, Back: "/properties", Label: "Save",
			Hint: "Use a property only if its value in a blend is the average of its parts by weight. This holds for moisture, ash, oil, piperine or colour value, not for bulk density.",
			Fields: []field{
				{Name: "code", Label: "Code", Kind: "text", A: "required", B: "maxlength=20"},
				{Name: "name", Label: "Name", Kind: "text", A: "required", B: "maxlength=60"},
				{Name: "unit", Label: "Unit", Kind: "text", A: "required", B: "maxlength=20"},
				{Name: "method", Label: "Test method", Kind: "text", B: "maxlength=80"},
				{Name: "moisture", Label: "This is the moisture in %", Kind: "check"},
				{Name: "dry", Label: "Results are given on dry basis", Kind: "check"},
				{Name: "active", Label: "In use", Kind: "check"},
			}}, nil
	}
}

func (s *server) propertyNew(c *web.Ctx) error {
	return blank(c, propertyPage(0), map[string]string{"active": "on", "unit": "%"})
}

func (s *server) propertyEdit(c *web.Ctx) error {
	return edit(c, propertyPage, func(id int64) (map[string]string, error) {
		x, err := s.svc.PropertyByID(id)
		return map[string]string{"code": x.Code, "name": x.Name, "unit": x.Unit, "method": x.Method, "moisture": web.Checked(x.Moisture), "dry": web.Checked(x.Dry), "active": web.Checked(x.Active)}, err
	})
}

func (s *server) propertySave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Property{
		Code:     f.Text("code", "Code", 20, true),
		Name:     f.Text("name", "Name", 60, true),
		Unit:     f.Text("unit", "Unit", 20, true),
		Method:   f.Text("method", "Test method", 80, false),
		Moisture: f.Bool("moisture"),
		Dry:      f.Bool("dry"),
		Active:   f.Bool("active"),
	}
	return submit(c, f, propertyPage(id), func() (string, string, error) {
		_, err := s.svc.SaveProperty(c.Actor(), id, in)
		return "/properties", in.Name + " saved.", err
	})
}

func (s *server) propertyCreate(c *web.Ctx) error { return s.propertySave(c, 0) }
func (s *server) propertyUpdate(c *web.Ctx) error { return update(c, s.propertySave) }

func (s *server) supplierList(c *web.Ctx) error {
	rows, err := s.svc.Suppliers(c.Query("q"), false)
	if err != nil {
		return err
	}
	d := listPage[domain.Supplier]{F: queryForm(c, "q")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("suppliers", "Suppliers", d)
}

func (s *server) supplierView(c *web.Ctx) error {
	return view(c, "supplier", s.svc.SupplierByID, func(v domain.SupplierView) string { return v.Label() })
}

func supplierPage(id int64) builder {
	return func(f *web.Form) (formPage, error) {
		action, title := target("/suppliers", "supplier", id)
		return formPage{F: f, Title: title, Action: action, Back: "/suppliers", Label: "Save", Fields: []field{
			{Name: "code", Label: "Code", Kind: "text", A: "required", B: "maxlength=20"},
			{Name: "name", Label: "Name", Kind: "text", A: "required", B: "maxlength=100"},
			{Name: "country", Label: "Country code", Kind: "text", B: "maxlength=3"},
			{Name: "phone", Label: "Phone or e-mail", Kind: "text", B: "maxlength=80"},
			{Name: "active", Label: "In use", Kind: "check"},
		}}, nil
	}
}

func (s *server) supplierNew(c *web.Ctx) error {
	return blank(c, supplierPage(0), map[string]string{"active": "on"})
}

func (s *server) supplierEdit(c *web.Ctx) error {
	return edit(c, supplierPage, func(id int64) (map[string]string, error) {
		x, err := s.svc.SupplierByID(id)
		return map[string]string{"code": x.Code, "name": x.Name, "country": x.Country, "phone": x.Phone, "active": web.Checked(x.Active)}, err
	})
}

func (s *server) supplierSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Supplier{
		Code:    f.Text("code", "Code", 20, true),
		Name:    f.Text("name", "Name", 100, true),
		Country: f.Text("country", "Country", 3, false),
		Phone:   f.Text("phone", "Phone or e-mail", 80, false),
		Active:  f.Bool("active"),
	}
	return submit(c, f, supplierPage(id), func() (string, string, error) {
		id, err := s.svc.SaveSupplier(c.Actor(), id, in)
		return fmt.Sprintf("/suppliers/%d", id), in.Name + " saved.", err
	})
}

func (s *server) supplierCreate(c *web.Ctx) error { return s.supplierSave(c, 0) }
func (s *server) supplierUpdate(c *web.Ctx) error { return update(c, s.supplierSave) }
