package places

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Chart is the picture the places draw by themselves: one dot each, on a flat
// plane in metres (x to the east, y to the south). It needs no map underneath,
// so it works without the internet.
type Chart struct {
	Signs   string // SVG path data: the signs, which are what people call by
	Others  string // toilets, blocks and facilities
	Regions []Region
	byID    map[int64]Spot
}

// Region is the box a مشعر fills on the chart, without its few far-off places.
type Region struct {
	Name string  `json:"name"` // منى
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

// Spot is where something is on the chart. Near means the place has no
// coordinates to trust, and this is the middle of its block or zone.
type Spot struct {
	X, Y float64
	Near bool
}

// The chart's corner: north-west of everything in the Mashaer. Two decimals of
// a degree here are about a kilometre.
const (
	chartLat    = 21.46
	chartLng    = 39.85
	metresLat   = 110_720.0 // one degree, at this latitude
	metresLng   = 103_730.0
	regionTrim  = 0.01 // share of places left out at each edge of a region's box
	chartRadius = 20_000.0
)

// Project puts a coordinate on the chart; false when it is not in the Mashaer.
func Project(lat, lng float64) (x, y float64, ok bool) {
	x, y = math.Round((lng-chartLng)*metresLng), math.Round((chartLat-lat)*metresLat)
	return x, y, math.Abs(x) < chartRadius && math.Abs(y) < chartRadius
}

func newChart(list []Entry) *Chart {
	c := &Chart{byID: make(map[int64]Spot, len(list))}
	type group struct{ x, y, n float64 }
	near := map[string]*group{} // middle of each block, zone
	keys := func(e Entry) []string {
		var ks []string
		if e.block != "" {
			ks = append(ks, e.Location+"|"+e.zone+"|"+e.block)
		}
		if e.zone != "" {
			ks = append(ks, e.Location+"|"+e.zone)
		}
		return ks
	}
	var signs, others strings.Builder
	xs, ys := map[string][]float64{}, map[string][]float64{}
	var names []string
	drawn := map[[2]float64]bool{}
	for _, e := range list {
		if e.Lat == nil || e.Lng == nil || (e.Quality != CoordOK && e.Quality != CoordDerived) {
			continue
		}
		x, y, ok := Project(*e.Lat, *e.Lng)
		if !ok {
			continue
		}
		c.byID[e.ID] = Spot{X: x, Y: y, Near: e.Quality == CoordDerived}
		if e.Quality != CoordOK {
			continue // a copy of another place's coordinates: a light can stand there, but it adds no dot
		}
		for _, k := range keys(e) {
			if near[k] == nil {
				near[k] = &group{}
			}
			near[k].x, near[k].y, near[k].n = near[k].x+x, near[k].y+y, near[k].n+1
		}
		if _, seen := xs[e.Location]; !seen {
			names = append(names, e.Location)
		}
		xs[e.Location], ys[e.Location] = append(xs[e.Location], x), append(ys[e.Location], y)
		if at := [2]float64{x, y}; !drawn[at] {
			drawn[at] = true
			b := &others
			if e.Kind == KindSign {
				b = &signs
			}
			fmt.Fprintf(b, "M%.0f %.0fh0", x, y)
		}
	}
	for _, e := range list {
		if _, ok := c.byID[e.ID]; ok {
			continue
		}
		for _, k := range keys(e) {
			if g := near[k]; g != nil {
				c.byID[e.ID] = Spot{X: math.Round(g.x / g.n), Y: math.Round(g.y / g.n), Near: true}
				break
			}
		}
	}
	for _, n := range names {
		x0, x1 := span(xs[n])
		y0, y1 := span(ys[n])
		c.Regions = append(c.Regions, Region{Name: n, X: x0, Y: y0, W: x1 - x0, H: y1 - y0})
	}
	c.Signs, c.Others = signs.String(), others.String()
	return c
}

// span is where most of the values lie.
func span(v []float64) (lo, hi float64) {
	slices.Sort(v)
	cut := int(float64(len(v)) * regionTrim)
	return v[cut], v[len(v)-1-cut]
}

// Chart is the drawing of the places loaded last.
func (ix *Index) Chart() *Chart {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.chart
}

// Spot is where a call is on the chart: at its own coordinates when it has
// some, otherwise at its place.
func (c *Chart) Spot(lat, lng *float64, placeID int64) (Spot, bool) {
	s, ok := c.byID[placeID]
	if lat != nil && lng != nil {
		// A saved call carries its place's coordinates: those are no better than the place's.
		if x, y, in := Project(*lat, *lng); in && (!ok || x != s.X || y != s.Y) {
			return Spot{X: x, Y: y}, true
		}
	}
	return s, ok
}
