package shift

import (
	"testing"
	"time"
)

func TestFor(t *testing.T) {
	cases := []struct {
		clock, want string
	}{
		{"10:00:00", "صباحية"}, {"17:59:59", "صباحية"}, {"18:00", "مسائية"}, {"23:59", "مسائية"},
		{"00:00", "مسائية"}, {"01:59", "مسائية"}, {"02:00", "ليلية"}, {"09:59", "ليلية"},
	}
	for _, c := range cases {
		if got := ForClock(Defaults, c.clock); got != c.want {
			t.Errorf("ForClock(%s) = %s, want %s", c.clock, got, c.want)
		}
	}
	if got := ForClock(Defaults, "nope"); got != "" {
		t.Errorf("bad clock should be empty, got %q", got)
	}
	if got := For(nil, 10); got != "" {
		t.Errorf("no shifts should be empty, got %q", got)
	}
}

func TestStartedAt(t *testing.T) {
	day := func(d, h, m int) time.Time { return time.Date(2026, 5, d, h, m, 0, 0, time.UTC) }
	for _, c := range []struct{ now, want time.Time }{
		{day(20, 10, 0), day(20, 10, 0)}, {day(20, 17, 59), day(20, 10, 0)}, {day(20, 23, 0), day(20, 18, 0)},
		{day(21, 1, 30), day(20, 18, 0)}, {day(21, 2, 0), day(21, 2, 0)}, {day(21, 9, 0), day(21, 2, 0)},
	} {
		if got := StartedAt(Defaults, c.now); !got.Equal(c.want) {
			t.Errorf("StartedAt(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}
