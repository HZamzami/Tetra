package shift

import "testing"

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
