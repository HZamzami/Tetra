package calls

import (
	"slices"
	"time"

	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/directory"
)

// Calls are mostly written up after they end, so the time of saving says
// nothing about when a station arrived or a call was closed. The operator gives
// the times; one left empty is stored as unknown, never guessed.

// lateAfter is how long before the form was started a call must have happened
// to count as written up later.
const lateAfter = 5 * time.Minute

// clockSkew is how far ahead of the server an operator's PC clock may run.
const clockSkew = 5 * time.Minute

// TimeEdit corrects when a saved log line happened ("" = not known).
type TimeEdit struct {
	ID int64
	At string
}

// timeReader resolves the times given for one call and collects what is wrong
// with them.
type timeReader struct {
	called, now time.Time
	errs        []string
}

func (r *timeReader) fail(what, why string) { r.errs = append(r.errs, what+": "+why) }

// read accepts "15:04" (the first such time from the call onwards, so 00:10 on
// a 23:50 call is the next day), "2006-01-02 15:04" or a full timestamp.
// It returns nil when the time is not known.
func (r *timeReader) read(what, raw string) *string {
	raw = directory.Fold(raw)
	if raw == "" {
		return nil
	}
	calledMinute := r.called.Truncate(time.Minute)
	t, err := clock.Parse(raw)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02 15:04", raw, clock.Loc)
	}
	clockOnly := false
	if err != nil {
		var c time.Time
		if c, err = time.Parse("15:04", raw); err == nil {
			clockOnly = true
			t = time.Date(r.called.Year(), r.called.Month(), r.called.Day(), c.Hour(), c.Minute(), 0, 0, clock.Loc)
			if t.Before(calledMinute) {
				t = t.AddDate(0, 0, 1)
			}
		}
	}
	switch {
	case err != nil:
		r.fail(what, "الوقت غير صحيح")
		return nil
	case t.Before(calledMinute):
		r.fail(what, "قبل وقت النداء")
		return nil
	case t.Sub(r.now) > clockSkew:
		if clockOnly {
			r.fail(what, "قبل وقت النداء أو لم يأتِ بعد")
		} else {
			r.fail(what, "لم يأتِ بعد")
		}
		return nil
	}
	if t.After(r.now) {
		t = r.now
	}
	if t.Before(r.called) { // same minute, typed without seconds
		t = r.called
	}
	return clock.Ptr(t)
}

// step resolves one step of a station or party: a step already saved keeps its
// time, a new one takes the time given.
func (r *timeReader) step(on, was bool, saved *string, what, raw string) (at *string, isNew bool) {
	if !on {
		return nil, false
	}
	if was {
		return saved, false
	}
	return r.read(what, raw), true
}

// inOrder reports an arrival recorded before its own dispatch.
func (r *timeReader) inOrder(what string, prepared, arrived *string) {
	if prepared != nil && arrived != nil && *arrived < *prepared {
		r.fail(what, "وقت الوصول قبل وقت التحضير")
	}
}

func sameTime(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// earliest returns the first known time, nil when none is known.
func earliest(ts ...*string) *string {
	var out *string
	for _, t := range ts {
		if t != nil && (out == nil || *t < *out) {
			out = t
		}
	}
	return out
}

// time is when the event happened, nil when not known.
func (e Event) time() *string {
	if !e.TimeKnown {
		return nil
	}
	return &e.At
}

// timeFix is a saved event with its corrected time.
type timeFix struct {
	Event
	old *string
}

func (f timeFix) String() string {
	show := func(t *string) string {
		if t == nil {
			return "غير معروف"
		}
		return *t
	}
	return "وقت «" + f.Text + "»: " + show(f.old) + " ← " + show(f.time())
}

// correctTimes applies the operator's corrections to the events and to the
// party, station and status times those events recorded. Notes belong to their
// author; the first line follows the call time.
func (f *Full) correctTimes(r *timeReader, edits []TimeEdit, userID int64) []timeFix {
	f.dropDerivedTimes()
	var out []timeFix
	for _, ed := range edits {
		i := slices.IndexFunc(f.Events, func(e Event) bool { return e.ID == ed.ID })
		if i < 0 {
			continue
		}
		e := &f.Events[i]
		if e.Kind == "received" || (e.Kind == "note" && e.UserID != userID) {
			continue
		}
		fix := timeFix{old: e.time()}
		if fix.old != nil {
			was := *fix.old
			fix.old = &was
		}
		at := r.read(e.Text, ed.At)
		if sameTime(fix.old, at) {
			continue
		}
		f.moveTime(*e, fix.old, at)
		e.TimeKnown = at != nil
		if at != nil {
			e.At = *at
		}
		fix.Event = *e
		out = append(out, fix)
	}
	return out
}

// moveTime changes the state an event recorded, unless a later event replaced it.
func (f *Full) moveTime(e Event, old, at *string) {
	set := func(on bool, p **string) {
		if on && sameTime(*p, old) {
			*p = at
		}
	}
	switch e.Kind {
	case "party_responded", "party_no_response":
		for i := range f.Parties {
			p := &f.Parties[i]
			set(p.Code == e.ContactCode && "party_"+p.Response == e.Kind, &p.RespondedAt)
		}
	case "station_prepared", "station_arrived":
		for i := range f.Stations {
			st := &f.Stations[i]
			if st.Name != e.Station {
				continue
			}
			if e.ContactCode == "" {
				set(e.Kind == "station_prepared" && st.Prepared, &st.PreparedAt)
				set(e.Kind == "station_arrived" && st.Arrived, &st.ArrivedAt)
			}
			for j := range st.Units {
				u := &st.Units[j]
				set(u.Code == e.ContactCode && e.Kind == "station_prepared" && u.Prepared, &u.PreparedAt)
				set(u.Code == e.ContactCode && e.Kind == "station_arrived" && u.Arrived, &u.ArrivedAt)
			}
		}
	case "in_progress":
		set(true, &f.InProgressAt)
	case "closed":
		set(f.Status == StatusClosed, &f.ClosedAt)
	}
}

// dropDerivedTimes clears station times that only repeat one of the station's
// units, so that they follow when the unit's time is corrected.
func (f *Full) dropDerivedTimes() {
	logged := func(station, kind string, at *string) bool {
		return slices.ContainsFunc(f.Events, func(e Event) bool {
			return e.Kind == kind && e.Station == station && e.ContactCode == "" && sameTime(e.time(), at)
		})
	}
	for i := range f.Stations {
		st := &f.Stations[i]
		for _, u := range st.Units {
			if st.PreparedAt != nil && sameTime(st.PreparedAt, u.PreparedAt) && !logged(st.Name, "station_prepared", st.PreparedAt) {
				st.PreparedAt = nil
			}
			if st.ArrivedAt != nil && sameTime(st.ArrivedAt, u.ArrivedAt) && !logged(st.Name, "station_arrived", st.ArrivedAt) {
				st.ArrivedAt = nil
			}
		}
	}
}

// lastOf is the later of a log position and a time, when that is known.
func lastOf(pos string, t *string) string {
	if t == nil {
		return pos
	}
	return max(pos, *t)
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
