package planner

import (
	"context"
	"log"

	"brnotransport/internal/model"
	"brnotransport/internal/raptor"
	"brnotransport/internal/walking"
)

const routedPointWalks = true

type WalkMatrix interface {
	FromPoint(ctx context.Context, p model.Point, to []model.Point) ([]walking.Walk, error)
	ToPoint(ctx context.Context, from []model.Point, p model.Point) ([]walking.Walk, error)
}

func (p *GTFSPlanner) SetWalkMatrix(w WalkMatrix) { p.walks = w }

func (p *GTFSPlanner) pointWalks(ctx context.Context, d *dataset, pt model.Point, outbound bool) []raptor.Footpath {
	fps := d.net.FootpathsFrom(pt.Lat, pt.Lon)
	if !routedPointWalks || p.walks == nil || len(fps) == 0 {
		return fps
	}
	stops := make([]model.Point, len(fps))
	for i, fp := range fps {
		s := d.net.Feed.Stops[fp.To]
		stops[i] = model.Point{Lat: s.Lat, Lon: s.Lon}
	}
	var ws []walking.Walk
	var err error
	if outbound {
		ws, err = p.walks.FromPoint(ctx, pt, stops)
	} else {
		ws, err = p.walks.ToPoint(ctx, stops, pt)
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("walk matrix: %v, using estimates", err)
		}
		return fps
	}
	for i, w := range ws {
		if w.OK {
			fps[i].Dur = max(w.Seconds, raptor.MinWalkSeconds)
			fps[i].Meters = w.Meters
		}
	}
	return fps
}
