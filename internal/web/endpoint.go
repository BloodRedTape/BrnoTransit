package web

import (
	"math"
	"net/url"
	"strconv"
	"strings"

	"brnotransport/internal/model"
)

const maxLabelChars = 80

type endpoint struct {
	Side  string
	Stop  string
	Point string
	Label string
}

func (e endpoint) IsPoint() bool { return e.Point != "" }

func (e endpoint) Name() string {
	if e.IsPoint() {
		return e.Label
	}
	return e.Stop
}

func (e endpoint) Empty() bool { return e.Name() == "" }

func (e endpoint) set(v url.Values) {
	if e.IsPoint() {
		v.Set(e.Side+"_point", e.Point)
		v.Set(e.Side+"_label", e.Label)
	} else if e.Stop != "" {
		v.Set(e.Side, e.Stop)
	}
}

func (e endpoint) place() *model.Point {
	if !e.IsPoint() {
		return nil
	}
	p, _ := parsePoint(e.Point)
	return p
}

func readEndpoint(q url.Values, side string) endpoint {
	e := endpoint{Side: side}
	if p, ok := parsePoint(q.Get(side + "_point")); ok {
		e.Point = formatPoint(*p)
		e.Label = cleanLabel(q.Get(side + "_label"))
		if e.Label == "" {
			e.Label = mapPointLabel
		}
		return e
	}
	e.Stop = strings.TrimSpace(q.Get(side))
	return e
}

func cleanLabel(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxLabelChars {
		s = string(r[:maxLabelChars])
	}
	return s
}

func parsePoint(s string) (*model.Point, bool) {
	a, b, ok := strings.Cut(s, ",")
	if !ok {
		return nil, false
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if err1 != nil || err2 != nil || math.IsNaN(lat) || math.IsNaN(lon) || math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return nil, false
	}
	return &model.Point{Lat: lat, Lon: lon}, true
}

func formatPoint(p model.Point) string {
	return strconv.FormatFloat(p.Lat, 'f', -1, 64) + "," + strconv.FormatFloat(p.Lon, 'f', -1, 64)
}
