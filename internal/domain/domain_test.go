package domain

import (
	"math"
	"math/rand"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func ptr(v float64) *float64 { return &v }

func TestMinimise(t *testing.T) {
	// Two lots at 4 and 10 per kg with 2 % and 5 % oil. 4 % oil needs 2/3 of
	// the better one.
	x, ok := minimise([]float64{4, 10}, []row{
		{[]float64{1, 1}, 0, 1},
		{[]float64{2 - 4, 5 - 4}, 1, 0},
	})
	if !ok || !near(x[0], 1.0/3) || !near(x[1], 2.0/3) {
		t.Fatalf("got %v %v", x, ok)
	}
	if _, ok := minimise([]float64{1, 1}, []row{{[]float64{1, 1}, 0, 1}, {[]float64{1, 0}, -1, 0.3}, {[]float64{0, 1}, -1, 0.3}}); ok {
		t.Fatal("0.3 + 0.3 cannot make 1")
	}
	// The same condition twice must not disturb the result.
	x, ok = minimise([]float64{2, 1}, []row{{[]float64{1, 1}, 0, 1}, {[]float64{1, 1}, 0, 1}, {[]float64{1, 0}, 1, 0.25}})
	if !ok || !near(x[0], 0.25) || !near(x[1], 0.75) {
		t.Fatalf("got %v %v", x, ok)
	}
}

// TestMinimiseAgainstGrid compares random mixes of three lots with a search
// over all mixes in steps of 1 %.
func TestMinimiseAgainstGrid(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for n := range 300 {
		cost := []float64{r.Float64() * 10, r.Float64() * 10, r.Float64() * 10}
		value := []float64{r.Float64() * 5, r.Float64() * 5, r.Float64() * 5}
		low, high, most := r.Float64()*3, 2+r.Float64()*3, 0.3+r.Float64()*0.7
		x, ok := minimise(cost, []row{
			{[]float64{1, 1, 1}, 0, 1},
			{[]float64{value[0] - low, value[1] - low, value[2] - low}, 1, 0},
			{[]float64{value[0] - high, value[1] - high, value[2] - high}, -1, 0},
			{[]float64{1, 0, 0}, -1, most},
			{[]float64{0, 1, 0}, -1, most},
			{[]float64{0, 0, 1}, -1, most},
		})
		grid := math.Inf(1)
		for i := 0; i <= 100; i++ {
			for j := 0; i+j <= 100; j++ {
				a, b := float64(i)/100, float64(j)/100
				c := 1 - a - b
				v := a*value[0] + b*value[1] + c*value[2]
				if v >= low && v <= high && max(a, b, c) <= most {
					grid = min(grid, a*cost[0]+b*cost[1]+c*cost[2])
				}
			}
		}
		if !ok {
			if !math.IsInf(grid, 1) {
				t.Fatalf("case %d: a mix exists but was not found", n)
			}
			continue
		}
		v := x[0]*value[0] + x[1]*value[1] + x[2]*value[2]
		if !near(x[0]+x[1]+x[2], 1) || v < low-1e-6 || v > high+1e-6 || max(x[0], x[1], x[2]) > most+1e-6 {
			t.Fatalf("case %d: %v breaks a limit", n, x)
		}
		if got := x[0]*cost[0] + x[1]*cost[1] + x[2]*cost[2]; got > grid+1e-6 {
			t.Fatalf("case %d: cost %g, the grid has %g", n, got, grid)
		}
	}
}

func TestStats(t *testing.T) {
	mean, cv := stats([]float64{9, 10, 11})
	if !near(mean, 10) || !near(cv, 10) {
		t.Fatalf("got %g, %g", mean, cv)
	}
	if mean, cv = stats([]float64{0, 0}); mean != 0 || cv != 0 {
		t.Fatalf("got %g, %g", mean, cv)
	}
}

func TestForecast(t *testing.T) {
	const water, oil = 1, 2
	parts := []part{
		{"A", 60, map[int64]Current{water: {Mean: 10}, oil: {Mean: 3}}},
		{"B", 40, map[int64]Current{water: {Mean: 5}, oil: {Mean: 8}}},
	}
	prop := Property{Name: "Oil"}
	prop.ID = oil
	if f := forecast(parts, Limit{}, prop, water); !f.Known || !near(f.Value, 5) {
		t.Fatalf("as received: %+v", f)
	}
	prop.Dry = true
	// Dry matter: 54 kg and 38 kg.
	if f := forecast(parts, Limit{}, prop, water); !near(f.Value, (54*3.0+38*8.0)/92) {
		t.Fatalf("dry basis: %+v", f)
	}
	delete(parts[1].values, water)
	if f := forecast(parts, Limit{}, prop, water); f.Known || len(f.Missing) != 1 {
		t.Fatalf("without moisture: %+v", f)
	}
}

func TestAssess(t *testing.T) {
	grades := []Grade{
		{Code: "A", Limits: []Limit{{PropertyID: 1, Max: ptr(10)}, {PropertyID: 2, Min: ptr(3)}}},
		{Code: "B", Limits: []Limit{{PropertyID: 1, Max: ptr(12)}}},
		{Code: "C"},
	}
	v := assess(grades, map[int64]Current{1: {Mean: 10}}, nil)
	if v[0].Pass() || !v[0].Possible() || !v[1].Pass() || v[2].Pass() {
		t.Fatalf("got %+v", v)
	}
	if g, ok := best(v); !ok || g.Code != "B" {
		t.Fatalf("best is %q", g.Code)
	}
	v = assess(grades, map[int64]Current{1: {Mean: 10.5}}, nil)
	if v[0].Possible() {
		t.Fatal("grade A is out of reach at 10.5")
	}
}
