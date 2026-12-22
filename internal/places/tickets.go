package places

import (
	"io"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/HZamzami/tetra/internal/directory"
)

// Evidence is what Maximo service requests (Malik tickets) say about one
// location code: where reporters stood and which مربع / منطقة they named.
type Evidence struct {
	Points []point
	Blocks map[string]int
	Zones  map[string]int
}

// Tickets is ticket evidence keyed by "locationCode|maximoCode".
type Tickets map[string]*Evidence

// ReadTickets reads a "List of Service Requests" workbook (the season export
// mashaer-analytics uses). It takes every sheet that has Site, LOCATION and the
// coordinate columns, skipping repeated service-request numbers.
func ReadTickets(r io.Reader) (Tickets, int, error) {
	f, err := excelize.OpenReader(r)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	out := Tickets{}
	seen := map[string]bool{}
	for _, sheet := range f.GetSheetList() {
		rows, err := f.Rows(sheet)
		if err != nil {
			return nil, 0, err
		}
		var col map[string]int
		for rows.Next() {
			cells, err := rows.Columns()
			if err != nil {
				return nil, 0, err
			}
			if col == nil {
				col = map[string]int{}
				for i, h := range cells {
					col[directory.CleanText(h)] = i
				}
				if _, ok := col["LOCATION"]; !ok {
					break // not a service-request sheet
				}
				if _, ok := col["Latitude(Y)"]; !ok {
					break
				}
				continue
			}
			get := func(name string) string {
				if i, ok := col[name]; ok && i < len(cells) {
					return directory.CleanText(cells[i])
				}
				return ""
			}
			sr := get("Service Request")
			if sr == "" || seen[sr] {
				continue
			}
			seen[sr] = true
			loc, code := SiteLocation[get("Site")], get("LOCATION")
			if loc == "" || code == "" {
				continue
			}
			e := out[loc+"|"+code]
			if e == nil {
				e = &Evidence{Blocks: map[string]int{}, Zones: map[string]int{}}
				out[loc+"|"+code] = e
			}
			if b := get("المربع"); b != "" {
				e.Blocks[b]++
			}
			if z := get("المنطقة"); z != "" {
				e.Zones[z]++
			}
			la, e1 := strconv.ParseFloat(get("Latitude(Y)"), 64)
			lo, e2 := strconv.ParseFloat(get("Longitude(X)"), 64)
			if e1 == nil && e2 == nil {
				if inBox(la, lo) {
					e.Points = append(e.Points, point{la, lo})
				} else if inBox(lo, la) {
					e.Points = append(e.Points, point{lo, la})
				}
			}
		}
		_ = rows.Close()
	}
	return out, len(seen), nil
}

const (
	agreeM    = 150 // tickets within this of their median agree on a spot
	minAgree  = 3   // …and this many must agree
	conflictM = 300 // an "ok" Maximo point this far from the ticket consensus is suspect
)

// consensus returns the median of the reports if at least minAgree of them
// lie within agreeM of it.
func (e *Evidence) consensus() (point, bool) {
	if len(e.Points) < minAgree {
		return point{}, false
	}
	m := median(e.Points)
	n := 0
	for _, p := range e.Points {
		if Distance(p.lat, p.lng, m.lat, m.lng) <= agreeM {
			n++
		}
	}
	return m, n >= minAgree
}

// majority returns the most named value when it has ≥2 votes and ≥60% of them.
func majority(m map[string]int) string {
	best, total, n := "", 0, 0
	for k, v := range m {
		total += v
		if v > n || (v == n && k < best) {
			best, n = k, v
		}
	}
	if n >= 2 && n*5 >= total*3 {
		return best
	}
	return ""
}

// Enrich fills gaps from ticket evidence: a missing مربع / منطقة, and
// coordinates where Maximo has none, a derived guess, or an outlier. An "ok"
// Maximo point that clearly disagrees with the reporters becomes suspect.
func Enrich(ps []Place, t Tickets) map[string]int {
	stats := map[string]int{}
	for i := range ps {
		p := &ps[i]
		e := t[p.Location+"|"+p.Code]
		if e == nil {
			continue
		}
		stats["with tickets"]++
		if p.Block == "" && p.Kind != KindBlock && p.Kind != KindZone {
			if b := majority(e.Blocks); strings.HasPrefix(b, "مربع") {
				p.Block = b
				stats["block from tickets"]++
			}
		}
		if p.Zone == "" && p.Kind != KindZone {
			if z := majority(e.Zones); strings.HasPrefix(z, "منطقة") {
				p.Zone = z
				stats["zone from tickets"]++
			}
		}
		m, ok := e.consensus()
		if !ok {
			continue
		}
		switch p.Quality {
		case CoordMissing, CoordDerived, CoordSuspect:
			la, lo := m.lat, m.lng
			p.Lat, p.Lng, p.Quality = &la, &lo, CoordOK
			stats["coords from tickets"]++
		case CoordOK:
			if Distance(*p.Lat, *p.Lng, m.lat, m.lng) > conflictM {
				p.Quality = CoordSuspect
				stats["coords contradicted by tickets"]++
			} else {
				stats["coords confirmed by tickets"]++
			}
		}
	}
	return stats
}
