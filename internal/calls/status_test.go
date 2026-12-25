package calls_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/directory"
)

// Closing from the list changes the status and the outcome, and nothing else.
func TestSetStatusKeepsTheRest(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	p, _ := e.svc.Places().Find("17/404", "منى")
	in := base(e, directory.TypeIncident, "9.1")
	in.CallerCode, in.PlaceID, in.Site, in.Level = "سلامة 1", p.ID, "خلف المخيم", "5 متوسط"
	in.Requested, in.Responses, in.ResponsesAt = []string{"مالك 2", "أمن 1"}, []string{"responded", "no_response"}, []string{"23:30", "23:30"}
	in.MalikRef, in.Notes, in.Agencies = "12345", "ملاحظة", []string{"مديرية الدفاع المدني"}
	in.Stations = []calls.Station{
		{Name: "محطة إسكان", Source: "party", Units: []calls.Unit{{Code: "إسكان 2", Arrived: true, PreparedAt: "23:29", ArrivedAt: "23:30"}}},
		{Name: "محطة الدفاع المدني", Prepared: true},
	}
	in.NewNotes = []calls.NoteInput{{Text: "وصل الفريق", At: "23:30"}}
	id, err := e.svc.Save(ctx, e.actor(), in)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := e.svc.Get(ctx, id)

	e.now = e.now.Add(40 * time.Minute)
	var fe calls.FieldErrors
	if _, err := e.svc.SetStatus(ctx, e.actor(), id, calls.StatusClosed, "", 0); !errors.As(err, &fe) || fe["outcome"] == "" {
		t.Fatalf("closed without an outcome: %v", err)
	}
	was, err := e.svc.SetStatus(ctx, e.actor(), id, calls.StatusClosed, "resolved", 0)
	if err != nil || was != calls.StatusOpen {
		t.Fatal(was, err)
	}
	f, _ := e.svc.Get(ctx, id)
	if f.Status != calls.StatusClosed || f.Outcome != "resolved" || f.ClosedAt == nil || *f.ClosedAt != clock.TS(e.now) {
		t.Errorf("closed: %q %q %v", f.Status, f.Outcome, f.ClosedAt)
	}
	if n := len(f.Events) - len(before.Events); n != 1 || f.Events[len(f.Events)-1].Kind != "closed" {
		t.Errorf("log: %s, was %s", kinds(f), kinds(before))
	}
	same := f
	same.Status, same.Outcome, same.ClosedAt, same.UpdatedAt = before.Status, before.Outcome, before.ClosedAt, before.UpdatedAt
	same.Events, same.Log = before.Events, before.Log
	if !reflect.DeepEqual(same, before) {
		t.Errorf("closing changed something else:\n%+v\n%+v", same, before)
	}

	// twice is harmless, and it can be taken back
	if was, err := e.svc.SetStatus(ctx, e.actor(), id, calls.StatusClosed, "false_alarm", 0); err != nil || was != calls.StatusClosed {
		t.Error(was, err)
	}
	if again, _ := e.svc.Get(ctx, id); again.Outcome != "resolved" || len(again.Events) != len(f.Events) {
		t.Error("closing a closed call changed it:", again.Outcome, kinds(again))
	}
	if _, err := e.svc.SetStatus(ctx, e.actor(), id, calls.StatusOpen, "", 0); err != nil {
		t.Fatal(err)
	}
	if f, _ = e.svc.Get(ctx, id); f.Status != calls.StatusOpen || f.ClosedAt != nil || f.Outcome != "" || !strings.HasSuffix(kinds(f), "closed,reopened") {
		t.Errorf("reopened: %q %v %q %s", f.Status, f.ClosedAt, f.Outcome, kinds(f))
	}
	if _, err := e.svc.SetStatus(ctx, e.actor(), 999, calls.StatusClosed, "resolved", 0); !errors.Is(err, calls.ErrNotFound) {
		t.Error("missing call:", err)
	}
}

// An open call is found by its place and code as they are said on the radio.
func TestListFindsPlace(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	for _, code := range []string{"17/404", "2/112"} {
		p, ok := e.svc.Places().Find(code, "منى")
		if !ok {
			t.Fatal(code)
		}
		in := base(e, directory.TypeIncident, "9.1")
		in.PlaceID, in.Level = p.ID, "5 متوسط"
		if _, err := e.svc.Save(ctx, e.actor(), in); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string]string{"17/404": "17/404", "17404": "17/404", "١٧/٤٠٤": "17/404", "404": "17/404", "2112": "2/112", "91": "2/112 17/404", "9.1": "2/112 17/404", "17405": ""} {
		rows, err := e.svc.List(ctx, calls.ListFilter{Status: "active", Q: q})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range rows {
			got = append(got, c.PlaceCode)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %v, want %q", q, got, want)
		}
	}
}
