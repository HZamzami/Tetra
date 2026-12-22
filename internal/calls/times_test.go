package calls_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
)

// lateIncident is an incident of 22:05 written up at 23:30, after it ended.
func lateIncident(e *env) calls.Input {
	in := base(e, directory.TypeIncident, "9.1")
	in.Time, in.CallerCode, in.Site, in.Level = "22:05:00", "مالك 2", "مخيم 45", "5 متوسط"
	in.StartedAt = e.now.Add(-2 * time.Minute).Unix()
	in.Requested, in.Responses, in.ResponsesAt = []string{"أمن 1", "عين 2"}, []string{"responded", "responded"}, []string{"22:07", ""}
	in.Stations = []calls.Station{
		{Name: "محطة إسكان", Units: []calls.Unit{
			{Code: "إسكان 2", Prepared: true, Arrived: true, PreparedAt: "22:10", ArrivedAt: "22:31"},
			{Code: "إسكان 4", Prepared: true, Arrived: true, ArrivedAt: "22:24"},
		}},
		{Name: "محطة سلامة", Prepared: true, Arrived: true},
	}
	in.Status, in.StatusAt, in.Outcome = calls.StatusClosed, "٢٢:٥٠", "resolved"
	in.NewNotes = []calls.NoteInput{{At: "22:20", Text: "دخان في المطبخ"}, {Text: "تم التنسيق"}}
	return in
}

func mustSave(t *testing.T, e *env, in calls.Input) calls.Full {
	t.Helper()
	id, err := e.svc.Save(context.Background(), e.actor(), in)
	if err != nil {
		t.Fatalf("save: %#v", err)
	}
	f, err := e.svc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func fieldError(t *testing.T, e *env, in calls.Input, field string) string {
	t.Helper()
	_, err := e.svc.Save(context.Background(), e.actor(), in)
	var fe calls.FieldErrors
	if !errors.As(err, &fe) || fe[field] == "" {
		t.Fatalf("want error on %s, got %#v", field, err)
	}
	return fe[field]
}

func eventID(t *testing.T, f calls.Full, kind, contact string) int64 {
	t.Helper()
	for _, ev := range f.Events {
		if ev.Kind == kind && ev.ContactCode == contact {
			return ev.ID
		}
	}
	t.Fatalf("no %s event for %q", kind, contact)
	return 0
}

func TestLateEntryKeepsGivenTimes(t *testing.T) {
	e := setup(t)
	f := mustSave(t, e, lateIncident(e))
	str := func(p *string) string {
		if p == nil {
			return "unknown"
		}
		return (*p)[11:]
	}
	if got := str(f.AcknowledgedAt) + " " + str(f.ClosedAt) + " " + str(f.Parties[1].RespondedAt); got != "22:07:00 22:50:00 unknown" {
		t.Errorf("ack / closed / second party: %s", got)
	}
	for _, st := range f.Stations {
		if !st.Prepared || !st.Arrived {
			t.Errorf("%s should be prepared and arrived: %+v", st.Name, st)
		}
	}
	// a station takes its first unit's times; one with no times given stays unknown
	if got := str(f.Stations[0].PreparedAt) + " " + str(f.Stations[0].ArrivedAt); got != "22:10:00 22:24:00" {
		t.Errorf("إسكان: %s", got)
	}
	if got := str(f.Stations[1].PreparedAt) + " " + str(f.Stations[1].ArrivedAt); got != "unknown unknown" {
		t.Errorf("سلامة: %s", got)
	}
	if strings.Contains(f.Log, "23:3") {
		t.Errorf("the time of writing must not appear in the log:\n%s", f.Log)
	}
	if first, last := f.Events[0], f.Events[len(f.Events)-1]; first.Kind != "received" || first.At != "2026-06-04 22:05:00" || last.Kind != "closed" {
		t.Errorf("log should run from the call to its closing:\n%s", f.Log)
	}
	if f.DurationSec != nil {
		t.Errorf("filling in the form later is not the call's duration: %d", *f.DurationSec)
	}

	// reporting: known times give minutes, unknown ones nothing
	ctx := context.Background()
	var ack, closeMin, firstArr sql.NullFloat64
	var arrived int
	if err := e.d.R.QueryRowContext(ctx, `SELECT minutes_to_acknowledge, minutes_to_close, minutes_to_first_arrival, stations_arrived FROM v_calls WHERE call_id = ?`, f.ID).
		Scan(&ack, &closeMin, &firstArr, &arrived); err != nil {
		t.Fatal(err)
	}
	if ack.Float64 != 2 || closeMin.Float64 != 45 || firstArr.Float64 != 19 || arrived != 2 {
		t.Errorf("v_calls: ack=%v close=%v first=%v arrived=%d", ack, closeMin, firstArr, arrived)
	}
	var isArrived int
	var toArrive sql.NullFloat64
	if err := e.d.R.QueryRowContext(ctx, `SELECT is_arrived, minutes_to_arrive FROM v_call_stations WHERE call_id = ? AND station = 'محطة سلامة'`, f.ID).
		Scan(&isArrived, &toArrive); err != nil {
		t.Fatal(err)
	}
	if isArrived != 1 || toArrive.Valid {
		t.Errorf("v_call_stations: arrived=%d minutes=%v", isArrived, toArrive)
	}
	var unknown int
	if err := e.d.R.QueryRowContext(ctx, `SELECT count(*) FROM v_call_events WHERE call_id = ? AND at IS NULL AND minutes_since_call IS NULL AND is_time_known = 0`, f.ID).
		Scan(&unknown); err != nil {
		t.Fatal(err)
	}
	if unknown != 5 { // عين 2, إسكان 4 prepared, سلامة ×2, one note
		t.Errorf("events with unknown time: %d\n%s", unknown, f.Log)
	}
}

func TestLateEntryRejectsImpossibleTimes(t *testing.T) {
	e := setup(t)
	for name, c := range map[string]struct {
		change func(*calls.Input)
		field  string
	}{
		"before the call":        {func(in *calls.Input) { in.StatusAt = "21:50" }, "times"},
		"in the future":          {func(in *calls.Input) { in.StatusAt = "2026-06-05 09:00" }, "times"},
		"not a time":             {func(in *calls.Input) { in.StatusAt = "2x:10" }, "times"},
		"arrival before leaving": {func(in *calls.Input) { in.Stations[0].Units[0].ArrivedAt = "22:08" }, "times"},
		"call in the future":     {func(in *calls.Input) { in.Time = "23:50:00" }, "time"},
		"call time not given":    {func(in *calls.Input) { in.TimeGuessed = true }, "time"},
	} {
		in := lateIncident(e)
		c.change(&in)
		t.Log(name, "→", fieldError(t, e, in, c.field))
	}
	// an unfinished incident may be saved as it comes in
	in := lateIncident(e)
	in.TimeGuessed, in.Status, in.Outcome, in.Stations = true, calls.StatusOpen, "", nil
	mustSave(t, e, in)
}

func TestTimesPastMidnight(t *testing.T) {
	e := setup(t)
	e.now = time.Date(2026, 6, 5, 9, 0, 0, 0, clock.Loc) // written up the next morning
	in := lateIncident(e)
	in.Time, in.ResponsesAt, in.NewNotes = "23:50:20", []string{"23:50", ""}, nil
	in.Stations = []calls.Station{{Name: "محطة سلامة", Prepared: true, Arrived: true, PreparedAt: "23:58", ArrivedAt: "00:16"}}
	in.StatusAt = "2026-06-05 08:15"
	f := mustSave(t, e, in)
	if *f.AcknowledgedAt != "2026-06-04 23:50:20" || *f.Stations[0].ArrivedAt != "2026-06-05 00:16:00" || *f.ClosedAt != "2026-06-05 08:15:00" {
		t.Errorf("ack=%s arrived=%s closed=%s", *f.AcknowledgedAt, *f.Stations[0].ArrivedAt, *f.ClosedAt)
	}
}

func TestCorrectSavedTimes(t *testing.T) {
	e := setup(t)
	in := lateIncident(e)
	f := mustSave(t, e, in)
	in.ID, in.NewNotes = f.ID, nil

	in.TimeEdits = []calls.TimeEdit{
		{ID: eventID(t, f, "station_arrived", "إسكان 4"), At: "22:40"}, // was the first arrival
		{ID: eventID(t, f, "station_arrived", ""), At: "22:35"},        // was unknown
		{ID: eventID(t, f, "party_responded", "أمن 1"), At: ""},        // not sure after all
		{ID: eventID(t, f, "closed", ""), At: "23:05"},
		{ID: eventID(t, f, "received", ""), At: "22:30"}, // follows the call time, not edited here
	}
	f = mustSave(t, e, in)
	if *f.Stations[0].ArrivedAt != "2026-06-04 22:31:00" || *f.Stations[0].Units[1].ArrivedAt != "2026-06-04 22:40:00" {
		t.Errorf("إسكان: station=%s unit=%s", *f.Stations[0].ArrivedAt, *f.Stations[0].Units[1].ArrivedAt)
	}
	if *f.Stations[1].ArrivedAt != "2026-06-04 22:35:00" || f.AcknowledgedAt != nil || *f.ClosedAt != "2026-06-04 23:05:00" || f.Events[0].At != f.CalledAt {
		t.Errorf("سلامة=%v ack=%v closed=%v first=%s", *f.Stations[1].ArrivedAt, f.AcknowledgedAt, *f.ClosedAt, f.Events[0].At)
	}
	if n := strings.Count(f.Log, "تم وصول"); n != 3 {
		t.Errorf("corrections must not add lines, got %d arrivals:\n%s", n, f.Log)
	}
	audit, err := e.d.Q.ListCallAudit(context.Background(), &f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d := audit[len(audit)-1].Detail; !strings.Contains(d, "2026-06-04 22:24:00 ← 2026-06-04 22:40:00") || !strings.Contains(d, "غير معروف ← 2026-06-04 22:35:00") {
		t.Errorf("audit: %s", d)
	}

	// the call time can be corrected too, but not past what is recorded after it
	in.TimeEdits, in.Time = nil, "22:33:00"
	fieldError(t, e, in, "time")
	in.Time = "22:02:00"
	if f = mustSave(t, e, in); f.Events[0].Kind != "received" || f.Events[0].At != "2026-06-04 22:02:00" {
		t.Errorf("first line should follow the call time:\n%s", f.Log)
	}
}

func TestNoteTimeOnlyByAuthor(t *testing.T) {
	e := setup(t)
	in := lateIncident(e)
	f := mustSave(t, e, in)
	in.ID, in.NewNotes = f.ID, nil
	in.TimeEdits = []calls.TimeEdit{{ID: eventID(t, f, "note", ""), At: "22:45"}}
	if _, err := e.svc.Save(context.Background(), calls.Actor{ID: e.officer.ID}, in); err != nil {
		t.Fatal(err)
	}
	if f, _ = e.svc.Get(context.Background(), f.ID); strings.Contains(f.Log, "22:45") {
		t.Errorf("another user must not move the note:\n%s", f.Log)
	}
	if f = mustSave(t, e, in); !strings.Contains(f.Log, "22:45:00 تم التنسيق") {
		t.Errorf("author's correction missing:\n%s", f.Log)
	}
}

// Instant traffic is over as soon as it is said, whenever it is logged.
func TestInstantCallClosesAtCallTime(t *testing.T) {
	e := setup(t)
	in := base(e, directory.TypeRadioCheck, "واضح")
	in.Time, in.CallerCode = "21:00:00", "أمن 2"
	f := mustSave(t, e, in)
	in.ID, in.Status, in.Time = f.ID, calls.StatusClosed, "21:30:00"
	if f = mustSave(t, e, in); *f.ClosedAt != "2026-06-04 21:30:00" {
		t.Errorf("closed at %s", *f.ClosedAt)
	}
}

func TestImportedNotesHaveNoTime(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	var id int64
	if err := e.d.Tx(ctx, func(q *gen.Queries) (err error) {
		id, err = e.svc.Import(ctx, q, e.actor(), nil, calls.ImportRow{Date: "2025-06-05", Time: "08:10:00", CaseCode: "9.1", Log: "4:34 وصل الموقع"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if f, _ := e.svc.Get(ctx, id); f.Log != "08:10:00 تم استلام النداء 9.1\n4:34 وصل الموقع" {
		t.Errorf("log:\n%s", f.Log)
	}
}
