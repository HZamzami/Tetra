// Package calls holds the business rules for radio calls (النداءات): typed
// calls, lifecycle timestamps, party responses, station progress, structured
// events (the call log) and audit.
package calls

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/shift"
)

type Station struct {
	Name     string
	Prepared bool
	Arrived  bool
	Source   string // main | peek | party
}

// NoteInput is a new operator note; NoteEdit changes/deletes an existing one.
type NoteInput struct {
	At   string
	Text string
}

type NoteEdit struct {
	ID     int64
	Text   string
	Delete bool
}

// Input is what the operator submitted.
type Input struct {
	ID         int64
	Type       string // call type code
	Date       string
	Time       string
	OfficerID  int64
	Channel    string
	CallerCode string
	Requested  []string
	Responses  []string // parallel to Requested: pending | responded | no_response
	CaseCode   string
	Level      string
	Location   string
	Site       string
	Lat, Lng   *float64
	Notes      string // internal operator notes
	NewNotes   []NoteInput
	NoteEdits  []NoteEdit
	Status     string // Arabic label
	MalikRef   string
	Stations   []Station
	StartedAt  int64
}

type Actor struct {
	ID   int64
	Name string
}

type FieldErrors map[string]string

func (f FieldErrors) Error() string { return "invalid call" }

var ErrNotFound = errors.New("call not found")

const LevelAssessing = directory.LevelAssessing

// Which inputs each call type uses.
func usesCaller(t string) bool { return t != directory.TypeBroadcast }
func usesRequested(t string) bool {
	return t == directory.TypeIncident || t == directory.TypePatch || t == directory.TypeRequest || t == directory.TypeViolation
}
func needsRequested(t string) bool {
	return t == directory.TypePatch || t == directory.TypeRequest || t == directory.TypeViolation
}
func usesLocation(t string) bool { return t == directory.TypeIncident || t == directory.TypeRequest }

type Service struct {
	db  *db.DB
	dir *directory.Directory
	Now func() time.Time
}

func NewService(d *db.DB, dir *directory.Directory, loc *time.Location) *Service {
	return &Service{db: d, dir: dir, Now: func() time.Time { return time.Now().In(loc) }}
}

func (s *Service) Validate(in *Input) FieldErrors {
	fe := FieldErrors{}
	if _, ok := s.dir.CallType(in.Type); !ok {
		in.Type = directory.TypeIncident
	}
	in.Channel = strings.TrimSpace(in.Channel)
	in.CallerCode = directory.CleanCode(in.CallerCode)
	in.CaseCode = strings.TrimSpace(in.CaseCode)
	in.Site = directory.CleanText(in.Site)
	var req, resp []string
	for i, r := range in.Requested {
		r = directory.CleanCode(r)
		if r == "" || r == in.CallerCode || contains(req, r) {
			continue
		}
		req = append(req, r)
		x := "pending"
		if i < len(in.Responses) && (in.Responses[i] == "responded" || in.Responses[i] == "no_response") {
			x = in.Responses[i]
		}
		resp = append(resp, x)
	}
	if !usesRequested(in.Type) {
		req, resp = nil, nil
	}
	if !usesCaller(in.Type) {
		in.CallerCode = ""
	}
	in.Requested, in.Responses = req, resp
	if in.Status != StatusClosed && in.Status != StatusInProgress {
		in.Status = StatusOpen
	}
	if usesLocation(in.Type) {
		if _, ok := s.dir.LocationID(in.Location); !ok {
			in.Location = directory.Locations[0]
		}
	} else {
		in.Location, in.Site, in.Stations = "", "", nil
	}
	if in.Channel == "" || s.dir.ChannelID(in.Channel) == nil {
		fe["channel"] = "اختر القناة"
	}
	if in.OfficerID == 0 {
		fe["officer"] = "اختر ضابط المحطة"
	}
	if _, err := time.Parse("2006-01-02", in.Date); err != nil {
		fe["date"] = "التاريخ غير صحيح"
	}
	if _, err := shift.ParseClock(in.Time); err != nil {
		fe["time"] = "الوقت غير صحيح"
	} else if len(in.Time) == 5 {
		in.Time += ":00"
	}
	if usesCaller(in.Type) && in.CallerCode == "" && in.Type != directory.TypeIncident && in.Type != directory.TypeViolation {
		fe["caller"] = "اختر رمز المتصل"
	}
	if needsRequested(in.Type) && len(in.Requested) == 0 {
		if in.Type == directory.TypeViolation {
			fe["requested"] = "اختر رمز المخالف"
		} else {
			fe["requested"] = "اختر الطرف المطلوب"
		}
	}
	cc, ok := s.dir.Code(in.CaseCode)
	switch {
	case in.CaseCode == "":
		fe["case_code"] = "اختر الرمز"
	case !ok:
		fe["case_code"] = "هذا الرمز غير موجود في القائمة"
	case cc.Type != in.Type:
		fe["case_code"] = "هذا الرمز لا يتبع نوع النداء المختار"
	case len(cc.Levels) > 0:
		if _, known := cc.Level(in.Level); !known && (!cc.NumericRisk() || in.Level != LevelAssessing) {
			fe["level"] = "اختر مستوى الخطورة"
		}
	default:
		in.Level = ""
	}
	if len(fe) == 0 {
		return nil
	}
	return fe
}

// Save validates and persists the call. Returns the call id.
func (s *Service) Save(ctx context.Context, actor Actor, in Input) (int64, error) {
	if fe := s.Validate(&in); fe != nil {
		return 0, fe
	}
	officer, err := s.db.Q.GetUser(ctx, in.OfficerID)
	if err != nil {
		return 0, FieldErrors{"officer": "ضابط المحطة غير موجود"}
	}
	now := s.Now()
	nowTS := clock.TS(now)
	ct, _ := s.dir.CallType(in.Type)

	var prev *Full
	if in.ID != 0 {
		p, err := s.Get(ctx, in.ID)
		if err != nil {
			return 0, err
		}
		prev = &p
	} else if ct.DefaultStatus == "closed" {
		in.Status = StatusClosed // instant traffic (unit status, radio check, …) is closed on entry
	}

	cc, _ := s.dir.Code(in.CaseCode)
	codeID := cc.ID
	var riskID *int64
	if l, ok := cc.Level(in.Level); ok {
		riskID = &l.ID
	} else if in.Level == LevelAssessing {
		id := s.dir.AssessingLevelID()
		riskID = &id
	}
	var locID *int64
	if id, ok := s.dir.LocationID(in.Location); ok {
		locID = &id
	}
	var shiftID *int64
	if sh := shift.FindClock(s.dir.Shifts(), in.Time); sh.ID != 0 {
		shiftID = &sh.ID
	}
	var callerID *int64
	if c, ok := s.dir.Contact(in.CallerCode); ok {
		callerID = &c.ID
	}

	// lifecycle
	prevStatus := ""
	var ackAt, progAt, closedAt *string
	if prev != nil {
		prevStatus, ackAt, progAt, closedAt = prev.Status, prev.AcknowledgedAt, prev.InProgressAt, prev.ClosedAt
	}
	type ev struct {
		kind, contact, detail, at string
		station                   *int64
	}
	var events []ev
	add := func(kind, contact, detail string, station *int64) {
		events = append(events, ev{kind, contact, detail, nowTS, station})
	}
	if prev == nil {
		events = append(events, ev{kind: "received", detail: in.CaseCode, at: nowTS})
	}
	if in.Status != prevStatus {
		switch in.Status {
		case StatusInProgress:
			if progAt == nil {
				progAt = &nowTS
			}
			closedAt = nil
			add("in_progress", "", "", nil)
		case StatusClosed:
			closedAt = &nowTS
			if prev != nil || ct.DefaultStatus == "open" {
				add("closed", "", "", nil)
			}
		case StatusOpen:
			closedAt = nil
			if prevStatus == StatusClosed {
				add("reopened", "", "", nil)
			}
		}
	}
	if prev != nil && prev.CaseCode != in.CaseCode {
		add("code_changed", "", prev.CaseCode+" ← "+in.CaseCode, nil)
	}
	if prev != nil && prev.Level != in.Level && in.Level != "" {
		add("risk_changed", "", strings.TrimSpace(prev.Level+" ← "+in.Level), nil)
	}

	// parties: keep first response time; first response acknowledges the call
	prevResp := map[string]Party{}
	if prev != nil {
		for _, p := range prev.Parties {
			prevResp[p.Code] = p
		}
	}
	respAt := make([]*string, len(in.Requested))
	for i, code := range in.Requested {
		old, had := prevResp[code]
		if had && old.Response == in.Responses[i] {
			respAt[i] = old.RespondedAt
			continue
		}
		if in.Responses[i] == "pending" {
			continue
		}
		respAt[i] = &nowTS
		if in.Responses[i] == "responded" {
			add("party_responded", code, "", nil)
			if ackAt == nil {
				ackAt = &nowTS
			}
		} else {
			add("party_no_response", code, "", nil)
		}
	}

	prevSt := map[int64]StationState{}
	if prev != nil {
		for _, st := range prev.Stations {
			prevSt[st.StationID] = st
		}
	}
	calledAt := in.Date + " " + in.Time

	var id int64
	err = s.db.Tx(ctx, func(q *gen.Queries) error {
		if prev == nil {
			var dur *int64
			var started *string
			if in.StartedAt > 0 {
				started = clock.Ptr(time.Unix(in.StartedAt, 0))
				if d := now.Unix() - in.StartedAt; d >= 0 && d <= 24*3600 {
					dur = &d
				}
			}
			newID, err := q.CreateCall(ctx, gen.CreateCallParams{
				CalledAt: calledAt, CallTypeID: ct.ID, OfficerUserID: officer.ID, WriterUserID: actor.ID,
				ChannelID: s.dir.ChannelID(in.Channel), CallerContactID: callerID, CallerCode: in.CallerCode,
				CodeID: &codeID, Code: in.CaseCode, InitialCodeID: &codeID, RiskLevelID: riskID, LocationID: locID,
				Site: in.Site, Latitude: in.Lat, Longitude: in.Lng, ShiftID: shiftID, Status: statusCode(in.Status),
				MalikRef: strings.TrimSpace(in.MalikRef), Notes: strings.TrimSpace(in.Notes), StartedAt: started,
				AcknowledgedAt: ackAt, InProgressAt: progAt, ClosedAt: closedAt, DurationSec: dur,
				Source: "app", CreatedAt: nowTS, UpdatedAt: nowTS,
			})
			if err != nil {
				return err
			}
			id = newID
		} else {
			id = prev.ID
			lat, lng := in.Lat, in.Lng
			if lat == nil {
				lat, lng = prev.Lat, prev.Lng
			}
			if err := q.UpdateCall(ctx, gen.UpdateCallParams{
				ID: id, CalledAt: calledAt, CallTypeID: ct.ID, OfficerUserID: officer.ID, ChannelID: s.dir.ChannelID(in.Channel),
				CallerContactID: callerID, CallerCode: in.CallerCode, CodeID: &codeID, Code: in.CaseCode, RiskLevelID: riskID,
				LocationID: locID, Site: in.Site, Latitude: lat, Longitude: lng, ShiftID: shiftID, Status: statusCode(in.Status),
				MalikRef: strings.TrimSpace(in.MalikRef), Notes: strings.TrimSpace(in.Notes),
				AcknowledgedAt: ackAt, InProgressAt: progAt, ClosedAt: closedAt, UpdatedAt: nowTS,
			}); err != nil {
				return err
			}
		}
		if err := q.DeleteCallParties(ctx, id); err != nil {
			return err
		}
		for i, code := range in.Requested {
			var cid *int64
			if c, ok := s.dir.Contact(code); ok {
				cid = &c.ID
			}
			if err := q.AddCallParty(ctx, gen.AddCallPartyParams{CallID: id, Pos: int64(i), ContactID: cid, ContactCode: code, Response: in.Responses[i], RespondedAt: respAt[i]}); err != nil {
				return err
			}
		}
		if err := q.DeleteCallStations(ctx, id); err != nil {
			return err
		}
		seen := map[int64]bool{}
		for i, st := range in.Stations {
			sid, ok := s.dir.StationID(st.Name)
			if !ok || seen[sid] {
				continue
			}
			seen[sid] = true
			src := "main"
			if st.Source == "peek" || st.Source == "party" {
				src = st.Source
			}
			old := prevSt[sid]
			prep := keepOrStamp(st.Prepared || st.Arrived, old.PreparedAt, nowTS)
			arr := keepOrStamp(st.Arrived, old.ArrivedAt, nowTS)
			sidCopy := sid
			if prep != nil && old.PreparedAt == nil {
				events = append(events, ev{"station_prepared", "", "", nowTS, &sidCopy})
			}
			if arr != nil && old.ArrivedAt == nil {
				events = append(events, ev{"station_arrived", "", "", nowTS, &sidCopy})
			}
			if err := q.AddCallStation(ctx, gen.AddCallStationParams{CallID: id, StationID: sid, Pos: int64(i), Source: src, PreparedAt: prep, ArrivedAt: arr}); err != nil {
				return err
			}
		}
		for _, e := range events {
			if err := q.InsertEvent(ctx, gen.InsertEventParams{CallID: id, At: e.at, Kind: e.kind, UserID: actor.ID, ContactCode: e.contact, StationID: e.station, Detail: e.detail}); err != nil {
				return err
			}
		}
		for _, n := range in.NewNotes {
			text := strings.TrimSpace(n.Text)
			if text == "" {
				continue
			}
			at := nowTS
			if t, err := clock.Parse(n.At); err == nil && now.Sub(t) < 12*time.Hour && t.Sub(now) < 5*time.Minute {
				at = n.At
			}
			if err := q.InsertEvent(ctx, gen.InsertEventParams{CallID: id, At: at, Kind: "note", UserID: actor.ID, Detail: text}); err != nil {
				return err
			}
		}
		for _, n := range in.NoteEdits {
			if n.Delete {
				if _, err := q.DeleteNote(ctx, gen.DeleteNoteParams{ID: n.ID, CallID: id, UserID: actor.ID}); err != nil {
					return err
				}
			} else if t := strings.TrimSpace(n.Text); t != "" {
				if _, err := q.UpdateNote(ctx, gen.UpdateNoteParams{Detail: t, ID: n.ID, CallID: id, UserID: actor.ID}); err != nil {
					return err
				}
			}
		}
		action, detail := "create", fmt.Sprintf("%s | %s | %s | ضابط: %s", ct.Name, in.CaseCode, in.Status, officer.DisplayName)
		if prev != nil {
			action, detail = "update", diffSummary(*prev, in, officer.DisplayName)
			if in.Status == StatusClosed && prevStatus != StatusClosed {
				action = "close"
			} else if prevStatus == StatusClosed && in.Status != StatusClosed {
				action = "reopen"
			}
		}
		return q.InsertAudit(ctx, gen.InsertAuditParams{At: nowTS, UserID: actor.ID, CallID: &id, Action: action, Detail: detail})
	})
	return id, err
}

func keepOrStamp(on bool, old *string, now string) *string {
	if !on {
		return nil
	}
	if old != nil {
		return old
	}
	return &now
}

// SetGeo stores coordinates entered on the print card.
func (s *Service) SetGeo(ctx context.Context, id int64, lat, lng float64) error {
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return FieldErrors{"geo": "إحداثيات غير صحيحة"}
	}
	return s.db.Q.SetCallGeo(ctx, gen.SetCallGeoParams{Latitude: &lat, Longitude: &lng, UpdatedAt: clock.TS(s.Now()), ID: id})
}

func (s *Service) Delete(ctx context.Context, actor Actor, id int64) error {
	c, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	now := clock.TS(s.Now())
	return s.db.Tx(ctx, func(q *gen.Queries) error {
		if err := q.SoftDeleteCall(ctx, gen.SoftDeleteCallParams{DeletedAt: &now, ID: id}); err != nil {
			return err
		}
		return q.InsertAudit(ctx, gen.InsertAuditParams{At: now, UserID: actor.ID, CallID: &id, Action: "delete",
			Detail: fmt.Sprintf("%s | %s ← %s | %s", c.TypeName, c.CallerCode, c.RequestedCode, c.CaseCode)})
	})
}

func (s *Service) Get(ctx context.Context, id int64) (Full, error) {
	r, err := s.db.Q.GetCallView(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Full{}, ErrNotFound
	} else if err != nil {
		return Full{}, err
	}
	f := Full{Call: fromRow(r)}
	ps, err := s.db.Q.ListPartiesForCalls(ctx, []int64{id})
	if err != nil {
		return Full{}, err
	}
	f.Parties = partiesFrom(ps)[id]
	f.setParties(f.Parties)
	st, err := s.db.Q.ListCallStations(ctx, id)
	if err != nil {
		return Full{}, err
	}
	for _, x := range st {
		f.Stations = append(f.Stations, StationState{StationID: x.StationID, Name: x.Station, Source: x.Source, PreparedAt: x.PreparedAt, ArrivedAt: x.ArrivedAt})
	}
	evs, err := s.db.Q.ListEventsForCalls(ctx, []int64{id})
	if err != nil {
		return Full{}, err
	}
	f.Events = eventsFrom(evs)[id]
	f.Log = RenderLog(f.Events)
	return f, nil
}

// ListFilter selects calls for the rail and the export.
type ListFilter struct {
	Status    string // Arabic label, "active" (not closed) or "" for all
	Type      string
	OfficerID int64
	Q         string
	DateFrom  string
	DateTo    string
	Limit     int64
	WithLog   bool
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]Call, error) {
	st := f.Status
	if st != "" && st != "active" {
		st = statusCode(st)
	}
	to := ""
	if f.DateTo != "" {
		if t, err := time.Parse("2006-01-02", f.DateTo); err == nil {
			to = t.AddDate(0, 0, 1).Format("2006-01-02")
		}
	}
	if f.Limit == 0 {
		f.Limit = 300
	}
	rows, err := s.db.RQ.ListCallViews(ctx, gen.ListCallViewsParams{
		Status: st, CallType: f.Type, OfficerID: f.OfficerID, DateFrom: f.DateFrom, DateTo: to, Q: strings.TrimSpace(f.Q), Lim: f.Limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]Call, len(rows))
	ids := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = fromRow(gen.GetCallViewRow(r))
		ids[i] = r.ID
	}
	if len(ids) == 0 {
		return out, nil
	}
	ps, err := s.db.RQ.ListPartiesForCalls(ctx, ids)
	if err != nil {
		return nil, err
	}
	byCall := partiesFrom(ps)
	var evs map[int64][]Event
	if f.WithLog {
		er, err := s.db.RQ.ListEventsForCalls(ctx, ids)
		if err != nil {
			return nil, err
		}
		evs = eventsFrom(er)
	}
	for i := range out {
		out[i].setParties(byCall[out[i].ID])
		if f.WithLog {
			out[i].Log = RenderLog(evs[out[i].ID])
		}
	}
	return out, nil
}

// UnitStatus is one call-sign's latest announced status.
type UnitStatus struct {
	Code, Name, Dept, Key, Status, Since string
}

// UnitBoard returns the latest unit status per call-sign within the window.
func (s *Service) UnitBoard(ctx context.Context, window time.Duration) ([]UnitStatus, error) {
	rows, err := s.db.RQ.ListUnitStatusCalls(ctx, gen.ListUnitStatusCallsParams{TypeCode: directory.TypeUnitStatus, Since: clock.TS(s.Now().Add(-window))})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []UnitStatus
	for _, r := range rows {
		if seen[r.CallerCode] {
			continue
		}
		seen[r.CallerCode] = true
		key := r.StatusKey
		if key == "report_ok" {
			key = "available"
		}
		out = append(out, UnitStatus{Code: r.CallerCode, Name: r.CallerName, Dept: r.CallerDept, Key: key, Status: r.StatusDesc, Since: r.CalledAt})
	}
	return out, nil
}

func diffSummary(p Full, in Input, officer string) string {
	var ch []string
	cmp := func(label, a, b string) {
		if a != b {
			ch = append(ch, label+": "+a+" ← "+b)
		}
	}
	cmp("الضابط", p.OfficerName, officer)
	cmp("الرمز", p.CaseCode, in.CaseCode)
	cmp("المستوى", p.Level, in.Level)
	cmp("المشعر", p.Location, in.Location)
	cmp("الموقع", p.Site, in.Site)
	cmp("حالة البلاغ", p.Status, in.Status)
	cmp("المطلوب", p.RequestedCode, strings.Join(in.Requested, " | "))
	cmp("الطالب", p.CallerCode, in.CallerCode)
	cmp("رقم مالك", p.MalikRef, strings.TrimSpace(in.MalikRef))
	if len(in.NewNotes) > 0 {
		ch = append(ch, fmt.Sprintf("%d ملاحظة جديدة", len(in.NewNotes)))
	}
	if len(ch) == 0 {
		return "تحديث"
	}
	return strings.Join(ch, " | ")
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
