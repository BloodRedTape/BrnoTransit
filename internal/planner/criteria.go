package planner

import (
	"slices"

	"brnotransport/internal/model"
	"brnotransport/internal/raptor"
)

type Criterion string

const (
	Fastest  Criterion = "fastest"
	Shortest Criterion = "shortest"
)

var Criteria = []Criterion{Fastest, Shortest}

func ParseCriterion(s string) Criterion {
	for _, c := range Criteria {
		if string(c) == s {
			return c
		}
	}
	return Fastest
}

func (c Criterion) Label() string {
	if c == Shortest {
		return "Shortest trip"
	}
	return "Fastest arrival"
}

func (c Criterion) ShortLabel() string {
	if c == Shortest {
		return "Shortest"
	}
	return "Fastest"
}

type ranking struct {
	betterOnSameTrips func(a, b raptor.Journey) bool
	dominates         func(a, b raptor.Journey) bool
	pruneMerged       func(js []raptor.Journey, alternatives bool) []raptor.Journey
	less              func(a, b model.Journey) int
	nearTolerance     int32
}

func (r ranking) front(js []raptor.Journey) []raptor.Journey {
	if r.dominates == nil {
		return js
	}
	return paretoFront(js, r.dominates)
}

func (c Criterion) ranking() ranking {
	if c == Shortest {
		return ranking{
			betterOnSameTrips: shortestOnSameTrips,
			dominates:         leavesLaterArrivesSooner,
			pruneMerged: func(js []raptor.Journey, alternatives bool) []raptor.Journey {
				if alternatives {
					return dropDetours(js)
				}
				return paretoFront(js, leavesLaterArrivesSooner)
			},
			less: byArrivalThenDeparture,
		}
	}
	return ranking{
		betterOnSameTrips: earliestArrivalOnSameTrips,
		pruneMerged: func(js []raptor.Journey, alternatives bool) []raptor.Journey {
			if !alternatives {
				js = dropEarlierSameTrips(js)
			}
			return dropDetours(js)
		},
		less:          byArrivalThenDeparture,
		nearTolerance: 60,
	}
}

func calmer(a, b raptor.Journey) bool {
	if ra, rb := a.Rides(), b.Rides(); ra != rb {
		return ra < rb
	}
	if wa, wb := walkSeconds(a), walkSeconds(b); wa != wb {
		return wa < wb
	}
	if wa, wb := waitSeconds(a), waitSeconds(b); wa != wb {
		return wa < wb
	}
	if a.Arr != b.Arr {
		return a.Arr < b.Arr
	}
	return a.Legs[0].Dep > b.Legs[0].Dep
}

func waitSeconds(j raptor.Journey) int32 {
	var w int32
	for i := 1; i < len(j.Legs); i++ {
		w += j.Legs[i].Dep - j.Legs[i-1].Arr
	}
	return w
}

func firstRide(j raptor.Journey) int64 {
	for _, l := range j.Legs {
		if !l.Walk {
			return raptor.TripKey(l.Route, l.Trip)
		}
	}
	return -1
}

func leavesLaterArrivesSooner(a, b raptor.Journey) bool {
	ad, bd := a.Legs[0].Dep, b.Legs[0].Dep
	ar, br := a.Rides(), b.Rides()
	if ad < bd || a.Arr > b.Arr || ar > br {
		return false
	}
	return ad > bd || a.Arr < b.Arr || ar < br
}

func paretoFront(js []raptor.Journey, dominates func(a, b raptor.Journey) bool) []raptor.Journey {
	var out []raptor.Journey
	for i, x := range js {
		dominated := false
		for k, y := range js {
			if k != i && dominates(y, x) {
				dominated = true
				break
			}
		}
		if !dominated {
			out = append(out, x)
		}
	}
	return out
}

func shortestOnSameTrips(a, b raptor.Journey) bool {
	if da, db := a.Arr-a.Legs[0].Dep, b.Arr-b.Legs[0].Dep; da != db {
		return da < db
	}
	return earliestArrivalOnSameTrips(a, b)
}

func Sort(c Criterion, js []model.Journey) {
	slices.SortStableFunc(js, c.ranking().less)
}

func byArrivalThenDeparture(a, b model.Journey) int {
	if c := a.Arrival().Compare(b.Arrival()); c != 0 {
		return c
	}
	return a.Departure().Compare(b.Departure())
}

func earliestArrivalOnSameTrips(a, b raptor.Journey) bool {
	if a.Arr != b.Arr {
		return a.Arr < b.Arr
	}
	if wa, wb := walkSeconds(a), walkSeconds(b); wa != wb {
		return wa < wb
	}
	if a.Legs[0].Dep != b.Legs[0].Dep {
		return a.Legs[0].Dep > b.Legs[0].Dep
	}
	return len(a.Legs) < len(b.Legs)
}

func walkSeconds(j raptor.Journey) int32 {
	var w int32
	for _, l := range j.Legs {
		if l.Walk {
			w += l.Arr - l.Dep
		}
	}
	return w
}

func dropEarlierSameTrips(js []raptor.Journey) []raptor.Journey {
	keys := make([]string, len(js))
	for i, j := range js {
		keys[i] = tripSetKey(j)
	}
	var out []raptor.Journey
	for i, x := range js {
		dominated := false
		for k, y := range js {
			if k != i && keys[k] == keys[i] && y.Legs[0].Dep > x.Legs[0].Dep && y.Arr <= x.Arr && walkSeconds(y) <= walkSeconds(x) {
				dominated = true
				break
			}
		}
		if !dominated {
			out = append(out, x)
		}
	}
	return out
}

func dropDetours(js []raptor.Journey) []raptor.Journey {
	sets := make([]map[int64]bool, len(js))
	for i, j := range js {
		sets[i] = map[int64]bool{}
		for _, l := range j.Legs {
			if !l.Walk {
				sets[i][raptor.TripKey(l.Route, l.Trip)] = true
			}
		}
	}
	var out []raptor.Journey
	for i, a := range js {
		dominated := false
		for k, b := range js {
			if len(sets[k]) < len(sets[i]) && b.Arr <= a.Arr && b.Legs[0].Dep >= a.Legs[0].Dep && subset(sets[k], sets[i]) {
				dominated = true
				break
			}
		}
		if !dominated {
			out = append(out, a)
		}
	}
	return out
}

func subset(a, b map[int64]bool) bool {
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}
