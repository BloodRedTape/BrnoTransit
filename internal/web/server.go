package web

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"brnotransport/internal/live"
	"brnotransport/internal/model"
	"brnotransport/internal/planner"
)

const planTimeout = 10 * time.Second

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type Server struct {
	planner planner.Planner
	stops   planner.StopDirectory
	loc     *time.Location
	now     func() time.Time
	pages   map[string]*template.Template

	version       string
	serviceWorker []byte

	signer mapSigner
	limits *limits

	live      *live.Tracker
	stopNames StopNamer
	trips     TripResolver
	shapes    ShapeProvider
	geocoder  *geocoder
	walker    *walkRouter
}

type ShapeProvider interface {
	Shape(mode, line string, stops [][2]float64) [][2]float64
}

func (s *Server) SetShapes(p ShapeProvider) { s.shapes = p }

func NewServer(p planner.Planner, stops planner.StopDirectory, loc *time.Location) (*Server, error) {
	s := &Server{
		planner: p,
		stops:   stops,
		loc:     loc,
		now:     time.Now,
		pages:   map[string]*template.Template{},
		signer:  newMapSigner(),
		limits:  newLimits(),
	}
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, err
	}
	if s.version, err = hashFS(static); err != nil {
		return nil, err
	}
	for _, page := range []string{"index.html", "results.html", "map.html", "pick.html", "offline.html"} {
		t, err := template.New("").Funcs(funcs).Funcs(template.FuncMap{"asset": s.asset}).ParseFS(templateFS, "templates/layout.html", "templates/icons.html", "templates/"+page)
		if err != nil {
			return nil, err
		}
		s.pages[page] = t
	}
	if err := s.buildServiceWorker(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) Handler() http.Handler {
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	l := s.limits
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.Handle("GET /search", l.heavyWork(http.HandlerFunc(s.handleSearch)))
	mux.Handle("GET /map", l.heavyWork(http.HandlerFunc(s.handleMap)))
	mux.HandleFunc("GET /pick", s.handlePick)
	mux.Handle("GET /api/places", rateLimit(l.api, http.HandlerFunc(s.handlePlaces)))
	mux.HandleFunc("GET /offline", s.handleOffline)
	mux.Handle("GET /api/vehicles", rateLimit(l.api, http.HandlerFunc(s.handleVehicles)))
	mux.Handle("GET /api/vehicles/stream", l.stream(http.HandlerFunc(s.handleVehicleStream)))
	mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	mux.HandleFunc("GET /manifest.webmanifest", s.handleManifest)
	mux.Handle("GET /favicon.ico", http.RedirectHandler(s.asset("icons/favicon-32.png"), http.StatusMovedPermanently))
	mux.Handle("GET /static/", staticCache(http.StripPrefix("/static/", http.FileServerFS(static))))
	return securityHeaders(rateLimit(l.general, mux))
}

type indexPage struct {
	Title           string
	From            string
	To              string
	Here            string
	Dest            string
	OriginName      string
	DestinationName string
	Error           string
	PickURL         string
	PlaceSearch     bool
	Stops           []string
}

func (s *Server) indexData(from, to, here, dest, errMsg string) indexPage {
	names := make([]string, 0, len(s.stops.Stops()))
	for _, st := range s.stops.Stops() {
		names = append(names, st.Name)
	}
	if here != "" {
		from = planner.OriginName
	}
	if dest != "" {
		to = planner.DestinationName
	}
	return indexPage{
		Title:           "Brno Transit",
		From:            from,
		To:              to,
		Here:            here,
		Dest:            dest,
		OriginName:      planner.OriginName,
		DestinationName: planner.DestinationName,
		Error:           errMsg,
		PlaceSearch:     s.geocoder != nil,
		Stops:           names,
	}
}

func (s *Server) unknownDestination(from, to, here, dest string) indexPage {
	page := s.indexData(from, to, here, dest, "Unknown stop: "+to)
	if s.geocoder != nil {
		v := url.Values{"q": {to}}
		if here != "" {
			v.Set("here", here)
		} else if from != "" {
			v.Set("from", from)
		}
		page.Error = "No stop called " + to + "."
		page.PickURL = "/pick?" + v.Encode()
	}
	return page
}

func pointParam(q url.Values, key string) (*model.Point, string) {
	p, ok := parseHere(q.Get(key))
	if !ok {
		return nil, ""
	}
	return p, formatHere(*p)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	_, here := pointParam(q, "here")
	_, dest := pointParam(q, "dest")
	s.render(w, http.StatusOK, "index.html", s.indexData(q.Get("from"), q.Get("to"), here, dest, ""))
}

type StopLocator interface {
	StationPoint(name string) (model.Point, bool)
}

type pickPage struct {
	Title           string
	Origin          string
	OriginLabel     string
	From            string
	Here            string
	Dest            string
	Center          string
	Action          string
	Back            string
	DestinationName string
	Search          bool
	Query           string
}

func (s *Server) handlePick(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from := strings.TrimSpace(q.Get("from"))
	_, here := pointParam(q, "here")
	_, dest := pointParam(q, "dest")
	if here != "" {
		from = planner.OriginName
	}
	back := url.Values{}
	if from != "" {
		back.Set("from", from)
	}
	if here != "" {
		back.Set("here", here)
	}
	if to := strings.TrimSpace(q.Get("to")); to != "" {
		back.Set("to", to)
	}
	if dest != "" {
		back.Set("dest", dest)
	}
	action := "/"
	if from != "" {
		action = "/search"
	}
	origin := here
	originLabel := ""
	if here != "" {
		originLabel = "away"
	}
	if origin == "" && from != "" {
		if loc, ok := s.stops.(StopLocator); ok {
			if p, ok := loc.StationPoint(from); ok {
				origin = formatHere(p)
				originLabel = "from " + from
			}
		}
	}
	center := dest
	if center == "" {
		center = origin
	}
	s.render(w, http.StatusOK, "pick.html", pickPage{
		Title:           "Choose destination",
		Origin:          origin,
		OriginLabel:     originLabel,
		From:            from,
		Here:            here,
		Dest:            dest,
		Center:          center,
		Action:          action,
		Back:            "/?" + back.Encode(),
		DestinationName: planner.DestinationName,
		Search:          s.geocoder != nil,
		Query:           placeQuery(q.Get("q")),
	})
}

func placeQuery(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > geocodeMaxChars {
		s = string(r[:geocodeMaxChars])
	}
	return s
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from := strings.TrimSpace(q.Get("from"))
	to := strings.TrimSpace(q.Get("to"))
	alternatives := q.Get("alt") == "1"
	count := parseCount(q.Get("n"))
	origin, here := pointParam(q, "here")
	if origin != nil {
		from = planner.OriginName
	}
	destination, dest := pointParam(q, "dest")
	if destination != nil {
		to = planner.DestinationName
	}

	if msg := s.validate(from, to, origin != nil, destination != nil); msg != "" {
		page := s.indexData(from, to, here, dest, msg)
		if _, ok := s.stops.Lookup(to); destination == nil && to != "" && !ok {
			page = s.unknownDestination(from, to, here, dest)
		}
		s.render(w, http.StatusBadRequest, "index.html", page)
		return
	}

	now := s.now().In(s.loc)
	ctx, cancel := context.WithTimeout(r.Context(), planTimeout)
	defer cancel()
	journeys, err := s.planner.Plan(ctx, from, to, now, planner.Options{Alternatives: alternatives, Origin: origin, Destination: destination, Count: count})
	if err != nil {
		if errors.Is(err, planner.ErrUnknownStop) {
			s.render(w, http.StatusBadRequest, "index.html", s.indexData(from, to, here, dest, "Unknown stop."))
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			log.Printf("plan %q -> %q: timed out", from, to)
			http.Error(w, "planning took too long, try again", http.StatusServiceUnavailable)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		log.Printf("plan %q -> %q: %v", from, to, err)
		http.Error(w, "planning failed", http.StatusInternalServerError)
		return
	}
	SortByEarliestArrival(journeys)

	fromName := planner.OriginName
	if origin == nil {
		fromStop, _ := s.stops.Lookup(from)
		fromName = fromStop.Name
	}
	toName := planner.DestinationName
	if destination == nil {
		toStop, _ := s.stops.Lookup(to)
		toName = toStop.Name
	}
	back := url.Values{"from": {fromName}, "to": {toName}}
	if here != "" {
		back.Set("here", here)
	}
	if dest != "" {
		back.Set("dest", dest)
	}
	searchURL := func(n int) string {
		v := url.Values{"from": {fromName}, "to": {toName}, "n": {strconv.Itoa(n)}}
		if here != "" {
			v.Set("here", here)
		}
		if dest != "" {
			v.Set("dest", dest)
		}
		if alternatives {
			v.Set("alt", "1")
		}
		return "/search?" + v.Encode()
	}
	moreURL := ""
	if count < planner.MaxCount && len(journeys) > 0 {
		moreURL = searchURL(min(count+planner.DefaultCount, planner.MaxCount))
	}
	s.render(w, http.StatusOK, "results.html", resultsPage{
		Title:        "Connections found",
		From:         fromName,
		To:           toName,
		Here:         here,
		Dest:         dest,
		BackURL:      "/?" + back.Encode(),
		SortedBy:     "Fastest arrival",
		Alternatives: alternatives,
		Count:        count,
		MoreURL:      moreURL,
		RefreshURL:   searchURL(count),
		Journeys:     buildJourneyViews(journeys, now, s.loc, s.signer),
	})
}

func parseCount(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return planner.DefaultCount
	}
	return min(n, planner.MaxCount)
}

func (s *Server) handleMap(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("j")
	legs, err := s.signer.decode(token)
	if err != nil {
		http.Redirect(w, r, fallbackURL(token), http.StatusSeeOther)
		return
	}
	if s.shapes != nil {
		for i := range legs {
			if !legs[i].Walk {
				legs[i].Shape = s.shapes.Shape(legs[i].Mode, legs[i].Line, legs[i].Path)
			}
		}
	}
	s.routeWalks(r.Context(), legs)
	page, err := buildMapPage(legs)
	if err != nil {
		http.Error(w, "invalid route link", http.StatusBadRequest)
		return
	}
	s.render(w, http.StatusOK, "map.html", page)
}

func (s *Server) validate(from, to string, hasOrigin, hasDest bool) string {
	if from == "" || to == "" {
		return "Please enter both stops."
	}
	var t model.Stop
	if !hasDest {
		var ok bool
		if t, ok = s.stops.Lookup(to); !ok {
			return "Unknown stop: " + to
		}
	}
	if hasOrigin {
		return ""
	}
	f, ok := s.stops.Lookup(from)
	if !ok {
		return "Unknown stop: " + from
	}
	if hasDest {
		return ""
	}
	if f.ID == t.ID {
		return "From and To must be different stops."
	}
	return ""
}

func (s *Server) render(w http.ResponseWriter, status int, page string, data any) {
	var buf strings.Builder
	if err := s.pages[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		log.Printf("render %s: %v", page, err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(buf.String()))
}
