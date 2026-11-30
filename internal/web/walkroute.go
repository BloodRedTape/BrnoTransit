package web

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	DefaultMapyRouteURL = "https://api.mapy.cz/v1/routing/route"
	walkRouteTimeout    = 4 * time.Second
	walkRouteCacheSize  = 4096
	walkRouteCacheTTL   = 7 * 24 * time.Hour
	walkRouteMinMeters  = 40
	walkRouteMaxMeters  = 3000
)

type walkRouteEntry struct {
	shape [][2]float64
	at    time.Time
}

type walkRouter struct {
	endpoint string
	key      string
	client   *http.Client
	mu       sync.Mutex
	cache    map[string]walkRouteEntry
}

func (s *Server) SetMapyWalkRouter(endpoint, key string) {
	s.walker = &walkRouter{endpoint: endpoint, key: key, client: &http.Client{Timeout: walkRouteTimeout}, cache: map[string]walkRouteEntry{}}
}

func (s *Server) routeWalks(ctx context.Context, legs []mapLeg) {
	if s.walker == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, walkRouteTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for i := range legs {
		l := &legs[i]
		if !l.Walk || len(l.Path) < 2 {
			continue
		}
		from, to := l.Path[0], l.Path[len(l.Path)-1]
		if d := haversine(from, to); d < walkRouteMinMeters || d > walkRouteMaxMeters {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			shape, err := s.walker.route(ctx, from, to)
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("walk route: %v", err)
				}
				return
			}
			l.Shape = shape
		}()
	}
	wg.Wait()
}

type mapyRoute struct {
	Geometry struct {
		Geometry struct {
			Coordinates [][]float64 `json:"coordinates"`
		} `json:"geometry"`
	} `json:"geometry"`
}

func (w *walkRouter) route(ctx context.Context, from, to [2]float64) ([][2]float64, error) {
	key := fmt.Sprintf("%.5f,%.5f>%.5f,%.5f", from[0], from[1], to[0], to[1])
	w.mu.Lock()
	e, ok := w.cache[key]
	w.mu.Unlock()
	if ok && time.Since(e.at) < walkRouteCacheTTL {
		return e.shape, nil
	}
	v := url.Values{
		"start":     {fmt.Sprintf("%.6f,%.6f", from[1], from[0])},
		"end":       {fmt.Sprintf("%.6f,%.6f", to[1], to[0])},
		"routeType": {"foot_fast"},
		"format":    {"geojson"},
	}
	var r mapyRoute
	if err := getJSON(ctx, w.client, w.endpoint+"?"+v.Encode(), http.Header{"X-Mapy-Api-Key": {w.key}}, &r); err != nil {
		return nil, err
	}
	shape := make([][2]float64, 0, len(r.Geometry.Geometry.Coordinates)+2)
	shape = append(shape, from)
	for _, c := range r.Geometry.Geometry.Coordinates {
		if len(c) >= 2 {
			shape = append(shape, [2]float64{round5(c[1]), round5(c[0])})
		}
	}
	shape = append(shape, to)
	if len(shape) < 3 {
		return nil, fmt.Errorf("empty route geometry")
	}
	w.mu.Lock()
	if len(w.cache) >= walkRouteCacheSize {
		clear(w.cache)
	}
	w.cache[key] = walkRouteEntry{shape: shape, at: time.Now()}
	w.mu.Unlock()
	return shape, nil
}

func haversine(a, b [2]float64) float64 {
	const r = 6371000.0
	la1, la2 := a[0]*math.Pi/180, b[0]*math.Pi/180
	dla := la2 - la1
	dlo := (b[1] - a[1]) * math.Pi / 180
	h := math.Sin(dla/2)*math.Sin(dla/2) + math.Cos(la1)*math.Cos(la2)*math.Sin(dlo/2)*math.Sin(dlo/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(h)))
}
