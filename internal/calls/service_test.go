package calls_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/places"
)

type env struct {
	svc             *calls.Service
	d               *db.DB
	writer, officer gen.User
	now             time.Time
}

func setup(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := directory.Seed(ctx, d, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := places.Sync(ctx, d, log); err != nil {
		t.Fatal(err)
	}
	ix := &places.Index{}
	if err := ix.Load(ctx, d.Q); err != nil {
		t.Fatal(err)
	}
	dir := directory.New(d)
	if err := dir.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	mk := func(u, n string) gen.User {
		x, err := d.Q.CreateUser(ctx, gen.CreateUserParams{Username: u, DisplayName: n, PasswordHash: "x", Role: "operator", CreatedAt: "2026-01-01 00:00:00"})
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	e := &env{d: d, writer: mk("writer", "راني جمل"), officer: mk("officer", "عماد نجدية")}
	e.now = time.Date(2026, 6, 4, 23, 30, 0, 0, clock.Loc)
	e.svc = calls.NewService(d, dir, ix, clock.Loc)
	e.svc.Now = func() time.Time { return e.now }
	return e
}

func (e *env) actor() calls.Actor { return calls.Actor{ID: e.writer.ID, Name: e.writer.DisplayName} }

func base(e *env, typ, code string) calls.Input {
	return calls.Input{Type: typ, Date: "2026-06-04", Time: "23:29:00", OfficerID: e.officer.ID, Channel: "قناة 1 كدانة عام", CaseCode: code}
}

func kinds(f calls.Full) string {
	var k []string
	for _, ev := range f.Events {
		k = append(k, ev.Kind)
	}
	return strings.Join(k, ",")
}

func TestIncidentLifecycle(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	in := base(e, directory.TypeIncident, "9.1")
	in.CallerCode, in.Requested, in.Responses = "مالك2", []string{"أمن 1", "أمن 1", "عين 2"}, nil
	in.Level, in.Location, in.Site, in.StartedAt = "5 متوسط", "عرفات", "مخيم 45", e.now.Unix()-75
	in.Stations = []calls.Station{{Name: "محطة سلامة", Prepared: true, PreparedAt: clock.TS(e.now)}, {Name: "عين"}}
	in.NewNotes = []calls.NoteInput{{At: clock.TS(e.now.Add(-time.Minute)), Text: "دخان في المطبخ"}}
	id, err := e.svc.Save(ctx, e.actor(), in)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := e.svc.Get(ctx, id)
	if f.Type != directory.TypeIncident || f.TypeName != "بلاغ" || f.Category != "الحوادث والطوارئ" {
		t.Errorf("type/category: %q %q %q", f.Type, f.TypeName, f.Category)
	}
	if f.CallerCode != "مالك 2" || f.RequestedCode != "أمن 1 | عين 2" || f.Site != "مخيم 45" || f.Status != calls.StatusOpen {
		t.Errorf("fields: %+v", f.Call)
	}
	if f.WriterName != "راني جمل" || f.OfficerName != "عماد نجدية" || f.Shift != "مسائية" || *f.DurationSec != 75 {
		t.Errorf("writer/officer/shift/duration: %q %q %q %v", f.WriterName, f.OfficerName, f.Shift, f.DurationSec)
	}
	if got := kinds(f); got != "received,note,station_prepared" {
		t.Errorf("events after create: %s", got)
	}
	// party responds, one doesn't; handling starts; code escalates
	e.now = e.now.Add(4 * time.Minute)
	in.ID, in.NewNotes = id, nil
	in.Requested, in.Responses = []string{"أمن 1", "عين 2"}, []string{"responded", "no_response"}
	in.ResponsesAt, in.StatusAt = []string{clock.TS(e.now), clock.TS(e.now)}, clock.TS(e.now)
	in.Status, in.CaseCode, in.Level = calls.StatusInProgress, "11.3", "10 مرتفع"
	if _, err := e.svc.Save(ctx, e.actor(), in); err != nil {
		t.Fatal(err)
	}
	f, _ = e.svc.Get(ctx, id)
	if f.AcknowledgedAt == nil || f.InProgressAt == nil || f.ClosedAt != nil || f.NoResponse != 1 || f.InitialCode != "9.1" {
		t.Errorf("lifecycle: ack=%v prog=%v closed=%v noresp=%d initial=%q", f.AcknowledgedAt, f.InProgressAt, f.ClosedAt, f.NoResponse, f.InitialCode)
	}
	for _, want := range []string{"in_progress", "code_changed", "risk_changed", "party_responded", "party_no_response"} {
		if !strings.Contains(kinds(f), want) {
			t.Errorf("missing event %s in %s", want, kinds(f))
		}
	}
	// close (needs an outcome), then reopen
	e.now = e.now.Add(10 * time.Minute)
	in.Status, in.StatusAt = calls.StatusClosed, clock.TS(e.now)
	if _, err := e.svc.Save(ctx, e.actor(), in); !errors.As(err, new(calls.FieldErrors)) {
		t.Fatalf("closing without outcome: want field error, got %v", err)
	}
	in.Outcome = "resolved"
	if _, err := e.svc.Save(ctx, e.actor(), in); err != nil {
		t.Fatal(err)
	}
	f, _ = e.svc.Get(ctx, id)
	if f.ClosedAt == nil || *f.ClosedAt != clock.TS(e.now) {
		t.Errorf("closed_at: %v", f.ClosedAt)
	}
	in.Status = calls.StatusOpen
	if _, err := e.svc.Save(ctx, e.actor(), in); err != nil {
		t.Fatal(err)
	}
	f, _ = e.svc.Get(ctx, id)
	if f.ClosedAt != nil || !strings.HasSuffix(kinds(f), "reopened") {
		t.Errorf("reopen: %v %s", f.ClosedAt, kinds(f))
	}
	if !strings.Contains(f.Log, "دخان في المطبخ") || !strings.Contains(f.Log, "لم يستجب عين 2 للنداء") {
		t.Errorf("rendered log:\n%s", f.Log)
	}

	// views
	var typ, cat string
	var ack, closeMin sql.NullFloat64
	var escalated, noResp int
	if err := e.d.R.QueryRowContext(ctx, `SELECT call_type, category, minutes_to_acknowledge, minutes_to_close, was_escalated, no_response_count FROM v_calls WHERE call_id = ?`, id).
		Scan(&typ, &cat, &ack, &closeMin, &escalated, &noResp); err != nil {
		t.Fatal(err)
	}
	if typ != "بلاغ" || cat != "الحوادث الجسيمة" || !ack.Valid || ack.Float64 < 4 || escalated != 1 || noResp != 1 {
		t.Errorf("v_calls: %q %q ack=%v esc=%d noresp=%d", typ, cat, ack, escalated, noResp)
	}
	var evs int
	if err := e.d.R.QueryRowContext(ctx, `SELECT count(*) FROM v_call_events WHERE call_id = ?`, id).Scan(&evs); err != nil {
		t.Fatal(err)
	}
	if evs < 8 {
		t.Errorf("v_call_events rows: %d", evs)
	}
}

func TestInstantTypesAndUnitBoard(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	save := func(in calls.Input) int64 {
		t.Helper()
		id, err := e.svc.Save(ctx, e.actor(), in)
		if err != nil {
			t.Fatalf("%s %s: %v", in.Type, in.CaseCode, err)
		}
		return id
	}
	in := base(e, directory.TypeUnitStatus, "دخول على الشبكة")
	in.CallerCode = "عين 5"
	save(in)
	e.now = e.now.Add(time.Minute)
	in.Time, in.CaseCode = "23:31:00", "1.1"
	save(in)
	in2 := base(e, directory.TypeUnitStatus, "دخول على الشبكة")
	in2.CallerCode = "سلامة 3"
	save(in2)
	rc := base(e, directory.TypeRadioCheck, "ضعيف")
	rc.CallerCode = "أمن 2"
	rid := save(rc)
	f, _ := e.svc.Get(ctx, rid)
	if f.Status != calls.StatusClosed || f.Location != "" || len(f.Stations) != 0 {
		t.Errorf("radio check should be closed, no location: %+v", f.Call)
	}
	b := base(e, directory.TypeBroadcast, "تعميم 001")
	b.Level = "تعميم هام"
	save(b)
	v := base(e, directory.TypeViolation, "محضر 2")
	v.Requested = []string{"عين 7"}
	save(v)

	board, err := e.svc.UnitBoard(ctx, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, u := range board {
		got[u.Code] = u.Key
	}
	if got["عين 5"] != "prayer" || got["سلامة 3"] != "available" || len(got) != 2 {
		t.Errorf("unit board: %v", got)
	}
	var n int
	if err := e.d.R.QueryRowContext(ctx, `SELECT count(*) FROM v_radio_checks WHERE code = 'ضعيف'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("radio checks filterable: %d", n)
	}
	if err := e.d.R.QueryRowContext(ctx, `SELECT count(*) FROM v_unit_status`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("v_unit_status rows: %d", n)
	}
}

func TestValidationPerType(t *testing.T) {
	e := setup(t)
	cases := []struct {
		in    calls.Input
		field string
	}{
		{base(e, directory.TypeIncident, "9.1"), "level"},
		{base(e, directory.TypeRadioCheck, "واضح"), "caller"},
		{base(e, directory.TypePatch, "تم التوصيل"), "requested"},
		{base(e, directory.TypeViolation, "محضر 1"), "requested"},
		{base(e, directory.TypeIncident, "واضح"), "case_code"}, // radio-check code under incident
	}
	for _, c := range cases {
		_, err := e.svc.Save(context.Background(), e.actor(), c.in)
		var fe calls.FieldErrors
		if !errors.As(err, &fe) || fe[c.field] == "" {
			t.Errorf("%s/%s: want error on %s, got %v", c.in.Type, c.in.CaseCode, c.field, err)
		}
	}
}

func TestNotesOnlyEditableByAuthor(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	in := base(e, directory.TypeRequest, "حضور للموقع")
	in.CallerCode, in.Requested = "عين 1", []string{"أمن 2"}
	in.NewNotes = []calls.NoteInput{{Text: "ملاحظة أولى"}}
	id, err := e.svc.Save(ctx, e.actor(), in)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := e.svc.Get(ctx, id)
	var noteID int64
	for _, ev := range f.Events {
		if ev.Kind == "note" {
			noteID = ev.ID
		}
	}
	in.ID, in.NewNotes = id, nil
	in.NoteEdits = []calls.NoteEdit{{ID: noteID, Text: "تعديل من غير الكاتب"}}
	if _, err := e.svc.Save(ctx, calls.Actor{ID: e.officer.ID, Name: e.officer.DisplayName}, in); err != nil {
		t.Fatal(err)
	}
	f, _ = e.svc.Get(ctx, id)
	if !strings.Contains(f.Log, "ملاحظة أولى") {
		t.Errorf("another user must not edit the note:\n%s", f.Log)
	}
	in.NoteEdits = []calls.NoteEdit{{ID: noteID, Delete: true}}
	if _, err := e.svc.Save(ctx, e.actor(), in); err != nil {
		t.Fatal(err)
	}
	f, _ = e.svc.Get(ctx, id)
	if strings.Contains(f.Log, "ملاحظة أولى") {
		t.Errorf("author delete failed:\n%s", f.Log)
	}
}

func TestLegacyImportMapsTypes(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	users := map[string]int64{"عماد نجدية": e.officer.ID}
	rows := []calls.ImportRow{
		{Date: "2025-06-05", Time: "08:00:00", Officer: "عماد نجدية", CallerCode: "عين 3", CaseCode: "تجربة جهاز", Log: "تجربة الجهاز من قبل عين 3"},
		{Date: "2025-06-05", Time: "08:05:00", CallerCode: "سلامة 1", CaseCode: "دخول على الشبكة"},
		{Date: "2025-06-05", Time: "08:10:00", CallerCode: "سلامة 1", CaseCode: "9.1", Level: "5 متوسط", Location: "منى", Status: calls.StatusClosed, ClosedAt: "2025-06-05 09:40:12"},
		{Date: "2025-06-05", Time: "08:20:00", CallerCode: "تسليم 1", Requested: "أمن 1", CaseCode: "لم يستجب"},
		{Date: "2025-06-05", Time: "08:30:00", CallerCode: "سلامة 1", CaseCode: "9.1", Status: calls.StatusClosed, ClosedAt: "2025-06-05"},
	}
	want := []string{directory.TypeRadioCheck, directory.TypeUnitStatus, directory.TypeIncident, directory.TypeRequest, directory.TypeIncident}
	for i, r := range rows {
		var id int64
		err := e.d.Tx(ctx, func(q *gen.Queries) error {
			var err error
			id, err = e.svc.Import(ctx, q, e.actor(), users, r)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		f, _ := e.svc.Get(ctx, id)
		if f.Type != want[i] {
			t.Errorf("row %d: type %q, want %q", i, f.Type, want[i])
		}
		if i == 0 && (f.ClosedAt == nil || *f.ClosedAt != "2025-06-05 08:00:00") {
			t.Errorf("a radio check closes at its call time: %v", f.ClosedAt)
		}
		if i == 2 && (f.ClosedAt == nil || *f.ClosedAt != r.ClosedAt) {
			t.Errorf("closing time lost: %v", f.ClosedAt)
		}
		if i == 4 && (f.Status != calls.StatusClosed || f.ClosedAt != nil) {
			t.Errorf("a closing date alone is not a closing time: %q %v", f.Status, f.ClosedAt)
		}
		if i == 3 && f.NoResponse != 1 {
			t.Errorf("لم يستجب should mark the party: %+v", f.Parties)
		}
	}
}

func TestPlaceUnitsOutcomeAgencies(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	p, ok := e.svc.Places().Find("17/404", "منى")
	if !ok {
		t.Fatal("17/404 not in the place list")
	}
	in := base(e, directory.TypeIncident, "9.1")
	in.CallerCode, in.Location, in.PlaceID = "مالك 2", "عرفات", p.ID // place wins over the location toggle
	in.MalikRef, in.Level = "١٢٣٤٥", "5 متوسط"
	in.Stations = []calls.Station{{Name: "محطة إسكان", Units: []calls.Unit{{Code: "اسكان 2", Prepared: true}, {Code: "لا يوجد 9"}}}}
	in.Agencies = []string{"الدفاع المدني", "مديرية الدفاع المدني", "أمن 1"}
	id, err := e.svc.Save(ctx, e.actor(), in)
	var fe calls.FieldErrors
	if errors.As(err, &fe) {
		t.Fatal(map[string]string(fe))
	} else if err != nil {
		t.Fatal(err)
	}
	f, _ := e.svc.Get(ctx, id)
	if f.Location != "منى" || f.PlaceCode != "17/404" || f.PlaceBlock != "مربع 80" || f.Lat == nil || f.MalikRef != "12345" {
		t.Errorf("place: loc=%q code=%q block=%q lat=%v malik=%q", f.Location, f.PlaceCode, f.PlaceBlock, f.Lat, f.MalikRef)
	}
	if len(f.Stations) != 1 || !f.Stations[0].Prepared || len(f.Stations[0].Units) != 1 || f.Stations[0].Units[0].Code != "إسكان 2" {
		t.Errorf("stations/units: %+v", f.Stations)
	}
	if strings.Join(f.Agencies, "|") != "مديرية الدفاع المدني" {
		t.Errorf("agencies: %v", f.Agencies)
	}
	if !strings.Contains(f.Log, "تم تحضير إسكان 2 (محطة إسكان)") {
		t.Errorf("unit event not in log:\n%s", f.Log)
	}

	// arrive + close as a false alarm
	e.now = e.now.Add(6 * time.Minute)
	in.ID = id
	in.Stations[0].Units = []calls.Unit{{Code: "إسكان 2", Arrived: true, ArrivedAt: clock.TS(e.now)}}
	in.Status, in.Outcome = calls.StatusClosed, "false_alarm"
	if _, err := e.svc.Save(ctx, e.actor(), in); err != nil {
		t.Fatal(err)
	}
	var outcome, block, agencies string
	var firstArr sql.NullFloat64
	if err := e.d.R.QueryRowContext(ctx, `SELECT outcome, block, agencies, minutes_to_first_arrival FROM v_calls WHERE call_id = ?`, id).
		Scan(&outcome, &block, &agencies, &firstArr); err != nil {
		t.Fatal(err)
	}
	if outcome != "false_alarm" || block != "مربع 80" || agencies != "مديرية الدفاع المدني" || !firstArr.Valid || firstArr.Float64 < 6 {
		t.Errorf("v_calls: %q %q %q %v", outcome, block, agencies, firstArr)
	}
	var unit string
	var arr sql.NullFloat64
	if err := e.d.R.QueryRowContext(ctx, `SELECT unit, minutes_to_arrive FROM v_call_responders WHERE call_id = ?`, id).Scan(&unit, &arr); err != nil {
		t.Fatal(err)
	}
	if unit != "إسكان 2" || !arr.Valid {
		t.Errorf("v_call_responders: %q %v", unit, arr)
	}
}

func TestIncidentValidation(t *testing.T) {
	e := setup(t)
	in := base(e, directory.TypeIncident, "9.1")
	in.MalikRef, in.Status = "12a", calls.StatusClosed
	fe := e.svc.Validate(&in)
	for _, k := range []string{"place", "outcome", "malik_ref"} {
		if fe[k] == "" {
			t.Errorf("want error on %s, got %v", k, fe)
		}
	}
	in.Site, in.MalikRef, in.Outcome, in.Level = "عند البوابة", "", "duplicate", "5 متوسط"
	if fe := e.svc.Validate(&in); len(fe) != 0 {
		t.Errorf("unexpected errors: %v", map[string]string(fe))
	}
}
