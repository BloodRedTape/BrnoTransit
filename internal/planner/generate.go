package planner

import (
	"context"
	"slices"
	"time"

	"brnotransport/internal/raptor"
)

type pool struct {
	rank  ranking
	js    []raptor.Journey
	alt   []bool
	bySet map[string]int
}

func newPool(rank ranking) *pool {
	return &pool{rank: rank, bySet: map[string]int{}}
}

func (p *pool) has(j raptor.Journey) bool {
	_, ok := p.bySet[tripSetKey(j)]
	return ok
}

func (p *pool) put(j raptor.Journey, alt bool) bool {
	if longestTransferWait(j) > maxTransferWait {
		return false
	}
	key := tripSetKey(j)
	if i, ok := p.bySet[key]; ok {
		if p.rank.betterOnSameTrips(j, p.js[i]) {
			p.js[i] = j
		}
		if !alt {
			p.alt[i] = false
		}
		return false
	}
	p.bySet[key] = len(p.js)
	p.js = append(p.js, j)
	p.alt = append(p.alt, alt)
	return true
}

func (p *pool) mains() []raptor.Journey {
	var out []raptor.Journey
	for i, j := range p.js {
		if !p.alt[i] {
			out = append(out, j)
		}
	}
	return out
}

func (p *pool) shown(alternatives bool, cutoff int32) []raptor.Journey {
	if alternatives {
		out := p.rank.front(p.mains())
		for i, j := range p.js {
			if p.alt[i] && j.Arr <= cutoff {
				out = append(out, j)
			}
		}
		return out
	}
	if p.rank.nearTolerance > 0 {
		return p.rank.front(collapseNear(p.js, p.alt, p.rank.nearTolerance))
	}
	return p.rank.front(p.mains())
}

func generate(ctx context.Context, tt *raptor.Timetable, sources, targets []int32, t0, window int32, base raptor.Options, wanted int, rank ranking) (*pool, error) {
	p := newPool(rank)
	limit := t0 + int32(maxFirstDeparture/time.Second)
	alts := &altSearch{
		tt: tt, sources: sources, targets: targets, limit: limit, base: base, pool: p,
		cutoff:      raptor.Infinity,
		tried:       map[string]bool{},
		maxSearches: altSearchesPerW * wanted,
		maxAdded:    altPer3Wanted * wanted / 3,
	}
	strict := func() []raptor.Journey { return p.shown(false, raptor.Infinity) }

	maxIterations := baseIterations + wanted
	maxIdle := idleIterationsFactor * maxIterations
	t := t0
	cutoff := int32(raptor.Infinity)
	var kept []raptor.Journey
	for iter, idle := 0, 0; iter < maxIterations && idle < maxIdle && len(kept) < wanted+maxExtra && t <= limit; {
		if len(kept) == 0 {
			idle++
		} else {
			iter++
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		js := tt.SearchWith(sources, targets, t, base)
		if len(js) == 0 {
			break
		}
		before := tripSetKeys(kept)
		next := int32(raptor.Infinity)
		for _, j := range js {
			j = alignInitialWalk(j)
			if dep := j.Legs[0].Dep; dep < next {
				next = dep
			}
			if j.Legs[0].Dep > limit || j.Arr > cutoff {
				continue
			}
			if !p.has(j) && len(strict()) >= wanted+maxExtra {
				continue
			}
			if p.put(j, false) {
				alts.expand(ctx, altNode{j: j, root: j}, false)
			}
		}
		hadNone := len(kept) == 0
		kept = strict()
		if hadNone && len(kept) > 0 {
			limit = earliestDeparture(kept) + window
			alts.limit = limit
		}
		added := false
		for _, j := range kept {
			if !before[tripSetKey(j)] {
				added = true
				break
			}
		}
		if len(kept) >= wanted {
			if cutoff != raptor.Infinity && !added {
				break
			}
			cutoff = latestArrival(kept)
		}
		if next < t {
			next = t
		}
		if next >= limit {
			break
		}
		t = next + 60
	}

	alts.cutoff = latestArrival(strict())
	for len(alts.queue) > 0 && alts.withinBudget() && ctx.Err() == nil {
		n := alts.queue[0]
		alts.queue = alts.queue[1:]
		alts.expand(ctx, n, true)
	}
	return p, nil
}

func longFinish(ctx context.Context, tt *raptor.Timetable, sources []int32, t0, until int32, o raptor.Options, worthIt func(raptor.Journey) bool, wanted int, rank ranking) []raptor.Journey {
	p := newPool(rank)
	limit := min(until, t0+int32(maxFirstDeparture/time.Second))
	t := t0
	for iter := 0; iter < baseIterations+wanted && len(p.js) < wanted+maxExtra && t <= limit && ctx.Err() == nil; iter++ {
		js := tt.SearchWith(sources, nil, t, o)
		if len(js) == 0 {
			break
		}
		next := int32(raptor.Infinity)
		for _, j := range js {
			j = alignInitialWalk(j)
			next = min(next, j.Legs[0].Dep)
			if worthIt(j) {
				p.put(j, false)
			}
		}
		t = max(next, t) + 60
	}
	return p.mains()
}

func earliestDeparture(js []raptor.Journey) int32 {
	first := int32(raptor.Infinity)
	for _, j := range js {
		first = min(first, j.Legs[0].Dep)
	}
	return first
}

func longestTransferWait(j raptor.Journey) int32 {
	var w int32
	for i := 1; i < len(j.Legs); i++ {
		w = max(w, j.Legs[i].Dep-j.Legs[i-1].Arr)
	}
	return w
}

func tripSetKeys(js []raptor.Journey) map[string]bool {
	out := make(map[string]bool, len(js))
	for _, j := range js {
		out[tripSetKey(j)] = true
	}
	return out
}

type altNode struct {
	j, root  raptor.Journey
	excluded map[int32]bool
}

type altSearch struct {
	tt               *raptor.Timetable
	sources, targets []int32
	limit, cutoff    int32
	base             raptor.Options
	pool             *pool
	tried            map[string]bool
	queue            []altNode
	searches, added  int
	maxSearches      int
	maxAdded         int
}

func (a *altSearch) withinBudget() bool {
	return a.searches < a.maxSearches && a.added < a.maxAdded
}

func (a *altSearch) expand(ctx context.Context, n altNode, budgeted bool) {
	rides := 0
	for _, l := range n.j.Legs {
		if l.Walk {
			continue
		}
		if rides++; rides == 1 {
			continue
		}
		if ctx.Err() != nil || (budgeted && !a.withinBudget()) {
			return
		}
		excluded := make(map[int32]bool, len(n.excluded)+1)
		for k := range n.excluded {
			excluded[k] = true
		}
		excluded[a.tt.Routes[l.Route].GTFSRoute] = true
		dep := n.j.Legs[0].Dep
		key := exclusionKey(dep, excluded)
		if a.tried[key] {
			continue
		}
		a.tried[key] = true
		if budgeted {
			a.searches++
		}
		arriveBy := min(a.cutoff, n.root.Arr+int32(altTolerance/time.Second))
		o := a.base
		o.MaxRides, o.ArriveBy, o.ExcludedLines = n.root.Rides(), arriveBy, excluded
		for _, j := range a.tt.SearchWith(a.sources, a.targets, dep, o) {
			j = alignInitialWalk(j)
			if j.Legs[0].Dep > a.limit || j.Arr > arriveBy {
				continue
			}
			if a.pool.has(j) {
				a.pool.put(j, true)
				continue
			}
			if budgeted && a.added >= a.maxAdded {
				break
			}
			a.pool.put(j, true)
			if budgeted {
				a.added++
			}
			a.queue = append(a.queue, altNode{j: j, root: n.root, excluded: excluded})
		}
	}
}

func collapseNear(js []raptor.Journey, alt []bool, tolerance int32) []raptor.Journey {
	order := make([]int, len(js))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return int(js[a].Arr - js[b].Arr) })
	used := make([]bool, len(js))
	var out []raptor.Journey
	for _, i := range order {
		if used[i] {
			continue
		}
		best, first, anchor := js[i], firstRide(js[i]), js[i].Arr
		hasMain := false
		for _, k := range order {
			if used[k] || firstRide(js[k]) != first || js[k].Arr > anchor+tolerance {
				continue
			}
			used[k] = true
			hasMain = hasMain || !alt[k]
			if calmer(js[k], best) {
				best = js[k]
			}
		}
		if hasMain {
			out = append(out, best)
		}
	}
	return out
}
