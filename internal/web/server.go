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

const mapPointLabel = "Point on map"

type indexPage struct {
	Title       string
	From        endpoint
	To          endpoint
	MyLocation  string
	MapPoint    string
	Error       string
	PickURL     string
	PlaceSearch bool
	Stops       []string
	Criteria    []criterionOption
}

func (s *Server) indexData(from, to endpoint, criterion planner.Criterion, errMsg string) indexPage {
	names := make([]string, 0, len(s.stops.Stops()))
	for _, st := range s.stops.Stops() {
		names = append(names, st.Name)
	}
	return indexPage{
		Title:       "Brno Transit",
		From:        from,
		To:          to,
		MyLocation:  planner.OriginName,
		MapPoint:    mapPointLabel,
		Error:       errMsg,
		PlaceSearch: s.geocoder != nil,
		Stops:       names,
		Criteria:    criterionOptions(criterion),
	}
}

func (s *Server) unknownStop(from, to endpoint, criterion planner.Criterion, side string) indexPage {
	bad, other := to, from
	if side == "from" {
		bad, other = from, to
	}
	page := s.indexData(from, to, criterion, "Unknown stop: "+bad.Stop)
	if s.geocoder != nil {
		v := url.Values{"for": {side}, "q": {bad.Stop}}
		other.set(v)
		page.Error = "No stop called " + bad.Stop + "."
		page.PickURL = "/pick?" + v.Encode()
	}
	return page
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.render(w, http.StatusOK, "index.html", s.indexData(readEndpoint(q, "from"), readEndpoint(q, "to"), planner.ParseCriterion(q.Get("by")), ""))
}

type StopLocator interface {
	StationPoint(name string) (model.Point, bool)
}

type pickPage struct {
	Title        string
	Save         bool
	Side         string
	Other        endpoint
	Point        string
	Label        string
	DefaultLabel string
	Ref          string
	RefLabel     string
	Center       string
	Action       string
	Back         string
	Search       bool
	Query        string
}

func (s *Server) handlePick(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := readEndpoint(q, "from"), readEndpoint(q, "to")
	side, title, cur, other, dir := "to", "Choose destination", to, from, "from "
	save := q.Get("for") == "save"
	switch {
	case q.Get("for") == "from":
		side, title, cur, other, dir = "from", "Choose start", from, to, "to "
	case save:
		title, cur, other = "Add saved place", endpoint{Side: "to"}, endpoint{Side: "from"}
	}
	back := url.Values{}
	from.set(back)
	to.set(back)
	action := "/"
	if !other.Empty() {
		action = "/search"
	}
	ref, refLabel := other.Point, ""
	switch {
	case other.IsPoint() && other.Label == planner.OriginName:
		refLabel = "away"
	case other.IsPoint():
		refLabel = dir + other.Label
	case other.Stop != "":
		if loc, ok := s.stops.(StopLocator); ok {
			if p, ok := loc.StationPoint(other.Stop); ok {
				ref, refLabel = formatPoint(p), dir+other.Stop
			}
		}
	}
	center := cur.Point
	if center == "" {
		center = ref
	}
	s.render(w, http.StatusOK, "pick.html", pickPage{
		Title:        title,
		Save:         save,
		Side:         side,
		Other:        other,
		Point:        cur.Point,
		Label:        cur.Label,
		DefaultLabel: mapPointLabel,
		Ref:          ref,
		RefLabel:     refLabel,
		Center:       center,
		Action:       action,
		Back:         "/?" + back.Encode(),
		Search:       s.geocoder != nil,
		Query:        placeQuery(q.Get("q")),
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
	from, to := readEndpoint(q, "from"), readEndpoint(q, "to")
	alternatives := q.Get("alt") == "1"
	count := parseCount(q.Get("n"))
	criterion := planner.ParseCriterion(q.Get("by"))

	if msg := s.validate(from, to); msg != "" {
		page := s.indexData(from, to, criterion, msg)
		if s.unknown(to) {
			page = s.unknownStop(from, to, criterion, "to")
		} else if s.unknown(from) {
			page = s.unknownStop(from, to, criterion, "from")
		}
		s.render(w, http.StatusBadRequest, "index.html", page)
		return
	}
	if !from.IsPoint() {
		st, _ := s.stops.Lookup(from.Stop)
		from.Stop = st.Name
	}
	if !to.IsPoint() {
		st, _ := s.stops.Lookup(to.Stop)
		to.Stop = st.Name
	}

	now := s.now().In(s.loc)
	ctx, cancel := context.WithTimeout(r.Context(), planTimeout)
	defer cancel()
	opts := planner.Options{Alternatives: alternatives, Origin: from.place(), Destination: to.place(), Count: count, Criterion: criterion}
	journeys, err := s.planner.Plan(ctx, from.Name(), to.Name(), now, opts)
	if err != nil {
		if errors.Is(err, planner.ErrUnknownStop) {
			s.render(w, http.StatusBadRequest, "index.html", s.indexData(from, to, criterion, "Unknown stop."))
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
	back := url.Values{}
	from.set(back)
	to.set(back)
	if criterion != planner.Fastest {
		back.Set("by", string(criterion))
	}
	searchURL := func(n int) string {
		v := url.Values{"n": {strconv.Itoa(n)}}
		from.set(v)
		to.set(v)
		if alternatives {
			v.Set("alt", "1")
		}
		if criterion != planner.Fastest {
			v.Set("by", string(criterion))
		}
		return "/search?" + v.Encode()
	}
	moreURL := ""
	if count < planner.MaxCount && len(journeys) > 0 {
		moreURL = searchURL(min(count+planner.DefaultCount, planner.MaxCount))
	}
	s.render(w, http.StatusOK, "results.html", resultsPage{
		Title:        "Connections found",
		From:         from,
		To:           to,
		BackURL:      "/?" + back.Encode(),
		Criteria:     criterionOptions(criterion),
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

func (s *Server) unknown(e endpoint) bool {
	if e.IsPoint() || e.Stop == "" {
		return false
	}
	_, ok := s.stops.Lookup(e.Stop)
	return !ok
}

func (s *Server) validate(from, to endpoint) string {
	if from.Empty() || to.Empty() {
		return "Please enter both stops."
	}
	var t model.Stop
	if !to.IsPoint() {
		var ok bool
		if t, ok = s.stops.Lookup(to.Stop); !ok {
			return "Unknown stop: " + to.Stop
		}
	}
	if from.IsPoint() {
		return ""
	}
	f, ok := s.stops.Lookup(from.Stop)
	if !ok {
		return "Unknown stop: " + from.Stop
	}
	if to.IsPoint() {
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
