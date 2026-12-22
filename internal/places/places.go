// Package places turns Maximo "List of Locations" exports (one per مشعر) into
// the operational place list Tetra offers in its location picker: camp signs
// (شواخص), blocks (مربعات), zones, toilet blocks and key facilities, each with
// its مشعر › منطقة › مربع context and checked coordinates.
package places

import (
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/HZamzami/tetra/internal/directory"
)

// Kinds of place (places.kind).
const (
	KindSign     = "sign"
	KindBlock    = "block"
	KindZone     = "zone"
	KindWC       = "wc"
	KindFacility = "facility"
)

// Coordinate quality (places.coord_quality).
const (
	CoordOK      = "ok"      // inside the Mashaer bbox and near its neighbours
	CoordSuspect = "suspect" // valid numbers but far from its block / مشعر
	CoordDerived = "derived" // missing in Maximo; copied from the nearest located ancestor or block
	CoordMissing = "missing"
)

// SiteLocation maps the Maximo site to locations.code.
var SiteLocation = map[string]string{"MINA": "mina", "ARAFAT": "arafat", "MUZDALFA": "muzdalifa", "EXTERNAL": "external"}

// Place is one row of internal/db/seed/places.tsv.
type Place struct {
	Location    string // locations.code
	Code        string // Maximo location id, e.g. 17/404, 311016, 22-01
	Kind        string
	Label       string // short display name: شاخص 17/404, دورة مياه 311016
	Description string // Maximo description, cleaned
	Zone        string // منطقة ج, منطقة AR01
	Block       string // مربع 80
	Developed   *bool  // مخيم مطور / غير مطور (camps only)
	Parent      string
	Lat, Lng    *float64
	Quality     string
}

// Row is one Maximo export row keyed by header.
type Row map[string]string

// ReadExport parses a Maximo HTML ".xls" export.
func ReadExport(r io.Reader) ([]Row, error) {
	z := html.NewTokenizer(r)
	var rows [][]string
	var row []string
	var cell *strings.Builder
	for {
		switch z.Next() {
		case html.ErrorToken:
			if errors.Is(z.Err(), io.EOF) {
				if len(rows) == 0 {
					return nil, fmt.Errorf("no table rows")
				}
				head := rows[0]
				out := make([]Row, 0, len(rows)-1)
				for _, cells := range rows[1:] {
					m := Row{}
					for i, h := range head {
						if i < len(cells) {
							m[h] = cells[i]
						}
					}
					out = append(out, m)
				}
				return out, nil
			}
			return nil, z.Err()
		case html.StartTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "tr":
				row = []string{}
			case "td", "th":
				cell = &strings.Builder{}
			}
		case html.TextToken:
			if cell != nil {
				cell.Write(z.Text())
			}
		case html.EndTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "td", "th":
				if cell != nil && row != nil {
					row = append(row, directory.CleanText(cell.String()))
				}
				cell = nil
			case "tr":
				if row != nil {
					rows = append(rows, row)
				}
				row = nil
			}
		}
	}
}

// classes kept as facilities (Maximo classification group → meaning).
var facilityClass = map[string]bool{
	"02": true, // قطار المشاعر
	"10": true, // جبل الرحمة
	"14": true, // النقل الترددي
	"21": true, // منشأة الجمرات
	"22": true, // مباني كدانة
	"30": true, // أبراج كدانة (towers and their buildings)
	"38": true, // استراحات الحجاج
	"43": true, // مراكز الانطلاق والطوارئ والصيانة
	"44": true, // ساحة مسجد نمرة
	"46": true, // المباني الإدارية
}

// Parts of a building, too fine for the call form.
var roomWords = []string{"الطابق", "الدور", "غرفة", "السطح", "مصعد", "سلم", "مصلى", "الممرات"}

// dropped: projects, naming boards, shops, external companies' assets.
var droppedClass = map[string]bool{"04": true, "08": true, "09": true, "16": true}

func class2(r Row) string {
	c := strings.TrimSpace(r["Classification"])
	if len(c) >= 2 {
		return c[:2]
	}
	return c
}

// signCode matches a camp sign number: 17/404, 02/115, C34/72.
var signCode = regexp.MustCompile(`^[A-Z]?\d+/\d+$`)

// kind decides whether a row is an operational place and what kind.
// signParents holds codes that other signs hang under (group rows, not signs).
func kind(r Row, byCode map[string]Row, signParents map[string]bool) string {
	t, c, code, desc := r["Type"], class2(r), r["Location"], r["Description"]
	switch {
	case r["Status"] == "DECOMMISSIONED", code == "":
		return ""
	case t == "BOARDS" || t == "CST" || t == "HOLDING" || t == "CAMPS" || droppedClass[c]:
		return ""
	case strings.Contains(t, "SIGN") || (strings.Contains(desc, "شاخص") && (c == "17" || c == "18")):
		// Some real signs carry only a generic description ("مخيمات اسكان الحجاج بمنى - غير المطورة");
		// their مربع / منطقة then come from the service tickets (Enrich).
		if signCode.MatchString(code) && !signParents[code] {
			return KindSign
		}
		return ""
	case t == "BLOCK" || t == "OLDBLOCK":
		return KindBlock
	case t == "ZONE" || t == "07-ZONE":
		switch c {
		case "00": // mist-pole cooling zones are assets, not places
			return ""
		case "02":
			return KindFacility
		}
		return KindZone
	case strings.Contains(t, "WC") || (c == "15" && strings.ContainsAny(code, "0123456789")):
		return KindWC
	case facilityClass[c]:
		// The facility and one level below (e.g. a train station, a Jamarat plaza);
		// deeper rows are floors and rooms. Admin buildings: the building only.
		for _, w := range roomWords {
			if strings.Contains(desc, w) {
				return ""
			}
		}
		p := byCode[r["PARENT"]]
		if p == nil || class2(p) != c {
			return KindFacility
		}
		if c == "46" {
			return ""
		}
		if gp := byCode[p["PARENT"]]; gp == nil || class2(gp) != c {
			return KindFacility
		}
	}
	return ""
}

// Build converts one export (one Maximo site) to places.
func Build(rows []Row) []Place {
	byCode := make(map[string]Row, len(rows))
	signParents := map[string]bool{}
	for _, r := range rows {
		byCode[r["Location"]] = r
		if strings.Contains(r["Type"], "SIGN") {
			signParents[r["PARENT"]] = true
		}
	}
	var out []Place
	for _, r := range rows {
		k := kind(r, byCode, signParents)
		if k == "" {
			continue
		}
		loc := SiteLocation[r["Site"]]
		if loc == "" {
			continue
		}
		p := Place{Location: loc, Code: r["Location"], Kind: k, Description: r["Description"], Parent: r["PARENT"]}
		p.Zone, p.Block = hierarchy(r, byCode)
		p.Developed = developed(r, byCode)
		p.Label = label(p)
		p.Lat, p.Lng, p.Quality = coords(r)
		out = append(out, p)
	}
	checkCoords(out, byCode)
	return out
}

func hierarchy(r Row, byCode map[string]Row) (zone, block string) {
	zone, block = r["Zone Area"], r["Location Block"]
	for x, n := r, 0; x != nil && n < 10; x, n = byCode[x["PARENT"]], n+1 {
		if block == "" && (x["Type"] == "BLOCK" || x["Type"] == "OLDBLOCK") {
			block = x["Location Block"]
			if block == "" {
				block = lastPart(x["Description"])
			}
		}
		if zone == "" && x["Type"] == "ZONE" && class2(x) != "00" && n > 0 {
			zone = lastPart(x["Description"])
		}
		if zone == "" && x["Zone Area"] != "" {
			zone = x["Zone Area"]
		}
	}
	if zone == "" {
		if wz := r["Work Zone"]; len(wz) == 4 && (strings.HasPrefix(wz, "AR") || strings.HasPrefix(wz, "MZ") || strings.HasPrefix(wz, "MN")) {
			zone = "منطقة " + wz
		}
	}
	// "Zone Area" / "Location Block" sometimes hold a building or swap roles; keep only real ones.
	if zone == "" && strings.HasPrefix(block, "منطقة") {
		zone = block
	}
	if !strings.HasPrefix(block, "مربع") {
		block = ""
	}
	if !strings.HasPrefix(zone, "منطقة") {
		zone = ""
	}
	return directory.CleanText(zone), directory.CleanText(block)
}

// lastPart: "مشعر منى-منطقة أ" → "منطقة أ"; "مشعرعرفات-منطقةAR02" → "منطقة AR02".
func lastPart(desc string) string {
	parts := strings.Split(desc, "-")
	s := strings.TrimSpace(parts[len(parts)-1])
	if strings.HasPrefix(s, "منطقة") && !strings.HasPrefix(s, "منطقة ") {
		s = "منطقة " + strings.TrimPrefix(s, "منطقة")
	}
	if strings.HasPrefix(s, "مربع") && !strings.HasPrefix(s, "مربع ") {
		s = "مربع " + strings.TrimPrefix(s, "مربع")
	}
	return s
}

func developed(r Row, byCode map[string]Row) *bool {
	t, f := true, false
	for x, n := r, 0; x != nil && n < 4; x, n = byCode[x["PARENT"]], n+1 {
		d := strings.ReplaceAll(x["Description"], " ", "")
		switch {
		case strings.Contains(d, "غيرمطور"), strings.Contains(x["Type"], "UNDEVLOP"):
			return &f
		case strings.Contains(d, "مخيممطور"), strings.HasPrefix(x["Type"], "DEVLOP"):
			return &t
		}
		switch class2(x) {
		case "17":
			return &f
		case "18":
			return &t
		}
	}
	return nil
}

func label(p Place) string {
	switch p.Kind {
	case KindSign:
		return "شاخص " + p.Code
	case KindWC:
		return "دورة مياه " + p.Code
	case KindBlock:
		if p.Block != "" {
			return p.Block
		}
		return lastPart(p.Description)
	case KindZone:
		return lastPart(p.Description)
	}
	parts := strings.Split(p.Description, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, " · ")
}

// Mashaer bounding box (same as mashaer-analytics' ingest check).
const minLat, maxLat, minLng, maxLng = 21.30, 21.47, 39.84, 40.03

func inBox(lat, lng float64) bool {
	return lat >= minLat && lat <= maxLat && lng >= minLng && lng <= maxLng
}

func coords(r Row) (*float64, *float64, string) {
	lat, e1 := strconv.ParseFloat(r["Latitude(Y)"], 64)
	lng, e2 := strconv.ParseFloat(r["Longitude(X)"], 64)
	switch {
	case e1 != nil || e2 != nil:
		return nil, nil, CoordMissing
	case inBox(lat, lng):
		return &lat, &lng, CoordOK
	case inBox(lng, lat): // X and Y swapped
		return &lng, &lat, CoordOK
	}
	return nil, nil, CoordMissing
}

// Distance in metres (equirectangular; fine at this scale).
func Distance(lat1, lng1, lat2, lng2 float64) float64 {
	x := (lng2 - lng1) * math.Cos((lat1+lat2)/2*math.Pi/180)
	y := lat2 - lat1
	return math.Sqrt(x*x+y*y) * 111_195
}

type point struct{ lat, lng float64 }

func median(ps []point) point {
	la, lo := make([]float64, len(ps)), make([]float64, len(ps))
	for i, p := range ps {
		la[i], lo[i] = p.lat, p.lng
	}
	sort.Float64s(la)
	sort.Float64s(lo)
	return point{la[len(la)/2], lo[len(lo)/2]}
}

const (
	maxFromBlockM = 1500 // a sign further than this from its block's median is suspect
	maxFromSiteM  = 6000 // …or this far from its مشعر's median
)

// checkCoords flags outliers and fills missing coordinates from the nearest
// located ancestor or, failing that, the block's median.
func checkCoords(ps []Place, byCode map[string]Row) {
	byBlock := map[string][]point{}
	var site []point
	for _, p := range ps {
		if p.Quality == CoordOK {
			site = append(site, point{*p.Lat, *p.Lng})
			if p.Block != "" {
				byBlock[p.Zone+"|"+p.Block] = append(byBlock[p.Zone+"|"+p.Block], point{*p.Lat, *p.Lng})
			}
		}
	}
	if len(site) == 0 {
		return
	}
	center := median(site)
	blockMed := map[string]point{}
	for k, v := range byBlock {
		if len(v) >= 4 {
			blockMed[k] = median(v)
		}
	}
	for i := range ps {
		p := &ps[i]
		if p.Quality != CoordOK {
			continue
		}
		if m, ok := blockMed[p.Zone+"|"+p.Block]; ok && Distance(*p.Lat, *p.Lng, m.lat, m.lng) > maxFromBlockM {
			p.Quality = CoordSuspect
		} else if Distance(*p.Lat, *p.Lng, center.lat, center.lng) > maxFromSiteM && p.Location != "external" {
			p.Quality = CoordSuspect
		}
	}
	good := map[string]point{}
	for _, p := range ps {
		if p.Quality == CoordOK {
			good[p.Code] = point{*p.Lat, *p.Lng}
		}
	}
	for i := range ps {
		p := &ps[i]
		if p.Quality != CoordMissing {
			continue
		}
		var src *point
		for x, n := byCode[p.Parent], 0; x != nil && n < 6; x, n = byCode[x["PARENT"]], n+1 {
			if g, ok := good[x["Location"]]; ok {
				src = &g
				break
			}
			if la, lo, q := coords(x); q == CoordOK {
				src = &point{*la, *lo}
				break
			}
		}
		if src == nil {
			if m, ok := blockMed[p.Zone+"|"+p.Block]; ok {
				src = &m
			}
		}
		if src != nil {
			la, lo := src.lat, src.lng
			p.Lat, p.Lng, p.Quality = &la, &lo, CoordDerived
		}
	}
}

// Header is the places.tsv header.
var Header = []string{"location", "code", "kind", "label", "description", "zone", "block", "developed", "parent", "lat", "lng", "coord_quality"}

// Fields renders a place as a TSV record.
func (p Place) Fields() []string {
	dev := ""
	if p.Developed != nil {
		dev = "0"
		if *p.Developed {
			dev = "1"
		}
	}
	f := func(v *float64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatFloat(*v, 'f', 6, 64)
	}
	clean := func(s string) string { return strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s) }
	return []string{p.Location, clean(p.Code), p.Kind, clean(p.Label), clean(p.Description), p.Zone, p.Block, dev, clean(p.Parent), f(p.Lat), f(p.Lng), p.Quality}
}

// Parse reads a places.tsv record back.
func Parse(rec []string) (Place, error) {
	if len(rec) < len(Header) {
		return Place{}, fmt.Errorf("want %d fields, got %d", len(Header), len(rec))
	}
	p := Place{Location: rec[0], Code: rec[1], Kind: rec[2], Label: rec[3], Description: rec[4], Zone: rec[5], Block: rec[6], Parent: rec[8], Quality: rec[11]}
	switch rec[7] {
	case "1":
		t := true
		p.Developed = &t
	case "0":
		f := false
		p.Developed = &f
	}
	if la, err := strconv.ParseFloat(rec[9], 64); err == nil {
		if lo, err := strconv.ParseFloat(rec[10], 64); err == nil {
			p.Lat, p.Lng = &la, &lo
		}
	}
	return p, nil
}

// Context is the one-line hierarchy shown on the call form: منى · منطقة ج · مربع 80 · غير مطور.
func (p Place) Context(locName string) string {
	parts := []string{locName}
	if p.Zone != "" {
		parts = append(parts, p.Zone)
	}
	if p.Block != "" && p.Kind != KindBlock {
		parts = append(parts, p.Block)
	}
	if p.Developed != nil {
		if *p.Developed {
			parts = append(parts, "مطور")
		} else {
			parts = append(parts, "غير مطور")
		}
	}
	return strings.Join(parts, " · ")
}

// UniqueLabels appends the code to labels that repeat within a مشعر (nine
// kiosks all described "ساحات مسجد نمرة") so the operator can tell them apart.
func UniqueLabels(ps []Place) {
	n := map[string]int{}
	for _, p := range ps {
		n[p.Location+"|"+p.Label]++
	}
	for i, p := range ps {
		if n[p.Location+"|"+p.Label] > 1 && !strings.Contains(p.Label, p.Code) {
			ps[i].Label = p.Label + " · " + p.Code
		}
	}
}
