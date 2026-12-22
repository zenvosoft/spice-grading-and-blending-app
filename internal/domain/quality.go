package domain

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
)

// Current is the value that counts for a property of a lot: the mean of the
// latest test that measured it.
type Current struct {
	Mean, CV float64
	N        int
	On       time.Time
}

// stats returns the mean and the coefficient of variation in percent, which is
// the sample standard deviation ÷ mean x 100.
func stats(v []float64) (mean, cv float64) {
	if len(v) == 0 {
		return 0, 0
	}
	for _, x := range v {
		mean += x
	}
	mean /= float64(len(v))
	if len(v) < 2 || mean == 0 {
		return mean, 0
	}
	sum := 0.0
	for _, x := range v {
		sum += (x - mean) * (x - mean)
	}
	return mean, math.Sqrt(sum/float64(len(v)-1)) / math.Abs(mean) * 100
}

// current picks the value that counts for every property.
func current(tests []Test) map[int64]Current {
	tests = slices.Clone(tests)
	slices.SortFunc(tests, func(a, b Test) int { return cmp.Or(a.On.Compare(b.On), cmp.Compare(a.ID, b.ID)) })
	out := map[int64]Current{}
	for _, t := range tests {
		if t.Void != "" {
			continue
		}
		for _, r := range t.Results {
			mean, cv := stats(r.Values)
			out[r.PropertyID] = Current{Mean: mean, CV: cv, N: len(r.Values), On: t.On}
		}
	}
	return out
}

// ParseValues reads "8.1 8.3" or "8.1, 8.3".
func ParseValues(s string) ([]float64, error) {
	var out []float64
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == ';' }) {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || !(v >= 0 && v <= 1e9) {
			return nil, fault.Invalid("", "The result %q cannot be used. Separate results with spaces and use a decimal point.", p)
		}
		out = append(out, v)
	}
	return out, nil
}

// Finding compares one limit with the value of a lot or blend.
type Finding struct {
	Property Property
	Limit    Limit
	Value    float64
	Known    bool
	Missing  []string // lots without a result, in a forecast
}

// OK reports whether the value is known and within the limit.
func (f Finding) OK() bool { return f.Known && f.Limit.OK(f.Value) }

// Text explains a finding that is not OK.
func (f Finding) Text() string {
	if !f.Known {
		if len(f.Missing) > 0 {
			return fmt.Sprintf("%s has no result for %s", strings.Join(f.Missing, ", "), f.Property.Name)
		}
		return f.Property.Name + " is not tested"
	}
	return fmt.Sprintf("%s is %g %s, allowed is %s", f.Property.Name, round2(f.Value), f.Property.Unit, f.Limit.Text())
}

// Verdict says whether a lot meets a grade.
type Verdict struct {
	Grade    Grade
	Findings []Finding
}

// Open are the findings that are not OK.
func (v Verdict) Open() []Finding {
	var out []Finding
	for _, f := range v.Findings {
		if !f.OK() {
			out = append(out, f)
		}
	}
	return out
}

// Pass reports whether every limit is met. A grade without limits is met by
// nothing, because it would accept every lot.
func (v Verdict) Pass() bool { return len(v.Findings) > 0 && len(v.Open()) == 0 }

// Possible reports whether only results are missing.
func (v Verdict) Possible() bool {
	return !v.Pass() && len(v.Findings) > 0 && !slices.ContainsFunc(v.Findings, func(f Finding) bool { return f.Known && !f.OK() })
}

// Reasons joins the texts of the open findings.
func (v Verdict) Reasons() string {
	if len(v.Findings) == 0 {
		return "the grade has no limits"
	}
	var out []string
	for _, f := range v.Open() {
		out = append(out, f.Text())
	}
	return strings.Join(out, "; ")
}

func findings(limits []Limit, values map[int64]Current, props map[int64]Property) []Finding {
	out := make([]Finding, 0, len(limits))
	for _, l := range limits {
		c, ok := values[l.PropertyID]
		out = append(out, Finding{Property: props[l.PropertyID], Limit: l, Value: c.Mean, Known: ok})
	}
	return out
}

// assess checks a lot against every grade, the best grade first.
func assess(grades []Grade, values map[int64]Current, props map[int64]Property) []Verdict {
	out := make([]Verdict, 0, len(grades))
	for _, g := range grades {
		out = append(out, Verdict{Grade: g, Findings: findings(g.Limits, values, props)})
	}
	return out
}

// best is the first grade that passes.
func best(v []Verdict) (Grade, bool) {
	for _, x := range v {
		if x.Pass() {
			return x.Grade, true
		}
	}
	return Grade{}, false
}

// part is an amount of a lot in a mix.
type part struct {
	lot    string
	kg     float64
	values map[int64]Current
}

// weight is the mass that carries a property: all of it, or the dry matter for
// a result on dry basis. It is false when the moisture is not known.
func (p part) weight(prop Property, moisture int64) (float64, bool) {
	if !prop.Dry {
		return p.kg, true
	}
	m, ok := p.values[moisture]
	return p.kg * (1 - min(m.Mean, 100)/100), ok
}

// forecast works out the value of a mix.
//
//	as received:  sum(kg x value) ÷ sum(kg)
//	dry basis:    sum(kg x (1 - moisture/100) x value) ÷ sum(kg x (1 - moisture/100))
func forecast(parts []part, limit Limit, prop Property, moisture int64) Finding {
	f := Finding{Property: prop, Limit: limit}
	sum, total := 0.0, 0.0
	for _, p := range parts {
		w, dry := p.weight(prop, moisture)
		v, ok := p.values[prop.ID]
		if !ok || !dry {
			f.Missing = add(f.Missing, p.lot)
			continue
		}
		sum, total = sum+w*v.Mean, total+w
	}
	f.Known = len(f.Missing) == 0 && total > 0
	f.Value = ratio(sum, total)
	return f
}
