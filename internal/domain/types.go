// Package domain holds the records and rules of a spice house: lots, test
// results, grades, recipes and blend batches.
package domain

import (
	"fmt"
	"strings"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/audit"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
)

// Property is something the laboratory measures, such as volatile oil.
type Property struct {
	store.Meta
	Code     string `json:"code"`
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Method   string `json:"method"`
	Dry      bool   `json:"dry"`      // the result refers to dry matter
	Moisture bool   `json:"moisture"` // this is the water content in percent
	Active   bool   `json:"active"`
}

// Label is the code with the name.
func (x Property) Label() string { return x.Code + " " + x.Name }

// Limit bounds one property. An absent bound is nil.
type Limit struct {
	PropertyID int64    `json:"property_id"`
	Min        *float64 `json:"min,omitempty"`
	Max        *float64 `json:"max,omitempty"`
}

// OK reports whether a value lies within the limit. The bounds belong to it.
func (l Limit) OK(v float64) bool {
	return (l.Min == nil || v >= *l.Min-1e-9) && (l.Max == nil || v <= *l.Max+1e-9)
}

// Text prints the limit, for example "at least 7" or "2 to 4".
func (l Limit) Text() string {
	switch {
	case l.Min != nil && l.Max != nil:
		return fmt.Sprintf("%g to %g", *l.Min, *l.Max)
	case l.Min != nil:
		return fmt.Sprintf("at least %g", *l.Min)
	case l.Max != nil:
		return fmt.Sprintf("at most %g", *l.Max)
	}
	return "no limit"
}

// Spice is a material: a spice in one form, a herb, or another ingredient.
type Spice struct {
	store.Meta
	Code     string `json:"code"`
	Name     string `json:"name"`
	Latin    string `json:"latin"`
	Graded   bool   `json:"graded"`   // lots need a grade before they are used
	Allergen string `json:"allergen"` // for example Mustard or Celery
	Shelf    int64  `json:"shelf"`    // months, 0 when not used
	Active   bool   `json:"active"`
}

// Label is the code with the name.
func (x Spice) Label() string { return x.Code + " " + x.Name }

// Grade is a quality class of one spice. Rank 1 is the best.
type Grade struct {
	store.Meta
	SpiceID int64   `json:"spice_id"`
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Rank    int64   `json:"rank"`
	Source  string  `json:"source"` // the standard or contract behind the limits
	Limits  []Limit `json:"limits"`
	Active  bool    `json:"active"`
}

// Supplier sells spices.
type Supplier struct {
	store.Meta
	Code    string `json:"code"`
	Name    string `json:"name"`
	Country string `json:"country"`
	Phone   string `json:"phone"`
	Active  bool   `json:"active"`
}

// Label is the code with the name.
func (x Supplier) Label() string { return x.Code + " " + x.Name }

// Kinds of lots.
const (
	LotBought = "bought"
	LotWorked = "worked"
	LotBlend  = "blend"
)

// Lot is a quantity with one quality.
type Lot struct {
	store.Meta
	Kind       string    `json:"kind"`
	SpiceID    int64     `json:"spice_id"`
	RecipeID   int64     `json:"recipe_id"`
	SupplierID int64     `json:"supplier_id"`
	Ref        string    `json:"ref"` // lot number of the supplier
	Origin     string    `json:"origin"`
	Crop       string    `json:"crop"`
	Note       string    `json:"note"`
	On         time.Time `json:"on"` // received or made
	BestBefore time.Time `json:"best_before"`
	Kg         float64   `json:"kg"`
	Stock      float64   `json:"stock"`
	Bags       int64     `json:"bags"`
	Price      float64   `json:"price"`    // cost of one kilogram
	ClaimID    int64     `json:"claim_id"` // the grade it was bought as
	GradeID    int64     `json:"grade_id"`
	GradedBy   string    `json:"graded_by"`
	GradedAt   time.Time `json:"graded_at"`
	ReleasedBy string    `json:"released_by"`
	ReleasedAt time.Time `json:"released_at"`
	Hold       string    `json:"hold"`
	JobID      int64     `json:"job_id"`
	BatchID    int64     `json:"batch_id"`
	Void       bool      `json:"void"`
}

// Number is the printed lot number.
func (x Lot) Number() string {
	prefix := map[string]string{LotBought: "S", LotWorked: "W", LotBlend: "B"}[x.Kind]
	return fmt.Sprintf("%s-%05d", prefix, x.ID)
}

// Blend reports whether the lot is a finished blend.
func (x Lot) Blend() bool { return x.Kind == LotBlend }

// Over reports whether the best-before date has passed.
func (x Lot) Over() bool { return !x.BestBefore.IsZero() && x.BestBefore.Before(Today()) }

// Result is what a test found for one property. Several values come from
// several samples of the same lot.
type Result struct {
	PropertyID int64     `json:"property_id"`
	Values     []float64 `json:"values"`
}

// Test is a laboratory report on one lot.
type Test struct {
	store.Meta
	LotID   int64     `json:"lot_id"`
	On      time.Time `json:"on"`
	Lab     string    `json:"lab"`
	Ref     string    `json:"ref"`
	Results []Result  `json:"results"`
	By      string    `json:"by"`
	Void    string    `json:"void"` // reason of the withdrawal
}

// Job is one cleaning, sieving or grinding of a part of a lot.
type Job struct {
	store.Meta
	Method string    `json:"method"`
	LotID  int64     `json:"lot_id"`
	On     time.Time `json:"on"`
	Kg     float64   `json:"kg"`
	Waste  float64   `json:"waste"`
	Cost   float64   `json:"cost"`
	Remark string    `json:"remark"`
	By     string    `json:"by"`
	Void   bool      `json:"void"`
}

// Number is the printed job number.
func (x Job) Number() string { return fmt.Sprintf("J-%05d", x.ID) }

// Component is one spice of a recipe with its share of the weight in percent.
type Component struct {
	SpiceID int64   `json:"spice_id"`
	GradeID int64   `json:"grade_id"` // the lowest grade allowed, 0 for any
	Target  float64 `json:"target"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
}

// States of a recipe.
const (
	Draft    = "draft"
	Approved = "approved"
	Retired  = "retired"
)

// Recipe is one version of a blend.
type Recipe struct {
	store.Meta
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	Version    int64       `json:"version"`
	Status     string      `json:"status"`
	Components []Component `json:"components"`
	Limits     []Limit     `json:"limits"`
	Tolerance  float64     `json:"tolerance"` // of each weighing, percent
	Minutes    int64       `json:"minutes"`   // shortest mixing time
	TracerID   int64       `json:"tracer_id"` // property that shows the mixing
	MaxCV      float64     `json:"max_cv"`
	Shelf      int64       `json:"shelf"`
	Note       string      `json:"note"`
	ApprovedBy string      `json:"approved_by"`
	ApprovedAt time.Time   `json:"approved_at"`
}

// Label is the code with the version.
func (x Recipe) Label() string { return fmt.Sprintf("%s v%d %s", x.Code, x.Version, x.Name) }

// Kind is the colour of the status.
func (x Recipe) Kind() string {
	return map[string]string{Draft: "warn", Approved: "good"}[x.Status]
}

// States of a batch.
const (
	Planned   = "planned"
	Weighing  = "weighing"
	Mixed     = "mixed"
	Cancelled = "cancelled"
)

// Batch is one filling of the mixer.
type Batch struct {
	store.Meta
	RecipeID int64     `json:"recipe_id"`
	Kg       float64   `json:"kg"`
	On       time.Time `json:"on"`
	Status   string    `json:"status"`
	Note     string    `json:"note"`
	Mixer    string    `json:"mixer"`
	Minutes  int64     `json:"minutes"`
	Cleaned  bool      `json:"cleaned"`
	MixedAt  time.Time `json:"mixed_at"`
	Remark   string    `json:"remark"`
	LotID    int64     `json:"lot_id"`
}

// Number is the printed batch number.
func (x Batch) Number() string { return fmt.Sprintf("M-%05d", x.ID) }

// StatusKind is the colour of the status.
func (x Batch) StatusKind() string {
	return map[string]string{Planned: "info", Weighing: "warn", Mixed: "good"}[x.Status]
}

// Line is one lot in a batch.
type Line struct {
	store.Meta
	BatchID int64     `json:"batch_id"`
	LotID   int64     `json:"lot_id"`
	Plan    float64   `json:"plan"`
	Kg      float64   `json:"kg"` // weighed
	At      time.Time `json:"at"`
	By      string    `json:"by"`
	Key     string    `json:"key"` // sent by a scale, so that a repeat is not booked twice
	Remark  string    `json:"remark"`
}

// Done reports whether the line was weighed.
func (x Line) Done() bool { return !x.At.IsZero() }

// Amount is the weighed amount, or the planned one before that.
func (x Line) Amount() float64 {
	if x.Done() {
		return x.Kg
	}
	return x.Plan
}

// Dispatch is a part of a lot that was sold.
type Dispatch struct {
	store.Meta
	LotID    int64     `json:"lot_id"`
	On       time.Time `json:"on"`
	Customer string    `json:"customer"`
	Document string    `json:"document"`
	Kg       float64   `json:"kg"`
	Void     bool      `json:"void"`
}

// Kinds of stock changes that are neither production nor sale.
const (
	Counted   = "counted"
	Destroyed = "destroyed"
	Returned  = "returned"
)

// Change is a stock correction. Kg is negative when stock is gone.
type Change struct {
	store.Meta
	LotID  int64   `json:"lot_id"`
	Kind   string  `json:"kind"`
	Kg     float64 `json:"kg"`
	Reason string  `json:"reason"`
	By     string  `json:"by"`
}

// Settings are the rules of the house.
type Settings struct {
	store.Meta
	Company string  `json:"company"`
	Mixers  string  `json:"mixers"`
	Methods string  `json:"methods"`
	Loss    float64 `json:"loss"`    // allowed difference of weight, percent
	Samples int64   `json:"samples"` // for the mixing test
	Margin  float64 `json:"margin"`  // distance of a plan from the limits, percent
	Warn    int64   `json:"warn"`    // days before best before
}

// MixerList are the names of the mixers.
func (x Settings) MixerList() []string { return names(x.Mixers) }

// MethodList are the kinds of jobs.
func (x Settings) MethodList() []string { return names(x.Methods) }

// Service gives access to all records.
type Service struct {
	db         *store.DB
	audit      *audit.Log
	settings   *store.Table[Settings, *Settings]
	properties *store.Table[Property, *Property]
	spices     *store.Table[Spice, *Spice]
	grades     *store.Table[Grade, *Grade]
	suppliers  *store.Table[Supplier, *Supplier]
	lots       *store.Table[Lot, *Lot]
	tests      *store.Table[Test, *Test]
	jobs       *store.Table[Job, *Job]
	recipes    *store.Table[Recipe, *Recipe]
	batches    *store.Table[Batch, *Batch]
	lines      *store.Table[Line, *Line]
	dispatches *store.Table[Dispatch, *Dispatch]
	changes    *store.Table[Change, *Change]
}

// New registers the tables.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, audit: log,
		settings:   store.NewTable[Settings](db, "settings"),
		properties: store.NewTable[Property](db, "properties"),
		spices:     store.NewTable[Spice](db, "spices"),
		grades:     store.NewTable[Grade](db, "grades"),
		suppliers:  store.NewTable[Supplier](db, "suppliers"),
		lots:       store.NewTable[Lot](db, "lots"),
		tests:      store.NewTable[Test](db, "tests"),
		jobs:       store.NewTable[Job](db, "jobs"),
		recipes:    store.NewTable[Recipe](db, "recipes"),
		batches:    store.NewTable[Batch](db, "batches"),
		lines:      store.NewTable[Line](db, "lines"),
		dispatches: store.NewTable[Dispatch](db, "dispatches"),
		changes:    store.NewTable[Change](db, "changes"),
	}
}

// allergens collects the allergens of a list of spices.
func allergens(spices []Spice) []string {
	var out []string
	for _, x := range spices {
		for _, a := range names(x.Allergen) {
			if !strings.EqualFold(a, "none") {
				out = add(out, a)
			}
		}
	}
	return out
}
