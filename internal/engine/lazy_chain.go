package engine

import (
	"math"
	"sort"
	"strings"

	"lazyoption/internal/domain"
)

// lazyChain wraps a read-only option chain slice and computes Black-Scholes Greeks
// on demand with per-contract memoization and warm-start IV propagation.
// It never mutates the caller's underlying slice.
type lazyChain struct {
	raw         []domain.OptionContract
	greeks      []domain.Greeks
	computed    []bool
	spot        float64
	tYears      float64
	r           float64
	disc        float64
	sqrtT       float64
	overwrite   bool
	lastIV      float64
	calls       []int
	puts        []int
	sortedBuilt bool
	evalCount   int
}

func newLazyChain(raw []domain.OptionContract, spot, tYears, r float64, overwrite bool) *lazyChain {
	if r <= 0 {
		r = DefaultRiskFreeRate
	}
	return &lazyChain{
		raw:       raw,
		greeks:    make([]domain.Greeks, len(raw)),
		computed:  make([]bool, len(raw)),
		spot:      spot,
		tYears:    tYears,
		r:         r,
		disc:      math.Exp(-r * tYears),
		sqrtT:     math.Sqrt(tYears),
		overwrite: overwrite,
		lastIV:    0.30,
	}
}

func (lc *lazyChain) greeksAt(idx int) domain.Greeks {
	if idx < 0 || idx >= len(lc.raw) {
		return domain.Greeks{}
	}
	if lc.computed[idx] {
		return lc.greeks[idx]
	}
	lc.computed[idx] = true

	c := lc.raw[idx]
	if !lc.overwrite && (c.Greeks.Delta != 0 || c.Greeks.MidIV != 0) {
		lc.greeks[idx] = c.Greeks
		return c.Greeks
	}

	lc.evalCount++
	g := computeContractGreeksFast(c, lc.spot, lc.tYears, lc.r, lc.disc, lc.sqrtT, lc.lastIV)
	if g.MidIV > 0 {
		lc.lastIV = g.MidIV
	}
	lc.greeks[idx] = g
	return g
}

func (lc *lazyChain) ensureSortedByRight() {
	if lc.sortedBuilt {
		return
	}
	lc.sortedBuilt = true
	for i, c := range lc.raw {
		if strings.EqualFold(c.OptionType, "put") {
			lc.puts = append(lc.puts, i)
		} else if strings.EqualFold(c.OptionType, "call") {
			lc.calls = append(lc.calls, i)
		}
	}
	sort.Slice(lc.calls, func(i, j int) bool {
		si, sj := lc.raw[lc.calls[i]].Strike, lc.raw[lc.calls[j]].Strike
		if si != sj {
			return si < sj
		}
		return lc.calls[i] < lc.calls[j]
	})
	sort.Slice(lc.puts, func(i, j int) bool {
		si, sj := lc.raw[lc.puts[i]].Strike, lc.raw[lc.puts[j]].Strike
		if si != sj {
			return si < sj
		}
		return lc.puts[i] < lc.puts[j]
	})
}

// effectiveAbsDelta returns |delta| for binary-search navigation.
// When IV inversion fails (Delta == 0 && MidIV == 0), it maps ITM contracts to 1.0
// and OTM contracts to 0.0 so monotonicity is preserved during search navigation.
// Final inclusion always checks inDeltaRange(lc.greeksAt(idx), minD, maxD).
func (lc *lazyChain) effectiveAbsDelta(idx int, isPut bool) float64 {
	g := lc.greeksAt(idx)
	if g.Delta != 0 || g.MidIV != 0 {
		return math.Abs(g.Delta)
	}
	discK := lc.raw[idx].Strike * lc.disc
	if isPut {
		if lc.spot < discK {
			return 1.0
		}
		return 0.0
	}
	if lc.spot > discK {
		return 1.0
	}
	return 0.0
}

// selectDeltaIndices returns indices into lc.raw matching right, filter, and [minD, maxD].
// Filters by right and predicate first (zero BS calls on filtered-out contracts), then uses
// strike-monotonic binary search with a 4-strike skew/noise expansion guard on large chains.
func (lc *lazyChain) selectDeltaIndices(
	right string,
	minD, maxD float64,
	filter func(domain.OptionContract) bool,
) []int {
	isPut := strings.EqualFold(right, "put")
	lc.ensureSortedByRight()

	src := lc.calls
	if isPut {
		src = lc.puts
	}
	if len(src) == 0 {
		return nil
	}

	elig := make([]int, 0, len(src))
	for _, idx := range src {
		if filter == nil || filter(lc.raw[idx]) {
			elig = append(elig, idx)
		}
	}
	if len(elig) == 0 {
		return nil
	}

	if len(elig) <= 24 || !lc.overwrite {
		var matches []int
		for _, idx := range elig {
			if inDeltaRange(lc.greeksAt(idx), minD, maxD) {
				matches = append(matches, idx)
			}
		}
		return matches
	}

	// Effective bounds for binary search when minD or maxD is 0 (unbounded).
	loBound := minD
	hiBound := maxD
	if hiBound <= 0 {
		hiBound = 1.0
	}

	var loIdx, hiIdx int
	if isPut {
		// Puts: ascending strike => |delta| increases monotonically (0 -> 1).
		loIdx = sort.Search(len(elig), func(i int) bool {
			return lc.effectiveAbsDelta(elig[i], true) >= loBound
		})
		hiIdx = sort.Search(len(elig), func(i int) bool {
			return lc.effectiveAbsDelta(elig[i], true) > hiBound
		})
	} else {
		// Calls: ascending strike => |delta| decreases monotonically (1 -> 0).
		loIdx = sort.Search(len(elig), func(i int) bool {
			return lc.effectiveAbsDelta(elig[i], false) <= hiBound
		})
		hiIdx = sort.Search(len(elig), func(i int) bool {
			return lc.effectiveAbsDelta(elig[i], false) < loBound
		})
	}
	if loIdx > hiIdx {
		loIdx, hiIdx = hiIdx, loIdx
	}

	var matches []int
	for i := loIdx; i < hiIdx; i++ {
		if inDeltaRange(lc.greeksAt(elig[i]), minD, maxD) {
			matches = append(matches, elig[i])
		}
	}

	const expandStopStreak = 4
	const expandMargin = 0.02

	// Expand left to guard against quote skew / non-monotonic noise.
	streak := 0
	for i := loIdx - 1; i >= 0; i-- {
		idx := elig[i]
		g := lc.greeksAt(idx)
		if inDeltaRange(g, minD, maxD) {
			matches = append(matches, idx)
			streak = 0
			continue
		}
		eff := lc.effectiveAbsDelta(idx, isPut)
		if eff < loBound-expandMargin || eff > hiBound+expandMargin {
			streak++
			if streak >= expandStopStreak {
				break
			}
		} else {
			streak = 0
		}
	}

	// Expand right to guard against quote skew / non-monotonic noise.
	streak = 0
	for i := hiIdx; i < len(elig); i++ {
		idx := elig[i]
		g := lc.greeksAt(idx)
		if inDeltaRange(g, minD, maxD) {
			matches = append(matches, idx)
			streak = 0
			continue
		}
		eff := lc.effectiveAbsDelta(idx, isPut)
		if eff < loBound-expandMargin || eff > hiBound+expandMargin {
			streak++
			if streak >= expandStopStreak {
				break
			}
		} else {
			streak = 0
		}
	}

	return matches
}
