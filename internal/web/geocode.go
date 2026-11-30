package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	DefaultPhotonURL = "https://photon.komoot.io/api/"
	DefaultMapyURL   = "https://api.mapy.cz/v1/suggest"
	geocodeTimeout   = 12 * time.Second
	geocodeCacheSize = 1024
	geocodeCacheTTL  = 24 * time.Hour
	geocodeMinChars  = 2
	geocodeMaxChars  = 100
	geocodeRetries   = 1
	maxPlaceResponse = 1 << 20

	brnoMinLon, brnoMinLat = "16.40", "49.08"
	brnoMaxLon, brnoMaxLat = "16.80", "49.32"
	brnoLon, brnoLat       = "16.6068", "49.1951"
)

type place struct {
	Name   string  `json:"name"`
	Detail string  `json:"detail"`
	Lat    float64 `json:"lat"`
	Lon    float64 `json:"lon"`
}

type placeSource func(ctx context.Context, client *http.Client, text string) ([]place, error)

type geocodeEntry struct {
	places []place
	at     time.Time
}

type geocoder struct {
	source placeSource
	client *http.Client
	mu     sync.Mutex
	cache  map[string]geocodeEntry
}

func newGeocoder(src placeSource) *geocoder {
	return &geocoder{source: src, client: &http.Client{Timeout: geocodeTimeout}, cache: map[string]geocodeEntry{}}
}

func (s *Server) SetPhotonGeocoder(endpoint string) { s.geocoder = newGeocoder(photonSource(endpoint)) }

func (s *Server) SetMapyGeocoder(endpoint, key string) {
	s.geocoder = newGeocoder(mapySource(endpoint, key))
}

func (s *Server) handlePlaces(w http.ResponseWriter, r *http.Request) {
	if s.geocoder == nil {
		http.NotFound(w, r)
		return
	}
	text := strings.Join(strings.Fields(r.URL.Query().Get("q")), " ")
	if n := utf8.RuneCountInString(text); n < geocodeMinChars || n > geocodeMaxChars {
		writePlaces(w, nil)
		return
	}
	places, err := s.geocoder.search(r.Context(), text)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("places %q: %v", text, err)
			http.Error(w, "place search failed", http.StatusBadGateway)
		}
		return
	}
	writePlaces(w, places)
}

func writePlaces(w http.ResponseWriter, places []place) {
	if places == nil {
		places = []place{}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(places)
}

func (g *geocoder) search(ctx context.Context, text string) ([]place, error) {
	queries := []string{text}
	if latin := transliterate(text); latin != text {
		queries = append(queries, latin)
	}
	for _, q := range queries {
		words := strings.Fields(q)
		for drop := 0; drop <= geocodeRetries && drop < len(words); drop++ {
			places, err := g.cached(ctx, strings.Join(words[:len(words)-drop], " "))
			if err != nil || len(places) > 0 {
				return places, err
			}
		}
	}
	return nil, nil
}

func (g *geocoder) cached(ctx context.Context, text string) ([]place, error) {
	key := strings.ToLower(text)
	g.mu.Lock()
	e, ok := g.cache[key]
	g.mu.Unlock()
	if ok && time.Since(e.at) < geocodeCacheTTL {
		return e.places, nil
	}
	places, err := g.source(ctx, g.client, text)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	if len(g.cache) >= geocodeCacheSize {
		clear(g.cache)
	}
	g.cache[key] = geocodeEntry{places: places, at: time.Now()}
	g.mu.Unlock()
	return places, nil
}

func getJSON(ctx context.Context, client *http.Client, u string, header http.Header, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", "brno-transit")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body := io.LimitReader(resp.Body, maxPlaceResponse)
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(body, 300))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return json.NewDecoder(body).Decode(out)
}

func joinDetail(name string, parts ...string) string {
	var out []string
	for _, s := range parts {
		s = strings.TrimSpace(s)
		if s != "" && s != name && (len(out) == 0 || out[len(out)-1] != s) {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

type mapyResponse struct {
	Items []struct {
		Name     string `json:"name"`
		Label    string `json:"label"`
		Location string `json:"location"`
		Position struct {
			Lon float64 `json:"lon"`
			Lat float64 `json:"lat"`
		} `json:"position"`
	} `json:"items"`
}

func mapySource(endpoint, key string) placeSource {
	return func(ctx context.Context, client *http.Client, text string) ([]place, error) {
		v := url.Values{
			"query":      {text},
			"lang":       {"en"},
			"limit":      {"15"},
			"type":       {"poi", "regional.address", "regional.street", "regional.municipality_part"},
			"locality":   {"BOX(" + brnoMinLon + "," + brnoMinLat + "," + brnoMaxLon + "," + brnoMaxLat + ")"},
			"preferNear": {brnoLon + "," + brnoLat},
		}
		var mr mapyResponse
		if err := getJSON(ctx, client, endpoint+"?"+v.Encode(), http.Header{"X-Mapy-Api-Key": {key}}, &mr); err != nil {
			return nil, err
		}
		out := make([]place, 0, len(mr.Items))
		for _, it := range mr.Items {
			if it.Name == "" {
				continue
			}
			out = append(out, place{Name: it.Name, Detail: joinDetail(it.Name, it.Label, it.Location), Lat: it.Position.Lat, Lon: it.Position.Lon})
		}
		return out, nil
	}
}

type photonResponse struct {
	Features []struct {
		Geometry struct {
			Coordinates []float64 `json:"coordinates"`
		} `json:"geometry"`
		Properties struct {
			Name        string `json:"name"`
			Street      string `json:"street"`
			HouseNumber string `json:"housenumber"`
			District    string `json:"district"`
			City        string `json:"city"`
		} `json:"properties"`
	} `json:"features"`
}

func photonSource(endpoint string) placeSource {
	return func(ctx context.Context, client *http.Client, text string) ([]place, error) {
		v := url.Values{
			"q":                   {text},
			"lat":                 {brnoLat},
			"lon":                 {brnoLon},
			"zoom":                {"12"},
			"location_bias_scale": {"0.1"},
			"bbox":                {brnoMinLon + "," + brnoMinLat + "," + brnoMaxLon + "," + brnoMaxLat},
			"limit":               {"15"},
		}
		var pr photonResponse
		if err := getJSON(ctx, client, endpoint+"?"+v.Encode(), nil, &pr); err != nil {
			return nil, err
		}
		var out []place
		for _, f := range pr.Features {
			if len(f.Geometry.Coordinates) < 2 {
				continue
			}
			p := f.Properties
			street := strings.TrimSpace(p.Street + " " + p.HouseNumber)
			name := p.Name
			if name == "" {
				name, street = street, ""
			}
			if name == "" {
				continue
			}
			out = append(out, place{Name: name, Detail: joinDetail(name, street, p.District, p.City), Lat: f.Geometry.Coordinates[1], Lon: f.Geometry.Coordinates[0]})
		}
		return out, nil
	}
}

var cyrillicToLatin = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'ґ': "g", 'д': "d", 'е': "e", 'ё': "e", 'є': "ye", 'ж': "zh", 'з': "z",
	'и': "i", 'і': "i", 'ї': "yi", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r",
	'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "h", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "",
	'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

func transliterate(s string) string {
	var b strings.Builder
	changed := false
	for _, r := range s {
		if l, ok := cyrillicToLatin[unicode.ToLower(r)]; ok {
			b.WriteString(l)
			changed = true
			continue
		}
		b.WriteRune(r)
	}
	if !changed {
		return s
	}
	return b.String()
}
