package places

import (
	"context"
	"encoding/csv"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
)

// Sync loads seed/places.tsv into the places table on every boot: rows are
// upserted by (location, code) and rows no longer in the file are deactivated.
// Places are reference data (never edited in the app), so this is idempotent.
func Sync(ctx context.Context, d *db.DB, log *slog.Logger) error {
	f, err := db.SeedFS.Open("seed/places.tsv")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	r := csv.NewReader(f)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	recs, err := r.ReadAll()
	if err != nil {
		return err
	}
	if len(recs) < 2 {
		return nil
	}
	locs, err := d.Q.ListLocations(ctx)
	if err != nil {
		return err
	}
	locID := map[string]int64{}
	for _, l := range locs {
		locID[l.Code] = l.ID
	}
	n := 0
	err = d.Tx(ctx, func(q *gen.Queries) error {
		if err := q.DeactivatePlaces(ctx); err != nil {
			return err
		}
		for i, rec := range recs[1:] {
			p, err := Parse(rec)
			if err != nil {
				return fmt.Errorf("places.tsv line %d: %w", i+2, err)
			}
			lid, ok := locID[p.Location]
			if !ok {
				continue
			}
			var dev *int64
			if p.Developed != nil {
				v := int64(0)
				if *p.Developed {
					v = 1
				}
				dev = &v
			}
			if err := q.UpsertPlace(ctx, gen.UpsertPlaceParams{
				LocationID: lid, Code: p.Code, Kind: p.Kind, Label: p.Label, Description: p.Description,
				ZoneAr: p.Zone, BlockAr: p.Block, IsDeveloped: dev, ParentCode: p.Parent,
				Latitude: p.Lat, Longitude: p.Lng, CoordQuality: p.Quality, SearchKey: SearchKey(p),
			}); err != nil {
				return fmt.Errorf("place %s %s: %w", p.Location, p.Code, err)
			}
			n++
		}
		return nil
	})
	if err == nil {
		log.Info("places synced", "count", n)
	}
	return err
}

// SearchKey is the folded text a place is found by.
func SearchKey(p Place) string {
	return directory.Fold(strings.Join([]string{p.Code, p.Label, p.Zone, p.Block, p.Description}, " "))
}

// Entry is a place as the call form sees it.
type Entry struct {
	ID       int64    `json:"id"`
	Code     string   `json:"code"`
	Kind     string   `json:"kind"`
	Label    string   `json:"label"`
	Location string   `json:"location"` // Arabic name (منى)
	Context  string   `json:"context"`  // منى · منطقة ج · مربع 80 · غير مطور
	Desc     string   `json:"desc"`
	Lat      *float64 `json:"lat"`
	Lng      *float64 `json:"lng"`
	Quality  string   `json:"quality"`
	Sure     bool     `json:"sure,omitempty"` // what was typed can only be this place: no need for Enter
	key      string
	code     string // folded code
	label    string // folded label
	zone     string
	block    string
}

// Index keeps the active places in memory for the picker (≈5k rows).
type Index struct {
	mu    sync.RWMutex
	list  []Entry
	byID  map[int64]Entry
	chart *Chart
}

func (ix *Index) Load(ctx context.Context, q *gen.Queries) error {
	rows, err := q.ListPlaces(ctx)
	if err != nil {
		return err
	}
	list := make([]Entry, len(rows))
	byID := make(map[int64]Entry, len(rows))
	for i, r := range rows {
		p := Place{Code: r.Code, Kind: r.Kind, Zone: r.ZoneAr, Block: r.BlockAr}
		if r.IsDeveloped != nil {
			v := *r.IsDeveloped == 1
			p.Developed = &v
		}
		e := Entry{ID: r.ID, Code: r.Code, Kind: r.Kind, Label: r.Label, Location: r.Location, Context: p.Context(r.Location),
			Desc: r.Description, Lat: r.Latitude, Lng: r.Longitude, Quality: r.CoordQuality, key: r.SearchKey, code: directory.Fold(r.Code), label: directory.Fold(r.Label), zone: r.ZoneAr, block: r.BlockAr}
		list[i] = e
		byID[e.ID] = e
	}
	chart := newChart(list)
	ix.mu.Lock()
	ix.list, ix.byID, ix.chart = list, byID, chart
	ix.mu.Unlock()
	return nil
}

func (ix *Index) Get(id int64) (Entry, bool) {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	e, ok := ix.byID[id]
	return e, ok
}

// Find resolves a Maximo code, preferring the given location (Arabic name).
func (ix *Index) Find(code, location string) (Entry, bool) {
	c := directory.Fold(code)
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	var other *Entry
	for i := range ix.list {
		if ix.list[i].code == c {
			if ix.list[i].Location == location || location == "" {
				return ix.list[i], true
			}
			if other == nil {
				other = &ix.list[i]
			}
		}
	}
	if other != nil {
		return *other, true
	}
	return Entry{}, false
}

var kindRank = map[string]int{KindSign: 0, KindWC: 1, KindFacility: 2, KindBlock: 3, KindZone: 4}

// bareSign is the shortest number read as a sign typed without its slash (17404 → 17/404).
const bareSign = 4

// signNumber is a sign's number as it is typed without the slash; empty for anything else.
func signNumber(code string) string {
	a, b, ok := strings.Cut(code, "/")
	if n := a + b; ok && a != "" && b != "" && strings.Trim(n, "0123456789") == "" {
		return n
	}
	return ""
}

// startsNumber: some number in the text begins with n. Nobody types a number from its middle.
func startsNumber(text, n string) bool {
	for at := 0; ; {
		i := strings.Index(text[at:], n)
		if i < 0 {
			return false
		}
		if at += i; at == 0 || text[at-1] < '0' || text[at-1] > '9' {
			return true
		}
		at++
	}
}

// startSign is the shortest beginning of a sign, typed without its slash, that
// is looked up (402 → 40/204, and also …/402).
const startSign = 3

// Search ranks places for what the operator typed: exact code, code prefix,
// sign number after the slash ("404" → 17/404), then every word in the text.
// Places in the current مشعر come first within a rank. The first one is Sure
// when no other place there has this number or a longer one that starts with it,
// or when a number still being typed can only become this one.
func (ix *Index) Search(query, location string, limit int) []Entry {
	q := directory.Fold(query)
	if q == "" {
		return nil
	}
	words := strings.Fields(q)
	digits := strings.Trim(q, "0123456789") == ""
	bare := digits && len(q) >= bareSign
	start := digits && len(q) >= startSign
	here, only := 0, Entry{}    // how many in this مشعر the text could mean, and the last of them
	exact, longer := 0, 0       // places here with this number, and with one that starts with it
	asSign, toilets := false, 0 // 30206 may be sign 30/206, or a toilet number still being typed
	type hit struct {
		e     Entry
		score int
	}
	var hits []hit
	ix.mu.RLock()
	for _, e := range ix.list {
		s, noSlash := -1, ""
		if start && strings.Contains(e.code, "/") {
			noSlash = strings.ReplaceAll(e.code, "/", "")
		}
		if e.Location == location {
			switch {
			case e.code == q:
				exact++
			case noSlash == q:
				exact++
				asSign = true
			case strings.HasPrefix(e.code, q), start && strings.HasPrefix(noSlash, q):
				longer++
			case bare && noSlash == "" && len(e.code) > len(q) && strings.HasPrefix(e.code, q[:3]):
				toilets++
			}
		}
		switch {
		case e.code == q, e.label == q:
			s = 0
		case noSlash == q && bare:
			s = 1
		case strings.HasPrefix(e.code, q):
			s = 10
		case bare && strings.HasPrefix(noSlash, q):
			s = 11
		case start && noSlash == q:
			s = 12 // 225 is all of 2/25, and only the end of 45/225
		case strings.HasSuffix(e.code, "/"+q):
			s = 20
		case start && strings.HasPrefix(noSlash, q):
			s = 21
		case len(words) > 1 && strings.Contains(e.key, q):
			s = 25 // the whole phrase: "مربع 80" before signs merely holding 80 somewhere
		default:
			all := true
			for _, w := range words {
				if !strings.Contains(e.key, w) {
					all = false
					break
				}
			}
			if all {
				s = 30
			}
		}
		if s < 0 {
			continue
		}
		if e.Location != location {
			s += 5
		} else if s < 30 || !digits || startsNumber(e.key, q) {
			here++
			only = e
		}
		s = s*10 + kindRank[e.Kind]
		hits = append(hits, hit{e, s})
	}
	ix.mu.RUnlock()
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		return len(hits[i].e.Code) < len(hits[j].e.Code)
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Entry, len(hits))
	for i, h := range hits {
		out[i] = h.e
	}
	switch {
	case len(out) == 0:
	case exact == 1 && longer == 0 && (!asSign || bare && toilets == 0):
		out[0].Sure = true
	case start && here == 1 && toilets == 0 && strings.HasPrefix(signNumber(only.Code), q):
		// The only one here comes before any in another مشعر.
		out = slices.DeleteFunc(out, func(e Entry) bool { return e.ID == only.ID })
		only.Sure = true
		out = slices.Insert(out, 0, only)
	}
	return out
}
