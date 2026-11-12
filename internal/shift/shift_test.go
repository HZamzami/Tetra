package shift

import "testing"

func TestFor(t *testing.T) {
	cases := []struct {
		clock, want string
	}{
		{"06:00:00", "أ"}, {"13:59:59", "أ"}, {"14:00", "ب"}, {"21:59", "ب"},
		{"22:00", "ج"}, {"23:59", "ج"}, {"00:00", "ج"}, {"05:59", "ج"},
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
