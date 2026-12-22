package lmfpd

import "math"

// Feature order follows sdk/rust/src/rerank/sequence.rs. A group always
// contains three answers; each answer contributes one row to each block.
func describeGroup(answers [][]int, transitions bool) *descriptor {
	var out descriptor
	var descriptions [3][]float64
	for i, x := range answers {
		v := series(len(x), func(j int) float64 { return float64(x[j]) })
		descriptions[i] = describeContext(v)
		occ := occurrencesOf(x)
		rank, mid := occ.ranks(x)
		parts := [][]float64{
			hellingerFeature(countNumbers(x)), orderedBlockFeature(x), positionKernel(x), sequenceFeatures(x),
			occ.recurrence(), directions(v), rankFeatures(rank), occ.coverage(v), placement(x), arithmetic(x),
			motion(v, mid), neighborhood(v), occ.novelty(), variation(v), summary(v),
		}
		for j, row := range parts {
			out[j] = append(out[j], row...)
		}
		if transitions {
			for j, row := range transitionFeatures(x) {
				out[17+j] = append(out[17+j], row...)
			}
		}
	}
	for _, pair := range [][2]int{{0, 1}, {0, 2}, {1, 2}} {
		out[15] = append(out[15], overlap(answers[pair[0]], answers[pair[1]])...)
	}
	out[16] = series(len(descriptions[0]), func(i int) float64 {
		return stddev([]float64{descriptions[0][i], descriptions[1][i], descriptions[2][i]})
	})
	return &out
}

func series(n int, f func(int) float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = f(i)
	}
	return out
}

func indicator(ok bool) float64 {
	if ok {
		return 1
	}
	return 0
}

func stddev(x []float64) float64 {
	m := mean(x)
	var v float64
	for _, a := range x {
		v += (a - m) * (a - m)
	}
	return math.Sqrt(v / float64(len(x)))
}

func differences(x []float64) []float64 {
	return series(len(x)-1, func(i int) float64 { return x[i+1] - x[i] })
}

func reversals(d []float64) []float64 {
	return series(len(d)-1, func(i int) float64 { return indicator(d[i]*d[i+1] < 0) })
}

func average(n int, f func(int) float64) float64 {
	var s float64
	for i := range n {
		s += f(i)
	}
	return s / float64(max(n, 1))
}

type occurrences struct {
	n, firstRepeat     int
	count, first, last [356]int
	distinct           []int
	gaps               []float64
	quarter            [4]float64
}

func occurrencesOf(x []int) *occurrences {
	o := &occurrences{n: len(x), firstRepeat: len(x)}
	for i, v := range x {
		if o.count[v] == 0 {
			o.first[v] = i
		} else {
			o.firstRepeat = min(o.firstRepeat, i)
			o.quarter[4*i/len(x)]++
			o.gaps = append(o.gaps, float64(i-o.last[v])/float64(len(x)))
		}
		o.count[v]++
		o.last[v] = i
	}
	for v, c := range o.count {
		if c > 0 {
			o.distinct = append(o.distinct, v)
		}
	}
	return o
}

func (o *occurrences) ranks(x []int) ([]float64, []float64) {
	var below, seen [356]int
	for i := 1; i < len(below); i++ {
		below[i] = below[i-1] + o.count[i-1]
	}
	rank, mid := make([]float64, len(x)), make([]float64, len(x))
	for i, v := range x {
		mid[i] = (float64(below[v]) + .5*float64(o.count[v])) / float64(len(x))
		rank[i] = (float64(below[v]+seen[v]) + .5) / float64(len(x))
		seen[v]++
	}
	return rank, mid
}

func (o *occurrences) recurrence() []float64 {
	n := float64(o.n)
	out := []float64{float64(len(o.gaps)) / n, float64(o.firstRepeat) / n}
	var hist [4]float64
	pairs := 0
	for _, v := range o.distinct {
		c := o.count[v]
		hist[min(c, 4)-1]++
		pairs += c * (c - 1)
	}
	for _, a := range [][4]float64{hist, o.quarter} {
		for _, v := range a {
			out = append(out, v/n)
		}
	}
	for _, t := range []float64{.05, .1, .25, .5, .75, 1} {
		var c float64
		for _, g := range o.gaps {
			c += indicator(g <= t)
		}
		out = append(out, c/n)
	}
	gap := 0.
	if len(o.gaps) > 0 {
		gap = mean(o.gaps)
	}
	return append(out, gap, float64(pairs)/n)
}

func (o *occurrences) coverage(x []float64) []float64 {
	n := o.n
	k := float64(len(o.distinct))
	var out []float64
	for _, f := range []float64{.125, .25, .5, .75} {
		m := int(math.RoundToEven(f * float64(n)))
		used, repeated, hits := 0., 0., 0
		for _, v := range o.distinct {
			if o.first[v] < m {
				used++
				repeated += indicator(o.count[v] > 1)
				hits += o.count[v]
			}
		}
		out = append(out, used/k, repeated/k, float64(hits-m)/float64(n-m),
			fraction(m, func(i int) bool { return int(x[i])%5 == 0 }), fraction(m, func(i int) bool { return int(x[i])%10 == 0 }),
			stddev(x[:m]), fraction(m, func(i int) bool { return x[i] < 100 }))
	}
	for _, shift := range []int{0, 8, 16, 32} {
		var bins [13]float64
		for _, v := range x {
			bins[(int(v)+shift)/32]++
		}
		used := make([]float64, 0, len(bins))
		largest := 0.
		for _, v := range bins {
			if v > 0 {
				used = append(used, v)
				largest = max(largest, v)
			}
		}
		d := average(len(used)-1, func(i int) float64 { return math.Abs(used[i+1] - used[i]) })
		out = append(out, stddev(used), d, largest/float64(n))
	}
	return out
}

func (o *occurrences) novelty() []float64 {
	n := float64(o.n)
	k := float64(len(o.distinct))
	var out []float64
	for eighth := 1; eighth <= 7; eighth++ {
		m := int(math.RoundToEven(n * float64(eighth) / 8))
		front, end, repeats, late, both, expected := 0., 0., 0., 0., 0., 0.
		for _, v := range o.distinct {
			p, q := o.first[v] < m, o.last[v] >= o.n-m
			front += indicator(p)
			end += indicator(q)
			repeats += indicator(p && o.count[v] > 1)
			late += indicator(q && o.count[v] > 1)
			both += indicator(p && q)
			// Chance of missing every copy in the first m positions of a permutation.
			miss := 1.
			for i := range o.count[v] {
				miss = miss * float64(max(0, o.n-m-i)) / float64(o.n-i)
			}
			expected += 1 - miss
		}
		out = append(out, (front-expected)/n, (end-expected)/n, repeats/k, late/k, both/k, (front-repeats)/k)
	}
	for _, repeated := range []bool{false, true} {
		var totals [6]float64
		for _, v := range o.distinct {
			if (o.count[v] > 1) != repeated {
				continue
			}
			t, u := float64(o.first[v])/n, float64(v-178)
			for j, a := range [6]float64{1, math.Abs(u), indicator(v%5 == 0), t, (t - .5) * (t - .5), u * t} {
				totals[j] += a
			}
		}
		for _, v := range totals {
			out = append(out, v/n)
		}
	}
	return out
}

func directions(x []float64) []float64 {
	d := differences(x)
	a := series(len(d), func(i int) float64 { return math.Abs(d[i]) })
	t := reversals(d)
	var out []float64
	for _, w := range []int{2, 3, 4, 6, 9} {
		runs := series(len(t)-w+1, func(i int) float64 { return mean(t[i : i+w]) })
		all := fraction(len(runs), func(i int) bool { return runs[i] == 1 })
		out = append(out, all, all-math.Pow(mean(t), float64(w)), fraction(len(runs), func(i int) bool { return runs[i] == 0 }), stddev(runs))
	}
	m := mean(a)
	for _, lag := range []int{1, 2, 3, 4, 6, 8} {
		n := len(d) - lag
		out = append(out, average(n, func(i int) float64 { return float64(sign(int(d[i])) * sign(int(d[i+lag]))) }),
			average(n, func(i int) float64 { return (a[i] - m) * (a[i+lag] - m) }))
	}
	for _, bin := range [][2]float64{{0, 50}, {50, 100}, {100, 200}, {200, 356}} {
		hits, turns, small, close := 0., 0., 0., 0.
		for i, v := range t {
			if a[i] >= bin[0] && a[i] < bin[1] {
				hits++
				turns += v
				small += indicator(a[i+1] < bin[1])
				close += indicator(math.Abs(x[i+2]-x[i]) <= 20)
			}
		}
		out = append(out, (turns+.5)/(hits+1), small/float64(len(t)), close/float64(len(t)))
	}
	return out
}

func rankFeatures(v []float64) []float64 {
	var out []float64
	for _, lag := range []int{1, 2, 3, 4, 5, 8, 10, 16} {
		n := len(v) - lag
		d := series(n, func(i int) float64 { return math.Abs(v[i] - v[i+lag]) })
		out = append(out, mean(d), stddev(d), fraction(n, func(i int) bool { return d[i] < .05 }),
			fraction(n, func(i int) bool { return d[i] > .5 }), fraction(n, func(i int) bool { return d[i] > .8 }))
	}
	for _, w := range []int{4, 8, 16, 32} {
		n := len(v) - w + 1
		means, ranges, devs := make([]float64, n), make([]float64, n), make([]float64, n)
		for i := range n {
			z := v[i : i+w]
			lo, hi := 1., 0.
			for _, a := range z {
				lo = min(lo, a)
				hi = max(hi, a)
			}
			means[i], ranges[i], devs[i] = mean(z), hi-lo, stddev(z)
		}
		out = append(out, stddev(means), mean(ranges), stddev(devs), stddev(ranges))
	}
	return out
}

func placement(x []int) []float64 {
	out := make([]float64, 712)
	for i, v := range x {
		t := 2*float64(i)/float64(len(x)-1) - 1
		out[v] += t
		out[356+v] += 1.5*t*t - .5
	}
	return out
}

func arithmetic(x []int) []float64 {
	n := len(x)
	delta := make([]int, n-1)
	for i := range delta {
		delta[i] = abs(x[i+1] - x[i])
	}
	var out []float64
	for _, m := range []int{2, 3, 5, 7, 10, 20, 25, 50, 100} {
		out = append(out, fraction(n-1, func(i int) bool { return delta[i]%m == 0 }),
			fraction(n-1, func(i int) bool { return (x[i]+x[i+1])%m == 0 }),
			fraction(n, func(i int) bool { return x[i]%m == 0 }),
			fraction(n-2, func(i int) bool { return abs(delta[i]-delta[i+1])%m == 0 }))
	}
	for _, lag := range []int{1, 2, 3, 5, 10} {
		for _, m := range []int{10, 100} {
			out = append(out, fraction(n-lag, func(i int) bool { return x[i]/m == x[i+lag]/m }))
		}
		for _, m := range []int{10, 100} {
			out = append(out, fraction(n-lag, func(i int) bool { return x[i]%m == x[i+lag]%m }))
		}
	}
	return out
}

func motion(x, mid []float64) []float64 {
	scaled := series(len(x), func(i int) float64 { return (x[i] - 1) / 354 })
	n := len(x) - 2
	var out []float64
	for _, v := range [][]float64{mid, scaled} {
		d := differences(v)
		turns := reversals(d)
		r := series(n, func(i int) float64 {
			if d[i] > 0 {
				return turns[i] - v[i+1]
			}
			return turns[i] - (1 - v[i+1])
		})
		s := series(n, func(i int) float64 { b := v[i+1]; return math.Abs(d[i+1]) - (.5 - b + b*b) })
		for _, z := range [][]float64{r, s} {
			out = append(out, mean(z), stddev(z),
				average(n, func(i int) float64 { return z[i] * math.Abs(d[i]) }),
				average(n, func(i int) float64 { return z[i] * math.Abs(v[i+1]-.5) }),
				average(n, func(i int) float64 { return z[i] * indicator(d[i] > 0) }),
				average(n, func(i int) float64 { return z[i] * v[i+1] }),
				average(n, func(i int) float64 { return z[i] * indicator(math.Abs(d[i]) < .25) }))
		}
		out = append(out, fraction(n, func(i int) bool { return math.Abs(v[i+2]-v[i]) < math.Abs(d[i]) }),
			average(n, func(i int) float64 {
				if d[i] == 0 {
					return 0
				}
				return (v[i] - v[i+2]) * math.Copysign(1, d[i])
			}),
			average(n, func(i int) float64 { return turns[i] * math.Abs(d[i+1]) }),
			average(n, func(i int) float64 { return (1 - turns[i]) * math.Abs(d[i+1]) }),
			average(n, func(i int) float64 { return math.Abs(d[i+1] + d[i]) }),
			average(n, func(i int) float64 { return math.Abs(d[i+1]) - math.Abs(d[i])*turns[i] }))
		for _, lag := range []int{1, 2, 3, 5, 10} {
			for _, pair := range [][2][]float64{{r, r}, {s, s}, {s, r}} {
				out = append(out, dot(pair[0][lag:], pair[1][:n-lag])/float64(n-lag))
			}
		}
	}
	return out
}

func neighborhood(x []float64) []float64 {
	var out []float64
	for _, w := range []int{3, 6, 12, 24, 48} {
		var stats [11]float64
		ranks := make([]float64, len(x)-w)
		for i := range ranks {
			prev, y := x[i:i+w], x[i+w]
			lo, hi, below, seen := y, 356-y, 0, false
			for _, v := range prev {
				switch {
				case v < y:
					lo = min(lo, y-v)
					below++
				case v > y:
					hi = min(hi, v-y)
				default:
					seen = true
				}
			}
			rank := float64(below) / float64(w)
			ranks[i] = rank
			p := lo / (lo + hi)
			dev := math.Abs(y-mean(prev)) / max(stddev(prev), 1)
			for j, v := range [11]float64{indicator(rank == 0), indicator(rank == 1), math.Abs(rank - .5), math.Abs(p - .5),
				indicator(p < .1), indicator(p > .9), (lo + hi) * float64(w) / 355, min(lo, hi) * float64(w) / 355,
				indicator(seen), dev, indicator(dev > 1)} {
				stats[j] += v
			}
		}
		out = append(out, stddev(ranks))
		for _, v := range stats {
			out = append(out, v/float64(len(ranks)))
		}
	}
	return out
}

func variation(x []float64) []float64 {
	var out []float64
	for _, w := range []int{16, 48} {
		n := (len(x)-w)/4 + 1
		var columns [7][]float64
		for j := range columns {
			columns[j] = make([]float64, n)
		}
		for i := range n {
			z := x[4*i : 4*i+w]
			var jump, small, turn, round, low, edge float64
			for j, v := range z {
				if j > 0 {
					d := math.Abs(v - z[j-1])
					jump += d
					small += indicator(d <= 20)
				}
				if j > 1 {
					turn += indicator((v-z[j-1])*(z[j-1]-z[j-2]) < 0)
				}
				round += indicator(int(v)%5 == 0)
				low += indicator(v < 100)
				edge += indicator(v <= 22 || v >= 334)
			}
			for j, v := range [7]float64{stddev(z), jump / float64(w-1), small / float64(w-1), turn / float64(w-2),
				round / float64(w), low / float64(w), edge / float64(w)} {
				columns[j][i] = v
			}
		}
		for i, c := range columns {
			m := mean(c)
			out = append(out, m, stddev(c), c[n-1]-c[0], mean(c[n/2:])-mean(c[:n/2]))
			for _, b := range columns[i+1:] {
				u := mean(b)
				var cov float64
				for j, v := range c {
					cov += (v - m) * (b[j] - u)
				}
				out = append(out, cov/float64(n-1))
			}
		}
	}
	return out
}

func transitionFeatures(x []int) [3][]float64 {
	bins := make([]int, len(x))
	for i, v := range x {
		bins[i] = (v - 1) / 71
	}
	pairs, triples, moves := make([]float64, 100), make([]float64, 125), make([]float64, 24)
	for lag := 2; lag <= 5; lag++ {
		for i := lag; i < len(x); i++ {
			pairs[25*(lag-2)+5*bins[i-lag]+bins[i]] += 1 / float64(len(x)-lag)
		}
	}
	weight := 1 / float64(len(x)-2)
	for i := 2; i < len(x); i++ {
		triples[25*bins[i-2]+5*bins[i-1]+bins[i]] += weight
		a, b := x[i-1]-x[i-2], x[i]-x[i-1]
		index := 6*(abs(a)*4/355) + abs(b)*3/355
		if a*b < 0 {
			index += 3
		}
		moves[index] += weight
	}
	return [3][]float64{pairs, triples, moves}
}

func summary(x []float64) []float64 {
	n := len(x)
	u := series(n, func(i int) float64 { return (x[i] - 178) / 177 })
	q := series(n, func(i int) float64 { return math.Abs(u[i]) })
	d := differences(x)
	t := reversals(d)
	return []float64{mean(u), stddev(u), mean(q),
		average(n, func(i int) float64 { return q[i] * q[i] * q[i] }),
		average(n, func(i int) float64 { v := q[i] * q[i] * q[i]; return v * v }),
		fraction(n, func(i int) bool { return q[i] > .75 }), fraction(n, func(i int) bool { return q[i] > .9 }),
		fraction(n, func(i int) bool { return int(x[i])%2 == 1 }), fraction(n, func(i int) bool { return int(x[i])%5 == 0 }),
		fraction(n, func(i int) bool { return int(x[i])%10 == 0 }), mean(t),
		fraction(len(t)-1, func(i int) bool { return t[i]*t[i+1] > 0 }),
		average(n-1, func(i int) float64 { return math.Abs(d[i]) }) / 355,
		fraction(n-1, func(i int) bool { return math.Abs(d[i]) <= 20 }),
		fraction(n-1, func(i int) bool { return math.Abs(d[i]) > 200 }),
		fraction(n-1, func(i int) bool { return math.Abs(d[i]) > 280 })}
}
