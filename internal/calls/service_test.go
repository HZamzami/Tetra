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
	e.svc = calls.NewService(d, dir, clock.Loc)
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
	in.Stations = []calls.Station{{Name: "محطة سلامة", Prepared: true}, {Name: "عين"}}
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
	if f.WriterName != "راني جمل" || f.OfficerName != "عماد نجدية" || f.Shift != "ج" || *f.DurationSec != 75 {
		t.Errorf("writer/officer/shift/duration: %q %q %q %v", f.WriterName, f.OfficerName, f.Shift, f.DurationSec)
	}
	if got := kinds(f); got != "note,received,station_prepared" {
		t.Errorf("events after create: %s", got)
	}
	// party responds, one doesn't; handling starts; code escalates
	e.now = e.now.Add(4 * time.Minute)
	in.ID, in.NewNotes = id, nil
	in.Requested, in.Responses = []string{"أمن 1", "عين 2"}, []string{"responded", "no_response"}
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
	// close, then reopen
	e.now = e.now.Add(10 * time.Minute)
	in.Status = calls.StatusClosed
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
		{Date: "2025-06-05", Time: "08:10:00", CallerCode: "سلامة 1", CaseCode: "9.1", Level: "5 متوسط", Location: "منى", Status: calls.StatusClosed},
		{Date: "2025-06-05", Time: "08:20:00", CallerCode: "تسليم 1", Requested: "أمن 1", CaseCode: "لم يستجب"},
	}
	want := []string{directory.TypeRadioCheck, directory.TypeUnitStatus, directory.TypeIncident, directory.TypeRequest}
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
		if i == 3 && f.NoResponse != 1 {
			t.Errorf("لم يستجب should mark the party: %+v", f.Parties)
		}
	}
}
