package places

import (
	"strings"
	"testing"
)

func TestChart(t *testing.T) {
	ll := func(lat, lng float64) (*float64, *float64) { return &lat, &lng }
	mk := func(id int64, kind, block, quality string, lat, lng float64) Entry {
		la, lo := ll(lat, lng)
		if quality == CoordMissing {
			la, lo = nil, nil
		}
		return Entry{ID: id, Kind: kind, Location: "منى", Lat: la, Lng: lo, Quality: quality, zone: "منطقة ج", block: block}
	}
	c := newChart([]Entry{
		mk(1, KindSign, "مربع 80", CoordOK, 21.4100, 39.9000),
		mk(2, KindWC, "مربع 80", CoordOK, 21.4120, 39.9020),
		mk(3, KindSign, "مربع 80", CoordSuspect, 24.1, 46.7),
		mk(4, KindSign, "مربع 99", CoordMissing, 0, 0),
		mk(5, KindBlock, "مربع 80", CoordDerived, 21.4100, 39.9000),
		{ID: 6, Kind: KindZone, Location: "منى", Quality: CoordMissing},
	})
	if n := strings.Count(c.Signs, "M"); n != 1 {
		t.Errorf("signs drawn = %d, want 1 (%s)", n, c.Signs)
	}
	if n := strings.Count(c.Others, "M"); n != 1 {
		t.Errorf("other dots = %d, want 1: a copied coordinate adds none", n)
	}
	x1, y1, _ := Project(21.4100, 39.9000)
	x2, y2, _ := Project(21.4120, 39.9020)
	if x2 <= x1 || y2 >= y1 {
		t.Errorf("east must be right and north must be up: %v,%v then %v,%v", x1, y1, x2, y2)
	}
	for _, tt := range []struct {
		name string
		id   int64
		want Spot
		ok   bool
	}{
		{"its own coordinates", 1, Spot{X: x1, Y: y1}, true},
		{"not to be trusted: the middle of its block", 3, Spot{X: (x1 + x2) / 2, Y: (y1 + y2) / 2, Near: true}, true},
		{"nothing known in its block: its zone", 4, Spot{X: (x1 + x2) / 2, Y: (y1 + y2) / 2, Near: true}, true},
		{"copied from a neighbour", 5, Spot{X: x1, Y: y1, Near: true}, true},
		{"nothing at all", 6, Spot{}, false},
		{"no place", 0, Spot{}, false},
	} {
		got, ok := c.Spot(nil, nil, tt.id)
		if ok != tt.ok || absDiff(got.X, tt.want.X) > 1 || absDiff(got.Y, tt.want.Y) > 1 || got.Near != tt.want.Near {
			t.Errorf("%s: %+v %v, want %+v %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
	lat, lng := ll(21.4120, 39.9020)
	if got, _ := c.Spot(lat, lng, 1); got.X != x2 || got.Near {
		t.Errorf("a call's own coordinates come first: %+v", got)
	}
	lat, lng = ll(21.4100, 39.9000)
	if got, _ := c.Spot(lat, lng, 5); !got.Near {
		t.Error("coordinates that came from the place are no better than the place's")
	}
	far, away := ll(24.7, 46.7)
	if _, ok := c.Spot(far, away, 0); ok {
		t.Error("Riyadh is not on the chart")
	}
}

func absDiff(a, b float64) float64 { return max(a-b, b-a) }
