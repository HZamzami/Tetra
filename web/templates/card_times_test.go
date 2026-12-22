package views

import (
	"reflect"
	"testing"
	"time"

	"github.com/HZamzami/tetra/internal/calls"
)

func TestSpan(t *testing.T) {
	const m, h, d = time.Minute, time.Hour, 24 * time.Hour
	for in, want := range map[time.Duration]string{
		8 * time.Second: "أقل من دقيقة", m: "دقيقة", 2 * m: "دقيقتان", 10 * m: "10 دقائق", 11 * m: "11 دقيقة", 38*m + 59*time.Second: "38 دقيقة",
		h: "ساعة", h + 12*m: "ساعة و12 دقيقة", 2*h + 5*m: "ساعتان و5 دقائق", 23 * h: "23 ساعة",
		d + 3*h: "يوم و3 ساعات", 18*d + 30*m: "18 يومًا", 100 * d: "100 يوم", 103 * d: "103 أيام",
	} {
		if got := span(in); got != want {
			t.Errorf("span(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestCardSteps(t *testing.T) {
	at := func(s string) *string { s = "2026-05-20 " + s; return &s }
	f := calls.Full{Call: calls.Call{Type: "incident", CalledAt: *at("16:42:06"), Status: StatusClosed, ClosedAt: at("17:20:06")}, Stations: []calls.StationState{
		{Prepared: true, PreparedAt: at("16:42:14")},
		{Prepared: true, PreparedAt: at("16:42:14"), Arrived: true, ArrivedAt: at("16:58:06")},
		{},
	}}
	want := []cardStep{{Name: "النداء", Clock: "16:42"}, {Name: "التحضير", Clock: "16:42", Gap: "أقل من دقيقة"}, {Name: "أول وصول", Clock: "16:58", Gap: "16 دقيقة"}, {Name: "الإغلاق", Clock: "17:20", Gap: "22 دقيقة"}}
	if got := cardSteps(f); !reflect.DeepEqual(got, want) {
		t.Errorf("steps = %v, want %v", got, want)
	}
	if got := cardTook(f); got != "38 دقيقة" {
		t.Errorf("took = %q", got)
	}

	// an old record says it arrived before the call: shown, but not measured
	f.Stations[1].ArrivedAt = at("16:00:00")
	if got := cardSteps(f); got[2].Gap != "" || got[3].Gap != "" {
		t.Errorf("gaps around an impossible arrival = %v", got)
	}

	// an unknown time is never guessed, nor is any length that depends on it
	f.Stations[1].ArrivedAt = nil
	want[2], want[3] = cardStep{Name: "أول وصول"}, cardStep{Name: "الإغلاق", Clock: "17:20"}
	if got := cardSteps(f); !reflect.DeepEqual(got, want) {
		t.Errorf("steps with an unknown arrival = %v, want %v", got, want)
	}
	late := "2026-06-07 17:20:06"
	f.ClosedAt = &late
	if got := cardSteps(f)[3]; got.Day != "2026-06-07" || cardTook(f) != "18 يومًا" {
		t.Errorf("closed weeks later = %v, %q", got, cardTook(f))
	}
	f.ClosedAt = nil
	if got := cardTook(f); got != "" {
		t.Errorf("took without a closing time = %q", got)
	}
}
