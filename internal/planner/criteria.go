package planner

import (
	"slices"

	"brnotransport/internal/model"
	"brnotransport/internal/raptor"
)

type Criterion string

const Fastest Criterion = "fastest"

func (c Criterion) Label() string {
	return "Fastest arrival"
}

type ranking struct {
	betterOnSameTrips func(a, b raptor.Journey) bool
	pruneMerged       func(js []raptor.Journey, alternatives bool) []raptor.Journey
	less              func(a, b model.Journey) int
}

func (c Criterion) ranking() ranking {
	return ranking{
		betterOnSameTrips: earliestArrivalOnSameTrips,
		pruneMerged: func(js []raptor.Journey, alternatives bool) []raptor.Journey {
			if !alternatives {
				js = dropEarlierSameTrips(js)
			}
			return dropDetours(js)
		},
		less: byArrivalThenDeparture,
	}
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
