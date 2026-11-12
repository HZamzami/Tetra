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

	"tetra/internal/calls"
	"tetra/internal/clock"
	"tetra/internal/db"
	"tetra/internal/db/gen"
	"tetra/internal/directory"
)

func setup(t *testing.T) (*calls.Service, *db.DB, gen.User, gen.User) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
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
	svc := calls.NewService(d, dir, time.UTC)
	return svc, d, mk("writer", "راني جمل"), mk("officer", "عماد نجدية")
}

func TestSaveActingForAndLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, d, writer, officer := setup(t)
	now := time.Date(2026, 6, 4, 23, 30, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }

	in := calls.Input{
		Date: "2026-06-04", Time: "23:29:00", OfficerID: officer.ID, Channel: "قناة 1 كدانة عام",
		CallerCode: "مالك2", Requested: []string{"أمن 1", "أمن 1", "عين 2"}, CaseCode: "9.1", Level: "5 متوسط",
		Location: "عرفات", Status: calls.StatusOpen, StartedAt: now.Unix() - 75,
		Stations: []calls.Station{{Name: "محطة سلامة", Prepared: true}, {Name: "عين"}},
	}
	id, err := svc.Save(ctx, calls.Actor{ID: writer.ID, Name: writer.DisplayName}, in)
	if err != nil {
		t.Fatal(err)
	}
	c, err := svc.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if c.WriterName != "راني جمل" || c.OfficerName != "عماد نجدية" {
		t.Errorf("writer/officer: %q / %q", c.WriterName, c.OfficerName)
	}
	if c.CallerCode != "مالك 2" || c.RequestedCode != "أمن 1 | عين 2" || len(c.Parties) != 2 {
		t.Errorf("codes not normalized/deduped: %q, %q, %v", c.CallerCode, c.RequestedCode, c.Parties)
	}
	if c.CallerName == "" || c.RequestedName == "" || c.CaseType != "الحالة:9" || c.CaseDesc == "" {
		t.Errorf("joined dimensions missing: %+v", c.Call)
	}
	if c.Shift != "ج" || c.Location != "عرفات" || c.Channel != "قناة 1 كدانة عام" || c.Level != "5 متوسط" {
		t.Errorf("lookups: shift=%q loc=%q ch=%q level=%q", c.Shift, c.Location, c.Channel, c.Level)
	}
	if c.RiskSeverity == nil || *c.RiskSeverity != 5 {
		t.Errorf("severity: %v", c.RiskSeverity)
	}
	if c.DurationSec == nil || *c.DurationSec != 75 || c.CalledAt != "2026-06-04 23:29:00" {
		t.Errorf("duration/called_at: %v %q", c.DurationSec, c.CalledAt)
	}
	if c.ClosedAt != nil {
		t.Error("open call must not have closed_at")
	}
	if len(c.Stations) != 2 || c.Stations[0].PreparedAt == nil || c.Stations[1].PreparedAt != nil {
		t.Fatalf("station progress: %+v", c.Stations)
	}
	firstPrep := *c.Stations[0].PreparedAt
	if !strings.Contains(c.CallLog, "تم تحضير محطة سلامة") || !strings.Contains(c.CallLog, "تم فتح النداء") {
		t.Errorf("log: %s", c.CallLog)
	}

	// later: عين arrives, then close — first prepared timestamp must be kept
	now = now.Add(10 * time.Minute)
	in.ID, in.Status, in.Log = id, calls.StatusClosed, c.CallLog
	in.Stations = []calls.Station{{Name: "محطة سلامة", Prepared: true}, {Name: "عين", Prepared: true, Arrived: true}}
	if _, err := svc.Save(ctx, calls.Actor{ID: officer.ID, Name: officer.DisplayName}, in); err != nil {
		t.Fatal(err)
	}
	c, _ = svc.Get(ctx, id)
	if c.ClosedAt == nil || *c.ClosedAt != "2026-06-05 02:40:00" && *c.ClosedAt != clockTS(now) {
		t.Errorf("closed_at: %v", c.ClosedAt)
	}
	if *c.Stations[0].PreparedAt != firstPrep || c.Stations[1].ArrivedAt == nil || c.Stations[1].PreparedAt == nil {
		t.Errorf("progress timestamps: %+v", c.Stations)
	}
	if c.WriterName != "راني جمل" || c.Status != calls.StatusClosed {
		t.Errorf("writer must not change on edit: %q %q", c.WriterName, c.Status)
	}
	if strings.Count(c.CallLog, "تم فتح النداء") != 1 || !strings.Contains(c.CallLog, "تم إغلاق النداء") {
		t.Errorf("close log: %s", c.CallLog)
	}

	// reopen clears closed_at
	in.Status, in.Log = calls.StatusOpen, c.CallLog
	if _, err := svc.Save(ctx, calls.Actor{ID: officer.ID, Name: officer.DisplayName}, in); err != nil {
		t.Fatal(err)
	}
	c, _ = svc.Get(ctx, id)
	if c.ClosedAt != nil {
		t.Error("reopen must clear closed_at")
	}
	audit, _ := d.Q.ListCallAudit(ctx, &id)
	var actions []string
	for _, a := range audit {
		actions = append(actions, a.Action)
	}
	if strings.Join(actions, ",") != "create,close,reopen" {
		t.Errorf("audit actions: %v", actions)
	}

	// reporting views
	var stations, arrived int
	var minutesToClose sql.NullFloat64
	var status, loc string
	if err := d.R.QueryRowContext(ctx, `SELECT stations_count, stations_arrived, minutes_to_close, status_ar, location FROM v_calls WHERE call_id = ?`, id).
		Scan(&stations, &arrived, &minutesToClose, &status, &loc); err != nil {
		t.Fatal(err)
	}
	if stations != 2 || arrived != 1 || status != calls.StatusOpen || loc != "عرفات" {
		t.Errorf("v_calls: %d %d %q %q", stations, arrived, status, loc)
	}
	var mArrive sql.NullFloat64
	if err := d.R.QueryRowContext(ctx, `SELECT minutes_to_arrive FROM v_call_stations WHERE call_id = ? AND station = 'عين'`, id).Scan(&mArrive); err != nil {
		t.Fatal(err)
	}
	if !mArrive.Valid || mArrive.Float64 <= 0 {
		t.Errorf("minutes_to_arrive: %v", mArrive)
	}
	var parties int
	d.R.QueryRowContext(ctx, `SELECT count(*) FROM v_call_parties WHERE call_id = ? AND contact_id IS NOT NULL`, id).Scan(&parties)
	if parties != 2 {
		t.Errorf("v_call_parties linked rows: %d", parties)
	}
}

func clockTS(t time.Time) string { return t.In(clock.Loc).Format(clock.Layout) }

func TestSaveValidation(t *testing.T) {
	svc, _, writer, officer := setup(t)
	_, err := svc.Save(context.Background(), calls.Actor{ID: writer.ID}, calls.Input{
		Date: "2026-06-04", Time: "10:00", OfficerID: officer.ID, CaseCode: "9.1",
	})
	var fe calls.FieldErrors
	if !errors.As(err, &fe) {
		t.Fatalf("want field errors, got %v", err)
	}
	if fe["channel"] == "" || fe["level"] == "" {
		t.Errorf("missing errors: %v", fe)
	}
	_, err = svc.Save(context.Background(), calls.Actor{ID: writer.ID}, calls.Input{
		Date: "2026-06-04", Time: "10:00", OfficerID: officer.ID, Channel: "x", CaseCode: "99.9",
	})
	if !errors.As(err, &fe) || fe["case_code"] == "" {
		t.Errorf("unknown code should fail: %v", err)
	}
}
