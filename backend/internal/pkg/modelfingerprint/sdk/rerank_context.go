package lmfpd

import (
	"math"
	"slices"
)

func shape(x []float64) []float64 {
	var seen [356]bool
	n := len(x)
	a := differences(x)
	t := reversals(a)
	for i := range a {
		a[i] = math.Abs(a[i])
	}
	return []float64{mean(x), stddev(x), fraction(n, func(i int) bool { return x[i] <= 22 }),
		fraction(n, func(i int) bool { return x[i] >= 334 }), fraction(n, func(i int) bool { return x[i] < 100 }),
		fraction(n, func(i int) bool { return int(x[i])%2 == 1 }), fraction(n, func(i int) bool { return int(x[i])%10 == 0 }),
		fraction(n, func(i int) bool { return int(x[i])%10 == 5 }),
		fraction(n, func(i int) bool { v := int(x[i]); old := seen[v]; seen[v] = true; return old }),
		mean(a), stddev(a), fraction(n-1, func(i int) bool { return a[i] <= 20 }),
		fraction(n-1, func(i int) bool { return a[i] >= 200 }), fraction(n-1, func(i int) bool { return a[i] >= 280 }), mean(t),
		fraction(n-3, func(i int) bool { return t[i]*t[i+1] > 0 }),
		fraction(n-1, func(i int) bool { return int(a[i])%10 == 0 }), fraction(n-1, func(i int) bool { return int(a[i])%2 == 0 })}
}

func describeContext(x []float64) []float64 {
	out := shape(x)
	n := len(x)
	sorted := slices.Clone(x)
	slices.Sort(sorted)
	for _, q := range []float64{.01, .025, .05, .10, .25, .50, .75, .90, .95, .975, .99} {
		p := float64(n-1) * q
		a := sorted[int(p)]
		out = append(out, a+(p-math.Floor(p))*(sorted[int(math.Ceil(p))]-a))
	}
	for _, k := range []float64{5, 10, 20, 40, 80} {
		out = append(out, fraction(n, func(i int) bool { return x[i] <= k }), fraction(n, func(i int) bool { return x[i] > 355-k }))
	}
	out = append(out, stddev(x), average(n, func(i int) float64 { return math.Abs(x[i] - 178) }),
		average(n, func(i int) float64 { q := x[i] - 178; return q * q * q * q }))
	var window [33]float64
	for _, w := range []int{2, 4, 8, 16, 32} {
		nearest, means := make([]float64, n-w), make([]float64, n-w)
		var small, large, spread float64
		for i := range nearest {
			z := x[i : i+w+1]
			nearest[i] = 50
			for _, v := range z[:w] {
				nearest[i] = min(nearest[i], math.Abs(v-z[w]))
			}
			means[i] = mean(z)
			spread += stddev(z)
			copy(window[:], z)
			slices.Sort(window[:w+1])
			lo, hi := 355., 0.
			for j := range w {
				gap := window[j+1] - window[j]
				lo = min(lo, gap)
				hi = max(hi, gap)
			}
			small += lo
			large += hi
		}
		m := float64(n - w)
		out = append(out, mean(nearest), stddev(nearest), fraction(n-w, func(i int) bool { return nearest[i] <= 2 }),
			fraction(n-w, func(i int) bool { return nearest[i] <= 10 }), fraction(n-w, func(i int) bool { return nearest[i] <= 20 }),
			small/m, large/m, spread/m, stddev(means))
	}
	a, b, c := 32, 96, n-64
	if n < 163 {
		cut := func(i int) int { return i*(n/4) + min(i, n%4) }
		a, b, c = cut(1), cut(2), cut(3)
	}
	for _, pair := range [][2][]float64{{x[:a], x[c:]}, {x[a:b], x[b:c]}} {
		l, r := shape(pair[0]), shape(pair[1])
		for j, v := range l {
			out = append(out, v-r[j])
		}
	}
	return out
}

func overlap(a, b []int) []float64 {
	var out []float64
	for _, k := range []int{16, 48, 96, 160, 999} {
		u, v := a[:min(k, len(a))], b[:min(k, len(b))]
		n := min(len(u), len(v))
		var left, right [356]int
		for _, x := range u {
			left[x]++
		}
		for _, x := range v {
			right[x]++
		}
		prod, shared, both, either := 0, 0, 0, 0
		for j, l := range left {
			r := right[j]
			prod += l * r
			shared += min(l, r)
			if l > 0 && r > 0 {
				both++
			}
			if l+r > 0 {
				either++
			}
		}
		out = append(out, fraction(n, func(i int) bool { return u[i] == v[i] }), fraction(n, func(i int) bool { return abs(u[i]-v[i]) <= 20 }),
			float64(prod)/float64(len(u)*len(v)), float64(shared)/float64(n), float64(both)/float64(either))
	}
	return out
}
