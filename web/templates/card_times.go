package views

import (
	"strconv"
	"time"

	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/clock"
)

// cardStep is one point on the card's timeline. Clock is empty when the step
// happened but nobody knows when; Gap is empty unless both ends are known. Day
// is set only when it is not the day of the call.
type cardStep struct {
	Name, Clock, Gap, Day string
}

// cardSteps is what happened to the call, in order: called, acknowledged,
// stations notified, first arrival, closed.
func cardSteps(f calls.Full) []cardStep {
	out := []cardStep{}
	prev := ""
	add := func(name string, at *string) {
		s := cardStep{Name: name}
		if at != nil && len(*at) >= 16 {
			s.Clock = (*at)[11:16]
			if day := (*at)[:10]; day != f.CalledAt[:10] {
				s.Day = day
			}
			if len(out) > 0 {
				s.Gap = between(prev, *at)
			}
			prev = *at
			if *at < f.CalledAt { // an old record that cannot be right: measure nothing from it
				prev = ""
			}
		} else {
			prev = ""
		}
		out = append(out, s)
	}
	add("النداء", &f.CalledAt)

	var ack, prep, arr *string
	acked, prepared, arrivals := false, 0, 0
	for _, p := range f.Parties {
		if p.Response == "responded" {
			acked, ack = true, earliest(ack, p.RespondedAt)
		}
	}
	for _, s := range f.Stations {
		if s.Prepared || s.Arrived {
			prepared++
			prep = earliest(prep, s.PreparedAt)
		}
		if s.Arrived {
			arrivals++
			arr = earliest(arr, s.ArrivedAt)
		}
	}
	if acked {
		add("الاستلام", ack)
	}
	if prepared > 0 {
		add("التحضير", prep)
	}
	if arrivals > 0 {
		name := "الوصول"
		if prepared > 1 {
			name = "أول وصول"
		}
		add(name, arr)
	}
	if f.Status == StatusClosed && !cardInstant(f) {
		add("الإغلاق", f.ClosedAt)
	}
	return out
}

// cardInstant: a radio check or a broadcast is over as soon as it is said.
func cardInstant(f calls.Full) bool {
	return f.Type != "incident" && f.ClosedAt != nil && *f.ClosedAt == f.CalledAt
}

// cardTook is how long the call was open, or "" when that is not known.
func cardTook(f calls.Full) string {
	if f.Status != StatusClosed || f.ClosedAt == nil || cardInstant(f) {
		return ""
	}
	return between(f.CalledAt, *f.ClosedAt)
}

// calledStations leaves out those linked to the code but never called.
func calledStations(f calls.Full) (out []calls.StationState, arrived int) {
	for _, s := range f.Stations {
		if s.Prepared || s.Arrived {
			out = append(out, s)
		}
		if s.Arrived {
			arrived++
		}
	}
	return out, arrived
}

func earliest(a, b *string) *string {
	if a == nil || (b != nil && *b < *a) {
		return b
	}
	return a
}

// between counts from the minutes the card shows, so that 16:42 to 16:58 is
// always 16 minutes.
func between(from, to string) string {
	a, err := clock.Parse(from)
	if err != nil {
		return ""
	}
	b, err := clock.Parse(to)
	if err != nil || b.Before(a) {
		return ""
	}
	return span(b.Truncate(time.Minute).Sub(a.Truncate(time.Minute)))
}

// span says a length of time in Arabic, in its two largest units.
func span(d time.Duration) string {
	m := int(d / time.Minute)
	days, hours, mins := m/1440, m/60%24, m%60
	day := count(days, "يوم", "يومان", "أيام", "يومًا")
	hour := count(hours, "ساعة", "ساعتان", "ساعات", "ساعة")
	min := count(mins, "دقيقة", "دقيقتان", "دقائق", "دقيقة")
	switch {
	case m == 0:
		return "أقل من دقيقة"
	case days > 0 && hours > 0:
		return day + " و" + hour
	case days > 0:
		return day
	case hours > 0 && mins > 0:
		return hour + " و" + min
	case hours > 0:
		return hour
	}
	return min
}

// count joins a number and its noun: 3–10 take the plural, 11–99 the singular.
func count(n int, one, two, few, many string) string {
	switch r := n % 100; {
	case n == 1:
		return one
	case n == 2:
		return two
	case r >= 3 && r <= 10:
		return strconv.Itoa(n) + " " + few
	case r >= 11:
		return strconv.Itoa(n) + " " + many
	}
	return strconv.Itoa(n) + " " + one
}
