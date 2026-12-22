package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/audit"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
)

func (s *Service) config(tx *store.Tx) Settings {
	if x, ok := s.settings.First(tx, nil); ok {
		return x
	}
	return Settings{Mixers: "Mixer 1", Methods: "Cleaning, Sieving, Grinding, Steam treatment", Loss: 1, Samples: 5, Margin: 1, Warn: 60}
}

// Config returns the settings.
func (s *Service) Config() (Settings, error) {
	var x Settings
	err := s.db.View(func(tx *store.Tx) error { x = s.config(tx); return nil })
	return x, err
}

// SaveConfig changes the settings.
func (s *Service) SaveConfig(actor string, in Settings) error {
	in.Mixers, in.Methods = strings.Join(in.MixerList(), ", "), strings.Join(in.MethodList(), ", ")
	if in.Mixers == "" || in.Methods == "" {
		return fault.Invalid("mixers", "Enter at least one mixer and one kind of job.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		in.Meta = s.config(tx).Meta
		return save(s, tx, s.settings, &in, actor, "settings", fmt.Sprintf("mixers %s, loss %g %%, samples %d, margin %g %%, warning %d days", in.Mixers, in.Loss, in.Samples, in.Margin, in.Warn))
	})
}

// put adds (id 0) or changes a master record. check sees the stored version,
// which is empty for a new record.
func put[T any, P store.Row[T]](s *Service, t *store.Table[T, P], actor, entity string, id int64, in *T, detail string, check func(tx *store.Tx, old T) error) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		var old T
		if id != 0 {
			var err error
			if old, err = t.Get(tx, id); err != nil {
				return err
			}
			*P(in).GetMeta() = *P(&old).GetMeta()
		}
		if err := check(tx, old); err != nil {
			return err
		}
		return save(s, tx, t, in, actor, entity, detail)
	})
	return P(in).GetMeta().ID, err
}

// listed returns the matching records in the order of their key.
func listed[T any, P store.Row[T]](s *Service, t *store.Table[T, P], keep func(T) bool, key func(T) string) ([]T, error) {
	var out []T
	err := s.db.View(func(tx *store.Tx) error { out = t.List(tx, keep); return nil })
	slices.SortStableFunc(out, func(a, b T) int { return cmp.Compare(key(a), key(b)) })
	return out, err
}

// Properties lists the test properties by code.
func (s *Service) Properties(q string, activeOnly bool) ([]Property, error) {
	return listed(s, s.properties, func(x Property) bool { return (x.Active || !activeOnly) && has(x.Label()+" "+x.Method, q) }, Property.Label)
}

// PropertyByID returns one property.
func (s *Service) PropertyByID(id int64) (Property, error) { return get(s, s.properties, id) }

// SaveProperty adds or changes a property.
func (s *Service) SaveProperty(actor string, id int64, in Property) (int64, error) {
	in.Code = code(in.Code)
	if in.Moisture && in.Dry {
		return id, fault.Invalid("dry", "Moisture itself refers to the spice as received.")
	}
	return put(s, s.properties, actor, "property", id, &in, fmt.Sprintf("%s, %s, %s, dry basis %t, moisture %t, active %t", in.Label(), in.Unit, in.Method, in.Dry, in.Moisture, in.Active), func(tx *store.Tx, old Property) error {
		if _, dup := s.properties.First(tx, func(x Property) bool { return x.ID != id && x.Code == in.Code }); dup {
			return fault.Invalid("code", "The code %s is already used.", in.Code)
		}
		if o, dup := s.properties.First(tx, func(x Property) bool { return x.ID != id && x.Moisture }); dup && in.Moisture {
			return fault.Invalid("moisture", "%s already is the moisture.", o.Label())
		}
		if id != 0 && (old.Dry != in.Dry || old.Unit != in.Unit || old.Moisture != in.Moisture) && s.tests.Count(tx, func(t Test) bool {
			return slices.ContainsFunc(t.Results, func(r Result) bool { return r.PropertyID == id })
		}) > 0 {
			return fault.Invalid("unit", "Results exist. Unit and basis stay as they are; add a new property instead.")
		}
		return nil
	})
}

// Suppliers lists suppliers by code.
func (s *Service) Suppliers(q string, activeOnly bool) ([]Supplier, error) {
	return listed(s, s.suppliers, func(x Supplier) bool { return (x.Active || !activeOnly) && has(x.Label()+" "+x.Country, q) }, Supplier.Label)
}

// SupplierView is a supplier with the lots bought.
type SupplierView struct {
	Supplier
	Lots    []LotRow
	History []audit.Entry
}

// SupplierByID returns one supplier.
func (s *Service) SupplierByID(id int64) (SupplierView, error) {
	var v SupplierView
	err := s.db.View(func(tx *store.Tx) error {
		var err error
		if v.Supplier, err = s.suppliers.Get(tx, id); err != nil {
			return err
		}
		v.Lots = s.load(tx).rows(func(l Lot) bool { return l.SupplierID == id && l.Kind == LotBought && !l.Void })
		v.History = s.audit.For(tx, "supplier", id)
		return nil
	})
	return v, err
}

// SaveSupplier adds or changes a supplier.
func (s *Service) SaveSupplier(actor string, id int64, in Supplier) (int64, error) {
	in.Code, in.Country = code(in.Code), code(in.Country)
	return put(s, s.suppliers, actor, "supplier", id, &in, fmt.Sprintf("%s, %s, active %t", in.Label(), in.Country, in.Active), func(tx *store.Tx, _ Supplier) error {
		if _, dup := s.suppliers.First(tx, func(x Supplier) bool { return x.ID != id && x.Code == in.Code }); dup {
			return fault.Invalid("code", "The code %s is already used.", in.Code)
		}
		return nil
	})
}

// SpiceRow is a spice with its stock.
type SpiceRow struct {
	Spice
	Grades []Grade
	Stock  float64
}

// Spices lists spices by code.
func (s *Service) Spices(q string, activeOnly bool) ([]SpiceRow, error) {
	var out []SpiceRow
	err := s.db.View(func(tx *store.Tx) error {
		g := s.load(tx)
		for _, x := range s.spices.List(tx, func(x Spice) bool { return (x.Active || !activeOnly) && has(x.Label()+" "+x.Latin+" "+x.Allergen, q) }) {
			r := SpiceRow{Spice: x, Grades: g.grades[x.ID]}
			for _, l := range g.lots {
				if l.SpiceID == x.ID {
					r.Stock = round2(r.Stock + l.Stock)
				}
			}
			out = append(out, r)
		}
		return nil
	})
	slices.SortFunc(out, func(a, b SpiceRow) int { return cmp.Compare(a.Code, b.Code) })
	return out, err
}

// SpiceView is a spice with grades and lots in stock.
type SpiceView struct {
	SpiceRow
	Properties map[int64]Property
	Lots       []LotRow
	History    []audit.Entry
}

// SpiceByID returns one spice.
func (s *Service) SpiceByID(id int64) (SpiceView, error) {
	var v SpiceView
	err := s.db.View(func(tx *store.Tx) error {
		var err error
		if v.Spice, err = s.spices.Get(tx, id); err != nil {
			return err
		}
		g := s.load(tx)
		v.Grades, v.Properties = g.grades[id], g.props
		v.Lots = g.rows(func(l Lot) bool { return l.SpiceID == id && l.Stock > 0 })
		v.History = s.audit.For(tx, "spice", id)
		return nil
	})
	return v, err
}

// SaveSpice adds or changes a spice.
func (s *Service) SaveSpice(actor string, id int64, in Spice) (int64, error) {
	in.Code, in.Allergen = code(in.Code), strings.Join(names(in.Allergen), ", ")
	return put(s, s.spices, actor, "spice", id, &in, fmt.Sprintf("%s, graded %t, allergen %s, shelf life %d months, active %t", in.Label(), in.Graded, in.Allergen, in.Shelf, in.Active), func(tx *store.Tx, _ Spice) error {
		if _, dup := s.spices.First(tx, func(x Spice) bool { return x.ID != id && x.Code == in.Code }); dup {
			return fault.Invalid("code", "The code %s is already used.", in.Code)
		}
		if !in.Active && s.lots.Count(tx, func(l Lot) bool { return l.SpiceID == id && l.Stock > 0 }) > 0 {
			return fault.Invalid("active", "There is still stock of this spice.")
		}
		return nil
	})
}

// GradeView is a grade with its spice.
type GradeView struct {
	Grade
	Spice      Spice
	Properties map[int64]Property
	History    []audit.Entry
}

// GradeByID returns one grade.
func (s *Service) GradeByID(id int64) (GradeView, error) {
	var v GradeView
	err := s.db.View(func(tx *store.Tx) error {
		var err error
		if v.Grade, err = s.grades.Get(tx, id); err != nil {
			return err
		}
		v.Spice, err = s.spices.Get(tx, v.SpiceID)
		v.Properties = index(tx, s.properties)
		v.History = s.audit.For(tx, "grade", id)
		return err
	})
	return v, err
}

// SaveGrade adds a grade to a spice or changes its head. The limits are kept.
func (s *Service) SaveGrade(actor string, id int64, in Grade) (int64, error) {
	in.Code = code(in.Code)
	return put(s, s.grades, actor, "grade", id, &in, fmt.Sprintf("%s %s, rank %d, source %s, active %t", in.Code, in.Name, in.Rank, in.Source, in.Active), func(tx *store.Tx, old Grade) error {
		if id != 0 {
			in.SpiceID, in.Limits = old.SpiceID, old.Limits
		}
		x, err := s.spices.Get(tx, in.SpiceID)
		if err != nil {
			return err
		}
		if !x.Graded {
			return fault.Invalid("code", "%s is used without a grade.", x.Label())
		}
		if o, dup := s.grades.First(tx, func(g Grade) bool {
			return g.ID != id && g.SpiceID == in.SpiceID && (g.Code == in.Code || g.Rank == in.Rank)
		}); dup {
			return fault.Invalid("rank", "Grade %s has the same code or rank.", o.Code)
		}
		return nil
	})
}

// setLimit adds or replaces the limit of a property.
func (s *Service) setLimit(tx *store.Tx, to []Limit, in Limit) ([]Limit, string, error) {
	p, err := s.properties.Get(tx, in.PropertyID)
	if err != nil {
		return nil, "", err
	}
	if in.Min == nil && in.Max == nil {
		return nil, "", fault.Invalid("", "Enter a lowest or a highest value.")
	}
	if in.Min != nil && in.Max != nil && *in.Min > *in.Max {
		return nil, "", fault.Invalid("", "The lowest value is above the highest.")
	}
	to = slices.DeleteFunc(slices.Clone(to), func(l Limit) bool { return l.PropertyID == in.PropertyID })
	return append(to, in), p.Name + " " + in.Text(), nil
}

// dropLimit removes the limit of a property.
func dropLimit(from []Limit, property int64) ([]Limit, error) {
	out := slices.DeleteFunc(slices.Clone(from), func(l Limit) bool { return l.PropertyID == property })
	if len(out) == len(from) {
		return nil, store.ErrNotFound
	}
	return out, nil
}

// SetGradeLimit adds or changes a limit. Lots keep the grade they have.
func (s *Service) SetGradeLimit(actor string, id int64, in Limit) error {
	return s.db.Update(func(tx *store.Tx) error {
		g, err := s.grades.Get(tx, id)
		if err != nil {
			return err
		}
		var detail string
		if g.Limits, detail, err = s.setLimit(tx, g.Limits, in); err != nil {
			return err
		}
		return save(s, tx, s.grades, &g, actor, "grade", detail)
	})
}

// DropGradeLimit removes a limit.
func (s *Service) DropGradeLimit(actor string, id, property int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		g, err := s.grades.Get(tx, id)
		if err != nil {
			return err
		}
		if g.Limits, err = dropLimit(g.Limits, property); err != nil {
			return err
		}
		p, err := s.properties.Get(tx, property)
		if err != nil {
			return err
		}
		return save(s, tx, s.grades, &g, actor, "grade", "limit removed: "+p.Name)
	})
}
