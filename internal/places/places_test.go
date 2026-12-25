package places

import (
	"encoding/csv"
	"strings"
	"testing"

	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/directory"
)

// Rows as they appear in the Maximo Mina export (trimmed to the columns used).
const minaExport = `<html><body><table>
<tr><td x:str>Location</td><td x:str>Description</td><td x:str>Type</td><td x:str>Location Block</td><td x:str>Zone Area</td><td x:str>Status</td><td x:str>Work Zone</td><td x:str>Latitude(Y)</td><td x:str>Longitude(X)</td><td x:str>Classification</td><td x:str>PARENT</td><td x:str>Site</td></tr>
<tr><td>منى</td><td>مشعر منى-كدانة</td><td>OPERATING</td><td></td><td></td><td>OPERATING</td><td></td><td></td><td></td><td></td><td></td><td>MINA</td></tr>
<tr><td>منى-مخيمات</td><td>مشعر منى-مخيمات</td><td>CAMPS</td><td></td><td></td><td>OPERATING</td><td></td><td></td><td></td><td></td><td>منى</td><td>MINA</td></tr>
<tr><td>منى-مخيمات-ج</td><td>مشعر منى-منطقة ج</td><td>ZONE</td><td></td><td></td><td>OPERATING</td><td></td><td></td><td></td><td></td><td>منى-مخيمات</td><td>MINA</td></tr>
<tr><td>منى-مخيمات-ج-80</td><td>مشعر منى-مخيم غير مطور-منطقة ج-مربع 80</td><td>BLOCK</td><td>مربع 80</td><td>منطقة ج</td><td>OPERATING</td><td></td><td></td><td></td><td>17</td><td>منى-مخيمات-ج</td><td>MINA</td></tr>
<tr><td>17/404</td><td>مشعر منى-مخيم غير مطور-منطقة ج-مربع 80-شاخص 17/404</td><td>UNDEVLOPSIGN</td><td>مربع 80</td><td>منطقة ج</td><td>OPERATING</td><td></td><td>21.407654</td><td>39.896377</td><td>17</td><td>منى-مخيمات-ج-80</td><td>MINA</td></tr>
<tr><td>18/406</td><td>مشعر منى-مخيم غير مطور-منطقة ج-مربع 80-شاخص 18/406</td><td>UNDEVLOPSIGN</td><td>مربع 80</td><td>منطقة ج</td><td>OPERATING</td><td></td><td>39.8961</td><td>21.4079</td><td>17</td><td>منى-مخيمات-ج-80</td><td>MINA</td></tr>
<tr><td>19/408</td><td>مشعر منى-مخيم غير مطور-منطقة ج-مربع 80-شاخص 19/408</td><td>UNDEVLOPSIGN</td><td>مربع 80</td><td>منطقة ج</td><td>OPERATING</td><td></td><td>24.1</td><td>46.7</td><td>17</td><td>منى-مخيمات-ج-80</td><td>MINA</td></tr>
<tr><td>311016</td><td>مشعر منى-مخيمات-منطقة ج-مربع 80-رقم الدورة-311016</td><td>WCN</td><td></td><td></td><td>OPERATING</td><td></td><td></td><td></td><td>15 \ 150190</td><td>17/404</td><td>MINA</td></tr>
<tr><td>005-M</td><td>مشروع التسمية والترقيم بالمشاعر المقدسة - مني</td><td>BOARDS</td><td></td><td></td><td>OPERATING</td><td>005WZ</td><td>21.41</td><td>39.89</td><td>08</td><td>منى</td><td>MINA</td></tr>
<tr><td>12/614</td><td>(مباسط) مشروع المباسط المطورة</td><td>OPERATING</td><td></td><td></td><td>DECOMMISSIONED</td><td></td><td>21.42</td><td>39.89</td><td>09 \ 090087</td><td>منى</td><td>MINA</td></tr>
<tr><td>KW</td><td>ابراج كدانة الوادي 6</td><td>OPERATING</td><td></td><td></td><td>OPERATING</td><td></td><td></td><td></td><td>30</td><td>منى</td><td>MINA</td></tr>
<tr><td>KW-E</td><td>ابراج كدانة الوادي 6، مبنى E</td><td>OPERATING</td><td></td><td></td><td>OPERATING</td><td></td><td></td><td></td><td>30</td><td>KW</td><td>MINA</td></tr>
<tr><td>KW-E-1</td><td>ابراج كدانة الوادي 6، مبنى E-الدور الأرضي</td><td>OPERATING</td><td></td><td></td><td>OPERATING</td><td></td><td></td><td></td><td>30</td><td>KW-E</td><td>MINA</td></tr>
</table></body></html>`

func build(t *testing.T) map[string]Place {
	t.Helper()
	rows, err := ReadExport(strings.NewReader(minaExport))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Place{}
	for _, p := range Build(rows) {
		out[p.Code] = p
	}
	return out
}

func TestBuildSignHierarchy(t *testing.T) {
	ps := build(t)
	p, ok := ps["17/404"]
	if !ok {
		t.Fatal("17/404 missing")
	}
	if p.Kind != KindSign || p.Location != "mina" || p.Zone != "منطقة ج" || p.Block != "مربع 80" || p.Label != "شاخص 17/404" {
		t.Errorf("17/404 = %+v", p)
	}
	if p.Developed == nil || *p.Developed {
		t.Errorf("17/404 should be غير مطور: %+v", p.Developed)
	}
	if p.Quality != CoordOK || *p.Lat != 21.407654 {
		t.Errorf("17/404 coords = %v %v %s", p.Lat, p.Lng, p.Quality)
	}
	if got := p.Context("منى"); got != "منى · منطقة ج · مربع 80 · غير مطور" {
		t.Errorf("context = %q", got)
	}
}

func TestBuildCoordinates(t *testing.T) {
	ps := build(t)
	if p := ps["18/406"]; p.Quality != CoordOK || *p.Lat != 21.4079 || *p.Lng != 39.8961 {
		t.Errorf("swapped X/Y not fixed: %+v", p)
	}
	// Outside the Mashaer: dropped, then filled from its block's neighbours? The block has
	// <4 located signs, so it falls back to the nearest located ancestor — none — and stays missing.
	if p := ps["19/408"]; p.Quality != CoordMissing || p.Lat != nil {
		t.Errorf("out-of-bbox coords kept: %+v", p)
	}
	// A toilet with no coordinates inherits its sign's.
	if p := ps["311016"]; p.Kind != KindWC || p.Quality != CoordDerived || *p.Lat != 21.407654 || p.Block != "مربع 80" {
		t.Errorf("311016 = %+v", p)
	}
}

func TestBuildFilters(t *testing.T) {
	ps := build(t)
	for _, code := range []string{"005-M", "12/614", "KW-E-1", "منى-مخيمات"} {
		if _, ok := ps[code]; ok {
			t.Errorf("%s should be dropped", code)
		}
	}
	if ps["KW"].Kind != KindFacility || ps["KW-E"].Kind != KindFacility {
		t.Error("towers and their buildings should be facilities")
	}
	if ps["منى-مخيمات-ج"].Kind != KindZone || ps["منى-مخيمات-ج"].Label != "منطقة ج" {
		t.Errorf("zone = %+v", ps["منى-مخيمات-ج"])
	}
}

func TestEnrichFromTickets(t *testing.T) {
	la, lo := 21.4076, 39.8963
	ps := []Place{
		{Location: "mina", Code: "1/15", Kind: KindSign, Quality: CoordMissing},
		{Location: "mina", Code: "52/50", Kind: KindSign, Lat: &la, Lng: &lo, Quality: CoordOK},
	}
	near := func(n int, lat, lng float64) []point {
		out := make([]point, n)
		for i := range out {
			out[i] = point{lat + float64(i)*1e-5, lng}
		}
		return out
	}
	tk := Tickets{
		"mina|1/15":  {Points: near(4, 21.420011, 39.883667), Blocks: map[string]int{"مربع 28د": 3}, Zones: map[string]int{"منطقة ب": 3}},
		"mina|52/50": {Points: near(5, 21.4120, 39.8963), Blocks: map[string]int{}, Zones: map[string]int{}},
	}
	Enrich(ps, tk)
	if p := ps[0]; p.Quality != CoordOK || p.Block != "مربع 28د" || p.Zone != "منطقة ب" {
		t.Errorf("1/15 not filled: %+v", p)
	}
	if ps[1].Quality != CoordSuspect {
		t.Errorf("contradicted point should be suspect: %+v", ps[1])
	}
}

func TestTSVRoundTrip(t *testing.T) {
	p := build(t)["17/404"]
	q, err := Parse(p.Fields())
	if err != nil {
		t.Fatal(err)
	}
	if q.Code != p.Code || q.Zone != p.Zone || *q.Lat != *p.Lat || *q.Developed != *p.Developed || q.Quality != p.Quality {
		t.Errorf("round trip: %+v → %+v", p, q)
	}
}

// What was typed is taken without Enter only when it cannot be anything else.
func TestSearchSure(t *testing.T) {
	ix := &Index{}
	add := func(loc, kind string, codes ...string) {
		for _, c := range codes {
			ix.list = append(ix.list, Entry{ID: int64(len(ix.list) + 1), Code: c, Kind: kind, Location: loc, code: c, key: c})
		}
	}
	add("منى", KindSign, "17/404", "17/40", "1/550", "15/50", "30/206", "2/112")
	add("منى", KindWC, "302061", "311016", "3110165")
	add("عرفات", KindSign, "17/404", "9/77", "2/1125")
	for _, c := range []struct {
		typed, first string
		sure         bool
	}{
		{"17/404", "17/404", true},
		{"17404", "17/404", true},  // no slash needed
		{"1740", "17/40", false},   // 17/404 is still possible
		{"17/40", "17/40", false},  // same
		{"1550", "1/550", false},   // or 15/50
		{"30206", "30/206", false}, // or toilet 302061
		{"30/206", "30/206", true},
		{"302061", "302061", true},
		{"311016", "311016", false}, // or 3110165
		{"3110165", "3110165", true},
		{"404", "17/404", false}, // only the end of a number
		{"2/112", "2/112", true}, // 2/1125 is in another place
		{"9/77", "9/77", false},  // not in منى
		{"2112", "2/112", true},
	} {
		got := ix.Search(c.typed, "منى", 12)
		if len(got) == 0 {
			t.Errorf("%s: nothing found", c.typed)
			continue
		}
		if got[0].Code != c.first || got[0].Sure != c.sure {
			t.Errorf("%s: first %s sure %v, want %s %v", c.typed, got[0].Code, got[0].Sure, c.first, c.sure)
		}
		if got[0].Sure && got[0].Location != "منى" {
			t.Errorf("%s: sure of a place in %s", c.typed, got[0].Location)
		}
	}
}

func realIndex(t *testing.T) *Index {
	t.Helper()
	f, err := db.SeedFS.Open("seed/places.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	r := csv.NewReader(f)
	r.Comma, r.FieldsPerRecord, r.LazyQuotes = '\t', -1, true
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	ix := &Index{}
	for i, rec := range recs[1:] {
		p, err := Parse(rec)
		if err != nil {
			t.Fatal(err)
		}
		ix.list = append(ix.list, Entry{ID: int64(i + 1), Code: p.Code, Kind: p.Kind, Label: p.Label, Location: p.Location,
			key: SearchKey(p), code: directory.Fold(p.Code), label: directory.Fold(p.Label)})
	}
	return ix
}

// A sign is taken as soon as nothing else fits, often before its last digit. The
// form goes on reading the digits, so taking it early may never leave the wrong
// place: whatever was taken and does not go on as typed is given back.
func TestSearchSureEarly(t *testing.T) {
	ix := realIndex(t)
	for typed, want := range map[string]string{"402": "40/204", "40": "", "404": "", "17404": "17/404"} {
		got := ix.Search(typed, "mina", 5)
		if sure := len(got) > 0 && got[0].Sure; sure != (want != "") || sure && got[0].Code != want {
			t.Errorf("%s: sure %v of %+v, want %q", typed, sure, got[:min(1, len(got))], want)
		}
	}
	signs, early := 0, 0
	for i, p := range ix.list {
		n := signNumber(p.Code)
		if p.Kind == KindWC {
			n = p.Code
		}
		if n == "" || (p.Kind == KindWC && i%9 != 0) {
			continue
		}
		if p.Kind == KindSign && p.Location == "mina" {
			signs++
		}
		for k := startSign; k <= len(n); k++ {
			got := ix.Search(n[:k], p.Location, 1)
			if len(got) == 0 || !got[0].Sure || got[0].ID == p.ID {
				if len(got) > 0 && got[0].Sure && p.Kind == KindSign && p.Location == "mina" && k < len(n) {
					early++
				}
				if len(got) > 0 && got[0].Sure {
					break
				}
				continue
			}
			if g := signNumber(got[0].Code); g == "" || strings.HasPrefix(g, n) {
				t.Errorf("typing %s (%s, %s) stops at %q with %s", n, p.Code, p.Location, n[:k], got[0].Code)
			}
		}
	}
	t.Logf("signs in منى: %d, known before the last digit: %d", signs, early)
}

// A sign typed in full without its slash comes before those that only end with
// the number: 225 is 2/25 before 45/225.
func TestSearchWholeSignFirst(t *testing.T) {
	ix := realIndex(t)
	for typed, want := range map[string]string{"225": "2/25", "188": "1/88", "2/25": "2/25", "404": "1/404"} {
		if got := ix.Search(typed, "mina", 3); len(got) == 0 || got[0].Code != want {
			t.Errorf("%s: got %+v, want %s first", typed, got, want)
		}
	}
	signs, shared := 0, 0
	for _, p := range ix.list {
		n := signNumber(p.Code)
		if p.Kind != KindSign || len(n) < startSign {
			continue
		}
		signs++
		got := ix.Search(n, p.Location, 1)
		if len(got) == 0 || signNumber(got[0].Code) != n || got[0].Location != p.Location {
			t.Errorf("%s in %s: got %+v", n, p.Location, got)
		} else if got[0].ID != p.ID {
			shared++ // 1/125 and 11/25 are typed alike; the list shows both
		}
	}
	t.Logf("signs: %d, sharing their digits with another: %d", signs, shared)
}
