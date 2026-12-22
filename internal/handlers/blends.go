package handlers

import (
	"fmt"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/domain"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/auth"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/web"
)

var (
	recipeStates = []web.Option{{Value: domain.Draft, Label: "Drafts"}, {Value: domain.Approved, Label: "Approved"}, {Value: domain.Retired, Label: "Retired"}}
	batchStates  = []web.Option{{Value: domain.Planned, Label: "Planned"}, {Value: domain.Weighing, Label: "Weighing"}, {Value: domain.Mixed, Label: "Mixed"}, {Value: domain.Cancelled, Label: "Cancelled"}}
	planModes    = []web.Option{{Value: "cheapest", Label: "Cheapest mix"}, {Value: "oldest", Label: "Oldest lots"}}
)

type stateList[T any] struct {
	listPage[T]
	States []web.Option
}

func (s *server) recipeList(c *web.Ctx) error {
	rows, err := s.svc.Recipes(c.Query("q"), c.Query("status"))
	if err != nil {
		return err
	}
	d := stateList[domain.Recipe]{States: recipeStates}
	d.F = queryForm(c, "q", "status")
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("recipes", "Recipes", d)
}

type recipeData struct {
	domain.RecipeView
	Spices, Grades, Offer []web.Option
}

func (s *server) recipeView(c *web.Ctx) error {
	return view(c, "recipe", func(id int64) (d recipeData, err error) {
		if d.RecipeView, err = s.svc.RecipeByID(id); err != nil {
			return d, err
		}
		if d.Spices, err = s.spiceOptions(); err != nil {
			return d, err
		}
		if d.Grades, err = s.gradeOptions(); err != nil {
			return d, err
		}
		d.Offer, err = s.propertyOptions()
		return d, err
	}, func(d recipeData) string { return d.Label() })
}

func (s *server) recipePage(id int64) builder {
	return func(f *web.Form) (formPage, error) {
		action, title := target("/recipes", "recipe", id)
		back := "/recipes"
		if id != 0 {
			back = fmt.Sprintf("/recipes/%d", id)
		}
		props, err := s.propertyOptions()
		return formPage{F: f, Title: title, Action: action, Back: back, Label: "Save",
			Hint: "Components and limits are entered on the next page. For the mixing test, choose a property that one component brings along, such as salt or piperine. Its results from several places of a batch must be close together.",
			Fields: []field{
				{Name: "code", Label: "Code", Kind: "text", A: "required", B: "maxlength=20"},
				{Name: "name", Label: "Name", Kind: "text", A: "required", B: "maxlength=80"},
				number("tolerance", "Tolerance of each weighing, %", "required"),
				{Name: "minutes", Label: "Shortest mixing time, minutes", Kind: "number", A: "required", B: "min=0"},
				{Name: "tracer_id", Label: "Property for the mixing test", Kind: "choose", Options: props},
				number("max_cv", "Highest variation of it (CV), %"),
				{Name: "shelf", Label: "Shelf life, months", Kind: "number", A: "min=0"},
				{Name: "note", Label: "Note for the mixing room", Kind: "text", B: "maxlength=300"},
			}}, err
	}
}

func (s *server) recipeNew(c *web.Ctx) error {
	return blank(c, s.recipePage(0), map[string]string{"tolerance": "0.5", "minutes": "10", "shelf": "18"})
}

func (s *server) recipeEdit(c *web.Ctx) error {
	return edit(c, s.recipePage, func(id int64) (map[string]string, error) {
		x, err := s.svc.RecipeByID(id)
		return map[string]string{
			"code": x.Code, "name": x.Name, "tolerance": web.FormatFloat(x.Tolerance), "minutes": whole(x.Minutes), "tracer_id": web.IDString(x.TracerID),
			"max_cv": web.FormatFloat(x.MaxCV), "shelf": whole(x.Shelf), "note": x.Note,
		}, err
	})
}

func (s *server) recipeSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Recipe{
		Code:      f.Text("code", "Code", 20, true),
		Name:      f.Text("name", "Name", 80, true),
		Tolerance: f.Float("tolerance", "Tolerance", 0.01, 20, true),
		Minutes:   f.Int("minutes", "Mixing time", 0, 600, true),
		TracerID:  f.ID("tracer_id", "Property", false),
		MaxCV:     f.Float("max_cv", "Variation", 0, 100, false),
		Shelf:     f.Int("shelf", "Shelf life", 0, 120, false),
		Note:      f.Text("note", "Note", 300, false),
	}
	return submit(c, f, s.recipePage(id), func() (string, string, error) {
		id, err := s.svc.SaveRecipe(c.Actor(), id, in)
		return fmt.Sprintf("/recipes/%d", id), "Recipe saved.", err
	})
}

func (s *server) recipeCreate(c *web.Ctx) error { return s.recipeSave(c, 0) }
func (s *server) recipeUpdate(c *web.Ctx) error { return update(c, s.recipeSave) }

func (s *server) componentSet(c *web.Ctx) error {
	f := c.Form()
	in := domain.Component{
		SpiceID: f.ID("spice_id", "Spice", true), GradeID: f.ID("grade_id", "Grade", false),
		Target: f.Float("target", "Target", 0.001, 100, true), Min: f.Float("min", "Lowest share", 0, 100, false), Max: f.Float("max", "Highest share", 0, 100, false),
	}
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/recipes/%d", "Component saved.", func(id int64) error { return s.svc.SetComponent(c.Actor(), id, in) })
}

func (s *server) componentDrop(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/recipes/%d", "Component removed.", func(id int64) error { return s.svc.DropComponent(c.Actor(), id, line) })
}

func (s *server) recipeLimitSet(c *web.Ctx) error {
	l, err := readLimit(c)
	if err != nil {
		return err
	}
	return act(c, "/recipes/%d", "Limit saved.", func(id int64) error { return s.svc.SetRecipeLimit(c.Actor(), id, l) })
}

func (s *server) recipeLimitDrop(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/recipes/%d", "Limit removed.", func(id int64) error { return s.svc.DropRecipeLimit(c.Actor(), id, line) })
}

func (s *server) recipeApprove(c *web.Ctx) error {
	return act(c, "/recipes/%d", "Recipe approved.", func(id int64) error { return s.svc.ApproveRecipe(c.Actor(), id) })
}

func (s *server) recipeVersion(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	next, err := s.svc.NewVersion(c.Actor(), id)
	if err != nil {
		return err
	}
	return c.Redirect(fmt.Sprintf("/recipes/%d", next), "ok", "New version made as a draft.")
}

func (s *server) recipeRetire(c *web.Ctx) error {
	return withReason(c, "/recipes/%d", "Recipe retired.", func(id int64, why string) error { return s.svc.RetireRecipe(c.Actor(), id, why) })
}

func (s *server) batchList(c *web.Ctx) error {
	rows, err := s.svc.Batches(c.Query("q"), c.Query("status"), queryDate(c, "from"), dayAfter(queryDate(c, "to")))
	if err != nil {
		return err
	}
	d := stateList[domain.BatchRow]{States: batchStates}
	d.F = queryForm(c, "q", "status", "from", "to")
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("batches", "Blend batches", d)
}

func (s *server) batchView(c *web.Ctx) error {
	return view(c, "batch", s.svc.BatchByID, func(v domain.BatchView) string { return v.Number() })
}

func (s *server) batchSheet(c *web.Ctx) error {
	return view(c, "worksheet", s.svc.BatchByID, func(v domain.BatchView) string { return v.Number() })
}

func (s *server) batchPage(id int64) builder {
	return func(f *web.Form) (formPage, error) {
		action, title := target("/batches", "batch", id)
		p := formPage{F: f, Title: title, Action: action, Back: "/batches", Label: "Save"}
		if id == 0 {
			rows, err := s.svc.Recipes("", domain.Approved)
			if err != nil {
				return p, err
			}
			p.Fields = append(p.Fields, field{Name: "recipe_id", Label: "Recipe", Kind: "choose", Options: pick(rows, func(x domain.Recipe) (int64, string) { return x.ID, x.Label() }), A: "required"})
		}
		p.Fields = append(p.Fields, number("kg", "Size, kg", "required"), field{Name: "on", Label: "Planned for", Kind: "date", A: "required"}, field{Name: "note", Label: "Order or note", Kind: "text", B: "maxlength=200"})
		return p, nil
	}
}

func (s *server) batchNew(c *web.Ctx) error {
	return blank(c, s.batchPage(0), map[string]string{"recipe_id": c.Query("recipe"), "on": web.FormatDate(time.Now())})
}

func (s *server) batchEdit(c *web.Ctx) error {
	return edit(c, s.batchPage, func(id int64) (map[string]string, error) {
		x, err := s.svc.BatchByID(id)
		return map[string]string{"kg": web.FormatFloat(x.Kg), "on": web.FormatDate(x.On), "note": x.Note}, err
	})
}

func (s *server) batchSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Batch{RecipeID: f.ID("recipe_id", "Recipe", id == 0), Kg: f.Float("kg", "Size", 0.1, 100_000, true), On: f.Date("on", "Day", true), Note: f.Text("note", "Note", 200, false)}
	return submit(c, f, s.batchPage(id), func() (string, string, error) {
		id, err := s.svc.SaveBatch(c.Actor(), id, in)
		return fmt.Sprintf("/batches/%d", id), "Batch saved.", err
	})
}

func (s *server) batchCreate(c *web.Ctx) error { return s.batchSave(c, 0) }
func (s *server) batchUpdate(c *web.Ctx) error { return update(c, s.batchSave) }

func (s *server) batchPlan(c *web.Ctx) error {
	f := c.Form()
	mode := f.Choice("mode", "Way", planModes, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/batches/%d", "Lots chosen.", func(id int64) error { return s.svc.PlanBatch(c.Actor(), id, mode) })
}

func (s *server) lineAdd(c *web.Ctx) error {
	f := c.Form()
	lot, kg := f.ID("lot_id", "Lot", true), f.Float("kg", "Weight", 0.01, 1e6, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/batches/%d", "Lot planned.", func(id int64) error { return s.svc.AddLine(c.Actor(), id, lot, kg) })
}

func (s *server) lineDrop(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/batches/%d", "Lot taken off.", func(id int64) error { return s.svc.DropLine(c.Actor(), id, line) })
}

func (s *server) batchStart(c *web.Ctx) error {
	return act(c, "/batches/%d", "The batch can be weighed.", func(id int64) error { return s.svc.StartBatch(c.Actor(), id) })
}

func (s *server) batchReplan(c *web.Ctx) error {
	return act(c, "/batches/%d", "The plan can be changed again.", func(id int64) error { return s.svc.Replan(c.Actor(), id) })
}

func (s *server) lineWeigh(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.Weighed{Line: line, Kg: f.Float("kg", "Weight", 0.001, 1e6, true), Remark: f.Text("remark", "Remark", 200, false), Accept: c.User.Can(auth.Supervisor)}
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/batches/%d", "Weight booked.", func(id int64) error {
		_, err := s.svc.Weigh(c.Actor(), id, in)
		return err
	})
}

func (s *server) lineUndo(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/batches/%d", "Weighing undone.", func(id int64) error { return s.svc.UndoWeighing(c.Actor(), id, line) })
}

func (s *server) batchMix(c *web.Ctx) error {
	f := c.Form()
	in := domain.Mix{
		Mixer: f.Text("mixer", "Mixer", 60, true), Minutes: f.Int("minutes", "Mixing time", 0, 1000, true), Kg: f.Float("kg", "Weight out", 0.01, 1e6, true),
		Bags: f.Int("bags", "Bags", 0, 1_000_000, false), Cleaned: f.Bool("cleaned"), Remark: f.Text("remark", "Remark", 200, false),
	}
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/batches/%d", "Blend booked. It waits for its test and release.", func(id int64) error { return s.svc.FinishBatch(c.Actor(), id, in) })
}

func (s *server) batchCancel(c *web.Ctx) error {
	return withReason(c, "/batches/%d", "Batch cancelled.", func(id int64, why string) error { return s.svc.CancelBatch(c.Actor(), id, why) })
}
