package walking

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"brnotransport/internal/model"
)

const (
	DefaultMapyMatrixURL = "https://api.mapy.cz/v1/routing/matrix-m"
	matrixTimeout        = 3 * time.Second
	matrixMaxCells       = 100
	cacheTTL             = 15 * time.Minute
	cacheSize            = 2048
	maxResponse          = 1 << 20
)

type Walk struct {
	Seconds int32
	Meters  int32
	OK      bool
}

type cacheEntry struct {
	walks []Walk
	at    time.Time
}

type Mapy struct {
	endpoint string
	key      string
	client   *http.Client
	mu       sync.Mutex
	cache    map[string]cacheEntry
}

func NewMapy(endpoint, key string) *Mapy {
	return &Mapy{endpoint: endpoint, key: key, client: &http.Client{Timeout: matrixTimeout}, cache: map[string]cacheEntry{}}
}

func (m *Mapy) FromPoint(ctx context.Context, p model.Point, to []model.Point) ([]Walk, error) {
	return m.walks(ctx, p, to, true)
}

func (m *Mapy) ToPoint(ctx context.Context, from []model.Point, p model.Point) ([]Walk, error) {
	return m.walks(ctx, p, from, false)
}

func (m *Mapy) walks(ctx context.Context, p model.Point, others []model.Point, outbound bool) ([]Walk, error) {
	if len(others) == 0 {
		return nil, nil
	}
	key := cacheKey(p, others, outbound)
	m.mu.Lock()
	e, ok := m.cache[key]
	m.mu.Unlock()
	if ok && time.Since(e.at) < cacheTTL {
		return e.walks, nil
	}
	out := make([]Walk, 0, len(others))
	for start := 0; start < len(others); start += matrixMaxCells {
		chunk := others[start:min(start+matrixMaxCells, len(others))]
		ws, err := m.fetch(ctx, p, chunk, outbound)
		if err != nil {
			return nil, err
		}
		out = append(out, ws...)
	}
	m.mu.Lock()
	if len(m.cache) >= cacheSize {
		clear(m.cache)
	}
	m.cache[key] = cacheEntry{walks: out, at: time.Now()}
	m.mu.Unlock()
	return out, nil
}

type matrixResponse struct {
	Matrix [][]struct {
		Length   int32 `json:"length"`
		Duration int32 `json:"duration"`
	} `json:"matrix"`
}

func (m *Mapy) fetch(ctx context.Context, p model.Point, others []model.Point, outbound bool) ([]Walk, error) {
	one := coord(p)
	many := make([]string, len(others))
	for i, o := range others {
		many[i] = coord(o)
	}
	v := url.Values{"routeType": {"foot_fast"}}
	if outbound {
		v.Set("starts", one)
		v.Set("ends", strings.Join(many, ";"))
	} else {
		v.Set("starts", strings.Join(many, ";"))
		v.Set("ends", one)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.endpoint+"?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Mapy-Api-Key", m.key)
	req.Header.Set("User-Agent", "brno-transit")
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body := io.LimitReader(resp.Body, maxResponse)
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(body, 300))
		return nil, fmt.Errorf("walk matrix: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var mr matrixResponse
	if err := json.NewDecoder(body).Decode(&mr); err != nil {
		return nil, err
	}
	out := make([]Walk, len(others))
	cell := func(i int) (int32, int32, bool) {
		if outbound {
			if len(mr.Matrix) == 0 || i >= len(mr.Matrix[0]) {
				return 0, 0, false
			}
			c := mr.Matrix[0][i]
			return c.Duration, c.Length, true
		}
		if i >= len(mr.Matrix) || len(mr.Matrix[i]) == 0 {
			return 0, 0, false
		}
		c := mr.Matrix[i][0]
		return c.Duration, c.Length, true
	}
	for i := range others {
		d, l, ok := cell(i)
		if !ok {
			return nil, fmt.Errorf("walk matrix: got %d rows for %d points", len(mr.Matrix), len(others))
		}
		out[i] = Walk{Seconds: d, Meters: l, OK: d >= 0 && l >= 0}
	}
	return out, nil
}

func coord(p model.Point) string { return fmt.Sprintf("%.6f,%.6f", p.Lon, p.Lat) }

func cacheKey(p model.Point, others []model.Point, outbound bool) string {
	var sb strings.Builder
	if outbound {
		sb.WriteString(">")
	} else {
		sb.WriteString("<")
	}
	sb.WriteString(coord(p))
	for _, o := range others {
		sb.WriteByte('|')
		sb.WriteString(coord(o))
	}
	return sb.String()
}
