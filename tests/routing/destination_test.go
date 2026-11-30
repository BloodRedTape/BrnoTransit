package routing

import (
	"testing"

	"brnotransport/internal/model"
	"brnotransport/internal/planner"
)

const nearDetskaNemocniceLat, nearDetskaNemocniceLon = 49.2045, 16.6187

func TestDestination_EndsWithWalkToPoint(t *testing.T) {
	r := plan(t, "Haškova", "", "2026-11-22 10:45", planner.Options{Destination: &model.Point{Lat: nearDetskaNemocniceLat, Lon: nearDetskaNemocniceLon}})

	for i, j := range r.journeys {
		last := j.Legs[len(j.Legs)-1]
		if !last.IsWalk() || last.To.Name != planner.DestinationName {
			t.Errorf("journey #%d does not end with a walk to %s: %s", i+1, planner.DestinationName, describeLeg(last))
			continue
		}
		if last.DistanceMeters > 500 {
			t.Errorf("journey #%d walks %d m to the point, more than the 400 m radius allows", i+1, last.DistanceMeters)
		}
		if len(j.Legs) < 2 || j.Legs[len(j.Legs)-2].IsWalk() {
			t.Errorf("journey #%d walks twice before reaching the point", i+1)
		}
	}
}

func TestDestination_FromLocationToPoint(t *testing.T) {
	r := plan(t, "", "", "2026-11-22 10:45", planner.Options{
		Origin:      &model.Point{Lat: nearHaskovaLat, Lon: nearHaskovaLon},
		Destination: &model.Point{Lat: nearDetskaNemocniceLat, Lon: nearDetskaNemocniceLon},
	})
	for i, j := range r.journeys {
		if j.Legs[0].From.Name != planner.OriginName || j.Legs[len(j.Legs)-1].To.Name != planner.DestinationName {
			t.Errorf("journey #%d does not go from %s to %s", i+1, planner.OriginName, planner.DestinationName)
		}
	}
}

func TestDestination_NoStopWithinRadius(t *testing.T) {
	r := planRaw(t, "Haškova", "", "2026-11-22 10:45", planner.Options{Destination: &model.Point{Lat: 50.0, Lon: 14.0}})
	if len(r.journeys) != 0 {
		t.Errorf("expected no journeys to a point without stops within 400 m, got %d", len(r.journeys))
	}
}
