package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"brnotransport/internal/gtfs"
	"brnotransport/internal/live"
	"brnotransport/internal/planner"
	"brnotransport/internal/shapes"
	"brnotransport/internal/walking"
	"brnotransport/internal/web"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	cachePath := flag.String("cache", "data/gtfs.zip", "path of the cached GTFS feed")
	feedURL := flag.String("gtfs-url", "https://kordis-jmk.cz/gtfs/gtfs.zip", "GTFS feed URL")
	ttl := flag.Duration("ttl", 4*time.Hour, "GTFS cache lifetime")
	mock := flag.Bool("mock", false, "use mock planner instead of GTFS")
	liveURL := flag.String("live-url", live.DefaultURL, "realtime vehicle stream (empty disables live positions)")
	shapesURL := flag.String("shapes-url", shapes.DefaultURL, "route geometry GeoJSON (empty disables real route shapes)")
	shapesPath := flag.String("shapes-cache", "data/routes.geojson", "path of the cached route geometry")
	shapesTTL := flag.Duration("shapes-ttl", 7*24*time.Hour, "route geometry cache lifetime")
	photonURL := flag.String("photon-url", web.DefaultPhotonURL, "Photon place search API, used when no Mapy.cz key is set (empty disables place search)")
	mapyURL := flag.String("mapy-url", web.DefaultMapyURL, "Mapy.cz suggest API")
	mapyMatrixURL := flag.String("mapy-matrix-url", walking.DefaultMapyMatrixURL, "Mapy.cz routing matrix API for walk times to and from map points")
	mapyRouteURL := flag.String("mapy-route-url", web.DefaultMapyRouteURL, "Mapy.cz routing API for drawing walks")
	mapyKey := flag.String("mapy-key", os.Getenv("MAPY_API_KEY"), "Mapy.cz API key for place search (default $MAPY_API_KEY)")
	flag.Parse()

	loc, err := time.LoadLocation("Europe/Prague")
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var p planner.Planner
	var stops planner.StopDirectory
	var names web.StopNamer
	var trips web.TripResolver
	if *mock {
		ms := planner.MockStops()
		p, stops = planner.NewMockPlanner(ms), ms
	} else {
		gp := planner.NewGTFSPlanner(&gtfs.Cache{URL: *feedURL, Path: *cachePath, TTL: *ttl}, loc)
		if err := gp.Init(ctx); err != nil {
			log.Fatal(err)
		}
		if *mapyKey != "" {
			gp.SetWalkMatrix(walking.NewMapy(*mapyMatrixURL, *mapyKey))
		}
		go gp.Run(ctx)
		p, stops, names, trips = gp, gp, gp, gp
	}

	srv, err := web.NewServer(p, stops, loc)
	if err != nil {
		log.Fatal(err)
	}
	if *shapesURL != "" {
		store := shapes.NewStore(*shapesURL, *shapesPath, *shapesTTL)
		if err := store.Init(ctx); err != nil {
			log.Printf("shapes: disabled, %v", err)
		} else {
			go store.Run(ctx)
			srv.SetShapes(store)
		}
	}
	switch {
	case *mapyKey != "":
		srv.SetMapyGeocoder(*mapyURL, *mapyKey)
		srv.SetMapyWalkRouter(*mapyRouteURL, *mapyKey)
	case *photonURL != "":
		srv.SetPhotonGeocoder(*photonURL)
	}
	if *liveURL != "" {
		tracker := live.NewTracker(*liveURL)
		go tracker.Run(ctx)
		srv.SetLive(tracker, names, trips)
	}

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    32 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpSrv.Shutdown(shutdownCtx)
	}()
	log.Printf("listening on %s", *addr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
