package domain

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/audit"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
)

// Recipes lists recipes by code, the newest version first.
func (s *Service) Recipes(q, status string) ([]Recipe, error) {
	out, err := listed(s, s.recipes, func(x Recipe) bool { return (status == "" || x.Status == status) && has(x.Label(), q) }, func(x Recipe) string { return x.Code })
	slices.SortStableFunc(out, func(a, b Recipe) int { return cmp.Or(cmp.Compare(a.Code, b.Code), cmp.Compare(b.Version, a.Version)) })
	return out, err
}

// ComponentRow is a component with names.
type ComponentRow struct {
	Component
	Spice Spice
	Grade Grade
}

// RecipeView is everything on the page of a recipe.
type RecipeView struct {
	Recipe
	Rows       []ComponentRow
	Properties map[int64]Property
	Tracer     Property
	Sum        float64
	Problems   []string
	Allergens  []string
	Versions   []Recipe
	History    []audit.Entry
}

func (g *graph) components(r Recipe) []ComponentRow {
	var out []ComponentRow
	for _, c := range r.Components {
		out = append(out, ComponentRow{c, g.spices[c.SpiceID], g.grade[c.GradeID]})
	}
	slices.SortStableFunc(out, func(a, b ComponentRow) int { return cmp.Compare(b.Target, a.Target) })
	return out
}

// RecipeByID returns one recipe.
func (s *Service) RecipeByID(id int64) (RecipeView, error) {
	var v RecipeView
	err := s.db.View(func(tx *store.Tx) error {
		r, err := s.recipes.Get(tx, id)
		if err != nil {
			return err
		}
		g := s.load(tx)
		v = RecipeView{Recipe: r, Rows: g.components(r), Properties: g.props, Tracer: g.props[r.TracerID], Problems: recipeProblems(r), Allergens: g.allergens(r)}
		for _, c := range r.Components {
			v.Sum = round2(v.Sum + c.Target)
		}
		v.Versions = s.recipes.List(tx, func(x Recipe) bool { return x.Code == r.Code && x.ID != id })
		v.History = s.audit.For(tx, "recipe", id)
		return nil
	})
	return v, err
}

// recipeProblems lists what stops an approval.
func recipeProblems(r Recipe) []string {
	var out []string
	if len(r.Components) < 2 {
		out = append(out, "A blend needs at least two components.")
	}
	var target, low, high float64
	for _, c := range r.Components {
		target, low, high = target+c.Target, low+c.Min, high+c.Max
	}
	if math.Abs(target-100) > 0.005 {
		out = append(out, fmt.Sprintf("The target shares add up to %g %%, not to 100 %%.", round2(target)))
	}
	if low > 100.005 || high < 99.995 {
		out = append(out, "No mix within the lowest and highest shares adds up to 100 %.")
	}
	return out
}

// SaveRecipe adds a recipe or changes the head of a draft.
func (s *Service) SaveRecipe(actor string, id int64, in Recipe) (int64, error) {
	in.Code = code(in.Code)
	if in.TracerID != 0 && in.MaxCV <= 0 {
		return id, fault.Invalid("max_cv", "Enter the highest variation for the mixing test.")
	}
	return put(s, s.recipes, actor, "recipe", id, &in, fmt.Sprintf("%s %s, tolerance %g %%, mixing %d min, variation %g %%, shelf life %d months", in.Code, in.Name, in.Tolerance, in.Minutes, in.MaxCV, in.Shelf), func(tx *store.Tx, old Recipe) error {
		if in.TracerID != 0 {
			if _, err := s.properties.Get(tx, in.TracerID); err != nil {
				return err
			}
		}
		if id != 0 {
			if err := draft(old); err != nil {
				return err
			}
			in.Code, in.Version, in.Status, in.Components, in.Limits = old.Code, old.Version, old.Status, old.Components, old.Limits
			return nil
		}
		in.Version, in.Status = 1, Draft
		if _, dup := s.recipes.First(tx, func(x Recipe) bool { return x.Code == in.Code }); dup {
			return fault.Invalid("code", "Recipe %s exists. Make a new version of it.", in.Code)
		}
		return nil
	})
}

func draft(r Recipe) error {
	if r.Status != Draft {
		return fault.Invalid("", "%s is %s. Make a new version to change it.", r.Label(), r.Status)
	}
	return nil
}

func (s *Service) changeRecipe(actor string, id int64, change func(*store.Tx, *Recipe) (action, detail string, err error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.recipes.Get(tx, id)
		if err != nil {
			return err
		}
		action, detail, err := change(tx, &r)
		if err != nil {
			return err
		}
		if err := s.recipes.Update(tx, &r); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "recipe", id, detail)
	})
}

// SetComponent adds or replaces a component of a draft.
func (s *Service) SetComponent(actor string, id int64, in Component) error {
	return s.changeRecipe(actor, id, func(tx *store.Tx, r *Recipe) (string, string, error) {
		if err := draft(*r); err != nil {
			return "", "", err
		}
		x, err := s.spices.Get(tx, in.SpiceID)
		if err != nil {
			return "", "", err
		}
		if in.GradeID != 0 {
			g, err := s.grades.Get(tx, in.GradeID)
			if err != nil {
				return "", "", err
			}
			if g.SpiceID != x.ID {
				return "", "", fault.Invalid("", "Grade %s belongs to another spice.", g.Code)
			}
		}
		if in.Min == 0 && in.Max == 0 {
			in.Min, in.Max = in.Target, in.Target
		}
		if in.Target < in.Min || in.Target > in.Max {
			return "", "", fault.Invalid("", "The target of %s must lie between its lowest and highest share.", x.Name)
		}
		r.Components = slices.DeleteFunc(slices.Clone(r.Components), func(c Component) bool { return c.SpiceID == x.ID })
		r.Components = append(r.Components, in)
		return "component", fmt.Sprintf("%s %g %% (%g to %g)", x.Label(), in.Target, in.Min, in.Max), nil
	})
}

// DropComponent removes a component of a draft.
func (s *Service) DropComponent(actor string, id, spice int64) error {
	return s.changeRecipe(actor, id, func(tx *store.Tx, r *Recipe) (string, string, error) {
		if err := draft(*r); err != nil {
			return "", "", err
		}
		x, err := s.spices.Get(tx, spice)
		if err != nil {
			return "", "", err
		}
		r.Components = slices.DeleteFunc(slices.Clone(r.Components), func(c Component) bool { return c.SpiceID == spice })
		return "component removed", x.Label(), nil
	})
}

// SetRecipeLimit adds or replaces a limit of a draft.
func (s *Service) SetRecipeLimit(actor string, id int64, in Limit) error {
	return s.changeRecipe(actor, id, func(tx *store.Tx, r *Recipe) (string, string, error) {
		if err := draft(*r); err != nil {
			return "", "", err
		}
		limits, detail, err := s.setLimit(tx, r.Limits, in)
		r.Limits = limits
		return "limit", detail, err
	})
}

// DropRecipeLimit removes a limit of a draft.
func (s *Service) DropRecipeLimit(actor string, id, property int64) error {
	return s.changeRecipe(actor, id, func(tx *store.Tx, r *Recipe) (string, string, error) {
		if err := draft(*r); err != nil {
			return "", "", err
		}
		p, err := s.properties.Get(tx, property)
		if err != nil {
			return "", "", err
		}
		limits, err := dropLimit(r.Limits, property)
		r.Limits = limits
		return "limit removed", p.Name, err
	})
}

// ApproveRecipe opens a draft for production and retires the version before.
func (s *Service) ApproveRecipe(actor string, id int64) error {
	return s.changeRecipe(actor, id, func(tx *store.Tx, r *Recipe) (string, string, error) {
		if err := draft(*r); err != nil {
			return "", "", err
		}
		if p := recipeProblems(*r); len(p) > 0 {
			return "", "", fault.Invalid("", "%s", p[0])
		}
		for _, old := range s.recipes.List(tx, func(x Recipe) bool { return x.Code == r.Code && x.Status == Approved }) {
			old.Status = Retired
			if err := s.recipes.Update(tx, &old); err != nil {
				return "", "", err
			}
			if err := s.audit.Add(tx, actor, "retired", "recipe", old.ID, "replaced by version "+fmt.Sprint(r.Version)); err != nil {
				return "", "", err
			}
		}
		r.Status, r.ApprovedBy, r.ApprovedAt = Approved, actor, time.Now().UTC()
		return "approved", "", nil
	})
}

// RetireRecipe ends the use of a recipe. Open batches are finished with it.
func (s *Service) RetireRecipe(actor string, id int64, reason string) error {
	return s.changeRecipe(actor, id, func(_ *store.Tx, r *Recipe) (string, string, error) {
		if r.Status == Retired {
			return "", "", fault.Invalid("", "The recipe is already retired.")
		}
		r.Status = Retired
		return "retired", reason, nil
	})
}

// NewVersion copies a recipe into a draft.
func (s *Service) NewVersion(actor string, id int64) (int64, error) {
	var next Recipe
	err := s.db.Update(func(tx *store.Tx) error {
		r, err := s.recipes.Get(tx, id)
		if err != nil {
			return err
		}
		next = r
		next.Meta, next.Status, next.ApprovedBy, next.ApprovedAt = store.Meta{}, Draft, "", time.Time{}
		for _, x := range s.recipes.List(tx, func(x Recipe) bool { return x.Code == r.Code }) {
			if x.Status == Draft {
				return fault.Invalid("", "Version %d is still a draft. Change that one.", x.Version)
			}
			next.Version = max(next.Version, x.Version)
		}
		next.Version++
		return save(s, tx, s.recipes, &next, actor, "recipe", fmt.Sprintf("version %d from version %d", next.Version, r.Version))
	})
	return next.ID, err
}
