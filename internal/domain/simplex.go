package domain

import (
	"math"
	"slices"
)

// row is one condition of a linear program: a·x is at most (op < 0), equal to
// (op = 0) or at least (op > 0) b.
type row struct {
	a  []float64
	op int
	b  float64
}

const tiny = 1e-9

// minimise finds x >= 0 with the smallest cost·x that meets every row. It is
// false when no x does. The method is the simplex tableau in two phases with
// the rule of Bland, which cannot run in circles.
func minimise(cost []float64, rows []row) ([]float64, bool) {
	n, m := len(cost), len(rows)
	real, width := n+m, n+2*m // variables and slacks, then the artificial ones
	t := make([][]float64, m)
	basis := make([]int, m)
	for i, r := range rows {
		sign := 1.0
		if r.b < 0 || r.b == 0 && r.op > 0 {
			sign = -1
		}
		op := int(sign) * r.op
		t[i] = make([]float64, width+1)
		for j, v := range r.a {
			t[i][j] = sign * v
		}
		t[i][width] = sign * r.b
		t[i][n+i] = float64(-op)
		if basis[i] = n + i; op >= 0 {
			basis[i] = real + i
			t[i][real+i] = 1
		}
	}
	first := make([]float64, width)
	for j := real; j < width; j++ {
		first[j] = 1
	}
	if improve(t, basis, first, width) > 1e-7 {
		return nil, false
	}
	for i := range basis {
		if basis[i] < real {
			continue
		}
		if j := slices.IndexFunc(t[i][:real], func(v float64) bool { return math.Abs(v) > tiny }); j >= 0 {
			pivot(t, basis, i, j)
		}
	}
	second := make([]float64, width)
	copy(second, cost)
	improve(t, basis, second, real)
	x := make([]float64, n)
	for i, j := range basis {
		if j < n {
			x[j] = max(t[i][width], 0)
		}
	}
	return x, true
}

// improve lowers the cost of the tableau as far as it goes, using the first
// columns only, and returns the cost.
func improve(t [][]float64, basis []int, cost []float64, columns int) float64 {
	last := len(cost)
	for range 20_000 {
		enter := -1
		for j := 0; j < columns && enter < 0; j++ {
			change := cost[j]
			for i := range t {
				change -= cost[basis[i]] * t[i][j]
			}
			if change < -tiny {
				enter = j
			}
		}
		if enter < 0 {
			break
		}
		leave, best := -1, 0.0
		for i := range t {
			if t[i][enter] <= tiny {
				continue
			}
			q := t[i][last] / t[i][enter]
			if leave < 0 || q < best-tiny || q < best+tiny && basis[i] < basis[leave] {
				leave, best = i, q
			}
		}
		if leave < 0 {
			break
		}
		pivot(t, basis, leave, enter)
	}
	total := 0.0
	for i := range t {
		total += cost[basis[i]] * t[i][last]
	}
	return total
}

func pivot(t [][]float64, basis []int, r, c int) {
	d := t[r][c]
	for j := range t[r] {
		t[r][j] /= d
	}
	for i := range t {
		if f := t[i][c]; i != r && f != 0 {
			for j := range t[i] {
				t[i][j] -= f * t[r][j]
			}
		}
	}
	basis[r] = c
}
