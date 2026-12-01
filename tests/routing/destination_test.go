package routing

import (
	"testing"
	"time"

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

const (
	nearBrechtovaLat, nearBrechtovaLon = 49.2343, 16.6271
	dormLat, dormLon                   = 49.21006, 16.55045
)

func TestDestination_NightLongWalkFromJundrovskyMost(t *testing.T) {
	r := plan(t, "", "", "2026-12-02 00:45", planner.Options{
		Origin:      &model.Point{Lat: nearBrechtovaLat, Lon: nearBrechtovaLon},
		Destination: &model.Point{Lat: dormLat, Lon: dormLon},
	})

	r.expectSome("walks to Brechtova, rides N92 at 01:41 to Hlavní nádraží, N98 to Jundrovský most and walks to the point", and(
		walks(planner.OriginName, "Brechtova"),
		boards("N92", "Brechtova", "01:41"),
		rides(ride{"N92", "Brechtova", "Hlavní nádraží"}, ride{"N98", "Hlavní nádraží", "Jundrovský most"}),
		walks("Jundrovský most", planner.DestinationName),
	))
	r.expectNone("waits more than 30 min at a transfer", func(j model.Journey) bool {
		for k := 1; k < len(j.Legs); k++ {
			if j.Legs[k].Depart.Sub(j.Legs[k-1].Arrive) > 30*time.Minute {
				return true
			}
		}
		return false
	})
}

func TestDestination_NoStopWithinRadius(t *testing.T) {
	r := planRaw(t, "Haškova", "", "2026-11-22 10:45", planner.Options{Destination: &model.Point{Lat: 50.0, Lon: 14.0}})
	if len(r.journeys) != 0 {
		t.Errorf("expected no journeys to a point without stops within 400 m, got %d", len(r.journeys))
	}
}
