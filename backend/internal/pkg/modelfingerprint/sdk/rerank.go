package lmfpd

import (
	"errors"
	"math"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
)

// Each detector owns its references. Only the most recent shortlist fit is
// retained. Concurrent readers share immutable fits and never cache a query.
type shortlist struct {
	references  []func() ([]*descriptor, error)
	transitions bool
	last        atomic.Pointer[shortlistFit]
}

var errShortlist = errors.New("invalid shortlist reference groups")

func newShortlist(packed [][]float64, transitions bool) *shortlist {
	s := &shortlist{transitions: transitions}
	for _, words := range packed {
		s.references = append(s.references, sync.OnceValues(func() ([]*descriptor, error) {
			return unpackGroups(words, transitions)
		}))
	}
	return s
}

// Each class contains a count followed by triples of length-prefixed answers.
func unpackGroups(words []float64, transitions bool) ([]*descriptor, error) {
	if len(words) == 0 || words[0] < 1 || words[0] > 1024 || math.Trunc(words[0]) != words[0] {
		return nil, errShortlist
	}
	groups := make([]*descriptor, int(words[0]))
	words = words[1:]
	var answers [3][]int
	for i := range groups {
		for j := range answers {
			if len(words) == 0 || words[0] < 80 || words[0] > float64(len(words)-1) || math.Trunc(words[0]) != words[0] {
				return nil, errShortlist
			}
			n := int(words[0])
			words = words[1:]
			answers[j] = slices.Grow(answers[j][:0], n)[:n]
			for k, x := range words[:n] {
				if x < 1 || x > 355 || float64(int(x)) != x {
					return nil, errShortlist
				}
				answers[j][k] = int(x)
			}
			words = words[n:]
		}
		groups[i] = describeGroup(answers[:], transitions)
	}
	if len(words) != 0 {
		return nil, errShortlist
	}
	return groups, nil
}

func (s *shortlist) adjust(scores []float64, answers [][]int) error {
	for _, answer := range answers {
		if len(answer) < 80 {
			return nil
		}
	}
	top := make([]int, len(scores))
	for i := range top {
		top[i] = i
	}
	sort.SliceStable(top, func(i, j int) bool { return scores[top[i]] > scores[top[j]] })
	top = top[:min(4, len(top))]
	if len(top) < 2 {
		return errShortlist
	}
	fit := s.last.Load()
	if fit == nil || !slices.Equal(top, fit.ids) {
		batches := make([][]*descriptor, len(top))
		errs := make([]error, len(top))
		var wg sync.WaitGroup
		for i, id := range top {
			wg.Add(1)
			go func() {
				defer wg.Done()
				batches[i], errs[i] = s.references[id]()
			}()
		}
		wg.Wait()
		counts := make([]int, len(top))
		for i, rows := range batches {
			if errs[i] != nil {
				return errs[i]
			}
			counts[i] = len(rows)
		}
		refs := slices.Concat(batches...)
		if len(refs) > 1024 {
			return errShortlist
		}
		fit = fitShortlist(top, counts, refs, s.transitions)
		s.last.Store(fit)
	}
	if fit.lower == nil {
		return nil
	}
	delta := fit.predict(describeGroup(answers, s.transitions))
	for i, id := range top {
		scores[id] += delta[i]
		if math.IsInf(scores[id], 0) || math.IsNaN(scores[id]) {
			return errNonFinite
		}
	}
	return nil
}

// Each feature block has three rows, except for the single row describing
// variation across the three answers. Rows are stored consecutively.
type descriptor [20][]float64

type fittedBlock struct {
	center, scale []float64
	pooled        [][]float64
	weight        float64
	radial        bool
}

func (b *fittedBlock) pool(values []float64) []float64 {
	width := len(b.center)
	rows := len(values) / width
	out, tmp := make([]float64, width), make([]float64, width)
	for i := range rows {
		var length float64
		for j, x := range values[i*width : (i+1)*width] {
			v := (x - b.center[j]) * b.scale[j]
			tmp[j] = v
			length += v * v
		}
		factor := 1 / (max(math.Sqrt(length), 1e-12) * float64(rows))
		for j, v := range tmp {
			out[j] += v * factor
		}
	}
	return out
}

func fitBlock(refs []*descriptor, index int, weights []float64) fittedBlock {
	rows := 3
	if index == 16 {
		rows = 1
	}
	width := len(refs[0][index]) / rows
	b := fittedBlock{center: make([]float64, width), scale: make([]float64, width)}
	var mass float64
	for i, r := range refs {
		mass += weights[i]
		for k := range rows {
			for j, v := range r[index][k*width : (k+1)*width] {
				b.center[j] += weights[i] * v
			}
		}
	}
	mass *= float64(rows)
	for j := range b.center {
		b.center[j] /= mass
	}
	for i, r := range refs {
		for k := range rows {
			for j, v := range r[index][k*width : (k+1)*width] {
				d := v - b.center[j]
				b.scale[j] += weights[i] * (d * d)
			}
		}
	}
	for j, z := range b.scale {
		sd := math.Sqrt(z / mass)
		b.scale[j] = 1
		if sd >= 1e-10 {
			b.scale[j] = 1 / sd
		}
	}
	b.pooled = make([][]float64, len(refs))
	for i, r := range refs {
		b.pooled[i] = b.pool(r[index])
	}
	return b
}

type shortlistFit struct {
	ids, counts                    []int
	blocks                         []fittedBlock
	weights, roots, centers, norms []float64
	grand                          float64
	lower                          [][]float64
}

func kernelValue(linear, local, left, right float64) float64 {
	return .75*linear + .25*math.Exp(-max(0, left+right-2*local))
}

// The reference-only center and Cholesky factor are independent of the query.
func fitShortlist(ids, counts []int, refs []*descriptor, transitions bool) *shortlistFit {
	n := len(refs)
	f := &shortlistFit{ids: slices.Clone(ids), counts: counts, centers: make([]float64, n), norms: make([]float64, n)}
	var normalization []float64
	for _, c := range counts {
		w := 1 / float64(c)
		for range c {
			f.weights = append(f.weights, w)
			f.roots = append(f.roots, math.Sqrt(w))
			if transitions {
				normalization = append(normalization, w)
			} else {
				normalization = append(normalization, 1)
			}
		}
	}
	linear, local := make([]float64, n*n), make([]float64, n*n)
	contextBlocks := 7
	if transitions {
		contextBlocks = 10
	}
	for index := range 10 + contextBlocks {
		block := fitBlock(refs, index, normalization)
		target := linear
		switch {
		case index < 5:
			block.weight = .6 * [5]float64{.48, .12, .1, .1, .2}[index]
		case index >= 10 && index <= 14:
			block.weight = .2
			block.radial = true
			target = local
		default:
			block.weight = .4 / float64(contextBlocks)
		}
		for i, x := range block.pooled {
			for j, y := range block.pooled[:i+1] {
				target[i*n+j] += block.weight * dot(x, y)
			}
		}
		f.blocks = append(f.blocks, block)
	}
	matrix := make([][]float64, n)
	for i := range n {
		matrix[i] = linear[i*n : (i+1)*n]
		f.norms[i] = local[i*n+i]
		for j := 0; j <= i; j++ {
			v := kernelValue(matrix[i][j], local[i*n+j], f.norms[i], f.norms[j])
			matrix[i][j], matrix[j][i] = v, v
		}
	}
	classes := float64(len(ids))
	for i, row := range matrix {
		f.centers[i] = dot(row, f.weights) / classes
	}
	f.grand = dot(f.centers, f.weights) / classes
	var trace float64
	for i, row := range matrix {
		for j := 0; j <= i; j++ {
			row[j] = (row[j] - f.centers[i] - f.centers[j] + f.grand) * f.roots[i] * f.roots[j]
		}
		trace += row[i]
	}
	penalty := .1 * trace / float64(n)
	for i, row := range matrix {
		row[i] += penalty
		for j := 0; j <= i; j++ {
			v := row[j] - dot(row[:j], matrix[j][:j])
			if i == j {
				if v <= 0 {
					return f
				}
				row[j] = math.Sqrt(v)
			} else {
				row[j] = v / matrix[j][j]
			}
		}
	}
	f.lower = matrix
	return f
}

func (f *shortlistFit) predict(q *descriptor) []float64 {
	n := len(f.weights)
	linear, local := make([]float64, n), make([]float64, n)
	var norm float64
	for k, b := range f.blocks {
		a := b.pool(q[k])
		target := linear
		if b.radial {
			target = local
			norm += b.weight * dot(a, a)
		}
		for j, p := range b.pooled {
			target[j] += b.weight * dot(a, p)
		}
	}
	for i, v := range linear {
		linear[i] = kernelValue(v, local[i], norm, f.norms[i])
	}
	center := dot(linear, f.weights) / float64(len(f.ids))
	rhs := linear
	for i, row := range f.lower {
		v := (rhs[i] - center - f.centers[i] + f.grand) * f.roots[i]
		rhs[i] = (v - dot(row[:i], rhs[:i])) / row[i]
	}
	for i := n - 1; i >= 0; i-- {
		rhs[i] /= f.lower[i][i]
		for j := 0; j < i; j++ {
			rhs[j] -= f.lower[i][j] * rhs[i]
		}
	}
	out := make([]float64, len(f.counts))
	start := 0
	for i, c := range f.counts {
		out[i] = dot(rhs[start:start+c], f.roots[start:start+c])
		start += c
	}
	return out
}
