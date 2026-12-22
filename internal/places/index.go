package places

import (
	"context"
	"encoding/csv"
	"fmt"
	"log/slog"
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
	key      string
	code     string // folded code
	label    string // folded label
}

// Index keeps the active places in memory for the picker (≈5k rows).
type Index struct {
	mu   sync.RWMutex
	list []Entry
	byID map[int64]Entry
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
			Desc: r.Description, Lat: r.Latitude, Lng: r.Longitude, Quality: r.CoordQuality, key: r.SearchKey, code: directory.Fold(r.Code), label: directory.Fold(r.Label)}
		list[i] = e
		byID[e.ID] = e
	}
	ix.mu.Lock()
	ix.list, ix.byID = list, byID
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

// Search ranks places for what the operator typed: exact code, code prefix,
// sign number after the slash ("404" → 17/404), then every word in the text.
// Places in the current مشعر come first within a rank.
func (ix *Index) Search(query, location string, limit int) []Entry {
	q := directory.Fold(query)
	if q == "" {
		return nil
	}
	words := strings.Fields(q)
	type hit struct {
		e     Entry
		score int
	}
	var hits []hit
	ix.mu.RLock()
	for _, e := range ix.list {
		s := -1
		switch {
		case e.code == q, e.label == q:
			s = 0
		case strings.HasPrefix(e.code, q):
			s = 10
		case strings.HasSuffix(e.code, "/"+q):
			s = 20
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
	return out
}
