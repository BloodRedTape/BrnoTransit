package routing

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"brnotransport/internal/gtfs"
	"brnotransport/internal/model"
	"brnotransport/internal/planner"
	"brnotransport/internal/walking"
)

const fakeWalk = 7 * time.Minute

type fakeMatrix struct{ err error }

func (f fakeMatrix) walks(n int) ([]walking.Walk, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]walking.Walk, n)
	for i := range out {
		out[i] = walking.Walk{Seconds: int32(fakeWalk / time.Second), Meters: 555, OK: true}
	}
	return out, nil
}

func (f fakeMatrix) FromPoint(_ context.Context, _ model.Point, to []model.Point) ([]walking.Walk, error) {
	return f.walks(len(to))
}

func (f fakeMatrix) ToPoint(_ context.Context, from []model.Point, _ model.Point) ([]walking.Walk, error) {
	return f.walks(len(from))
}

func plannerWithMatrix(t *testing.T, m planner.WalkMatrix) *planner.GTFSPlanner {
	t.Helper()
	_, loc := gtfsPlanner(t)
	abs, _ := filepath.Abs(feedPath())
	p := planner.NewGTFSPlanner(&gtfs.Cache{Path: abs, TTL: 100 * 365 * 24 * time.Hour}, loc)
	if err := p.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.SetWalkMatrix(m)
	return p
}

func planPoints(t *testing.T, p *planner.GTFSPlanner) []model.Journey {
	t.Helper()
	_, loc := gtfsPlanner(t)
	depart, _ := time.ParseInLocation("2006-01-02 15:04", "2026-11-22 10:45", loc)
	js, err := p.Plan(context.Background(), "", "", depart, planner.Options{
		Origin:      &model.Point{Lat: nearHaskovaLat, Lon: nearHaskovaLon},
		Destination: &model.Point{Lat: nearDetskaNemocniceLat, Lon: nearDetskaNemocniceLon},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(js) == 0 {
		t.Fatal("no journeys")
	}
	return js
}

func TestWalkMatrix_UsedForPointWalks(t *testing.T) {
	js := planPoints(t, plannerWithMatrix(t, fakeMatrix{}))
	for i, j := range js {
		first, last := j.Legs[0], j.Legs[len(j.Legs)-1]
		if first.Duration() != fakeWalk || first.DistanceMeters != 555 {
			t.Errorf("journey #%d first walk %v / %d m, want %v / 555 m from the matrix", i+1, first.Duration(), first.DistanceMeters, fakeWalk)
		}
		if last.Duration() != fakeWalk || last.DistanceMeters != 555 {
			t.Errorf("journey #%d last walk %v / %d m, want %v / 555 m from the matrix", i+1, last.Duration(), last.DistanceMeters, fakeWalk)
		}
	}
}

func TestWalkMatrix_FallsBackToEstimates(t *testing.T) {
	js := planPoints(t, plannerWithMatrix(t, fakeMatrix{err: errors.New("down")}))
	for i, j := range js {
		if j.Legs[0].DistanceMeters == 555 || j.Legs[len(j.Legs)-1].DistanceMeters == 555 {
			t.Errorf("journey #%d used matrix values although the matrix failed", i+1)
		}
	}
}
