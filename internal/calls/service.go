// Package calls holds the business rules for radio calls (النداءات):
// resolving operator input to reference data, the automatic call log,
// station progress timestamps, closing and audit.
package calls

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"tetra/internal/clock"
	"tetra/internal/db"
	"tetra/internal/db/gen"
	"tetra/internal/directory"
	"tetra/internal/shift"
)

type Station struct {
	Name     string
	Prepared bool
	Arrived  bool
	Source   string // main | peek
}

// Input is what the operator submitted.
type Input struct {
	ID         int64
	Date       string // YYYY-MM-DD
	Time       string // HH:MM:SS
	OfficerID  int64
	Channel    string
	CallerCode string
	Requested  []string // first is the main requested party
	CaseCode   string
	Level      string
	Location   string
	Log        string
	Notes      string
	Status     string // Arabic label
	MalikRef   string
	Stations   []Station
	StartedAt  int64 // unix seconds the form was opened (new calls only)
}

// Actor is the logged-in user (always the writer / الكاتب).
type Actor struct {
	ID   int64
	Name string
}

// FieldErrors maps form field names to plain-Arabic messages.
type FieldErrors map[string]string

func (f FieldErrors) Error() string { return "invalid call" }

var ErrNotFound = errors.New("call not found")

const LevelAssessing = directory.LevelAssessing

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
	in.Channel = strings.TrimSpace(in.Channel)
	in.CallerCode = directory.CleanCode(in.CallerCode)
	in.CaseCode = strings.TrimSpace(in.CaseCode)
	var req []string
	for _, r := range in.Requested {
		if r = directory.CleanCode(r); r != "" && r != in.CallerCode && !contains(req, r) {
			req = append(req, r)
		}
	}
	in.Requested = req
	if in.Status != StatusClosed {
		in.Status = StatusOpen
	}
	if _, ok := s.dir.LocationID(in.Location); !ok {
		in.Location = directory.Locations[0]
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
	if in.CaseCode == "" {
		fe["case_code"] = "اختر رمز الحالة"
	} else if cc, ok := s.dir.Code(in.CaseCode); !ok {
		fe["case_code"] = "هذا الرمز غير موجود في القائمة"
	} else if len(cc.Levels) > 0 {
		_, known := cc.Level(in.Level)
		if !known && !(cc.NumericRisk() && in.Level == LevelAssessing) {
			fe["level"] = "اختر مستوى الخطورة"
		}
	} else {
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

	var prev *Full
	if in.ID != 0 {
		p, err := s.Get(ctx, in.ID)
		if err != nil {
			return 0, err
		}
		prev = &p
	}

	cc, _ := s.dir.Code(in.CaseCode)
	caseID := cc.ID
	var riskID *int64
	if l, ok := cc.Level(in.Level); ok {
		riskID = &l.ID
	} else if in.Level == LevelAssessing {
		id := s.dir.AssessingLevelID()
		riskID = &id
	}
	locID, _ := s.dir.LocationID(in.Location)
	var shiftID *int64
	if sh := shift.FindClock(s.dir.Shifts(), in.Time); sh.ID != 0 {
		shiftID = &sh.ID
	}
	var callerID *int64
	if c, ok := s.dir.Contact(in.CallerCode); ok {
		callerID = &c.ID
	}

	wasClosed := prev != nil && prev.Status == StatusClosed
	nowClosed := in.Status == StatusClosed && !wasClosed
	var closedAt *string
	switch {
	case in.Status == StatusClosed && wasClosed:
		closedAt = prev.ClosedAt
	case nowClosed:
		closedAt = &nowTS
	}

	logText := BuildLog(in.Log, LogChange{
		IsNew:       prev == nil,
		CodeChanged: prev == nil || prev.CaseCode != in.CaseCode,
		Code:        in.CaseCode,
		DefaultLog:  cc.DefaultLog,
		NowClosed:   nowClosed && prev != nil,
		Status:      in.Status,
		Stations:    in.Stations,
		At:          now,
	})

	// Station progress keeps its first timestamp across saves.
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
				st := time.Unix(in.StartedAt, 0)
				started = clock.Ptr(st)
				if d := now.Unix() - in.StartedAt; d >= 0 && d <= 24*3600 {
					dur = &d
				}
			}
			newID, err := q.CreateCall(ctx, gen.CreateCallParams{
				CalledAt: calledAt, OfficerUserID: officer.ID, WriterUserID: actor.ID,
				ChannelID: s.dir.ChannelID(in.Channel), CallerContactID: callerID, CallerCode: in.CallerCode,
				CaseCodeID: &caseID, CaseCode: in.CaseCode, RiskLevelID: riskID, LocationID: locID, ShiftID: shiftID,
				Status: statusCode(in.Status), MalikRef: strings.TrimSpace(in.MalikRef), CallLog: logText,
				Notes: strings.TrimSpace(in.Notes), StartedAt: started, ClosedAt: closedAt, DurationSec: dur,
				Source: "app", CreatedAt: nowTS, UpdatedAt: nowTS,
			})
			if err != nil {
				return err
			}
			id = newID
		} else {
			id = prev.ID
			if err := q.UpdateCall(ctx, gen.UpdateCallParams{
				ID: id, CalledAt: calledAt, OfficerUserID: officer.ID, ChannelID: s.dir.ChannelID(in.Channel),
				CallerContactID: callerID, CallerCode: in.CallerCode, CaseCodeID: &caseID, CaseCode: in.CaseCode,
				RiskLevelID: riskID, LocationID: locID, ShiftID: shiftID, Status: statusCode(in.Status),
				MalikRef: strings.TrimSpace(in.MalikRef), CallLog: logText, Notes: strings.TrimSpace(in.Notes),
				ClosedAt: closedAt, UpdatedAt: nowTS,
			}); err != nil {
				return err
			}
		}
		if err := s.writeParties(ctx, q, id, in.Requested); err != nil {
			return err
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
			if st.Source == "peek" {
				src = "peek"
			}
			old := prevSt[sid]
			prep, arr := keepOrStamp(st.Prepared || st.Arrived, old.PreparedAt, nowTS), keepOrStamp(st.Arrived, old.ArrivedAt, nowTS)
			if err := q.AddCallStation(ctx, gen.AddCallStationParams{
				CallID: id, StationID: sid, Pos: int64(i), Source: src, PreparedAt: prep, ArrivedAt: arr,
			}); err != nil {
				return err
			}
		}
		action, detail := "create", fmt.Sprintf("%s | %s | ضابط: %s", in.CaseCode, in.Status, officer.DisplayName)
		if prev != nil {
			action, detail = "update", diffSummary(*prev, in, officer.DisplayName)
			if nowClosed {
				action = "close"
			} else if wasClosed && in.Status == StatusOpen {
				action = "reopen"
			}
		}
		return q.InsertAudit(ctx, gen.InsertAuditParams{At: nowTS, UserID: actor.ID, CallID: &id, Action: action, Detail: detail})
	})
	return id, err
}

// keepOrStamp: on → keep the earlier timestamp or stamp now; off → NULL.
func keepOrStamp(on bool, old *string, now string) *string {
	if !on {
		return nil
	}
	if old != nil {
		return old
	}
	return &now
}

func (s *Service) writeParties(ctx context.Context, q *gen.Queries, id int64, codes []string) error {
	if err := q.DeleteCallParties(ctx, id); err != nil {
		return err
	}
	for i, code := range codes {
		var cid *int64
		if c, ok := s.dir.Contact(code); ok {
			cid = &c.ID
		}
		if err := q.AddCallParty(ctx, gen.AddCallPartyParams{CallID: id, Pos: int64(i), ContactID: cid, ContactCode: code}); err != nil {
			return err
		}
	}
	return nil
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
		return q.InsertAudit(ctx, gen.InsertAuditParams{
			At: now, UserID: actor.ID, CallID: &id, Action: "delete",
			Detail: fmt.Sprintf("%s ← %s | %s", c.CallerCode, c.RequestedCode, c.CaseCode),
		})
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
	var parties []Party
	for _, p := range ps {
		f.Parties = append(f.Parties, p.ContactCode)
		parties = append(parties, Party{p.ContactCode, p.ContactName, p.Department})
	}
	f.setParties(parties)
	st, err := s.db.Q.ListCallStations(ctx, id)
	if err != nil {
		return Full{}, err
	}
	for _, x := range st {
		f.Stations = append(f.Stations, StationState{StationID: x.StationID, Name: x.Station, Source: x.Source, PreparedAt: x.PreparedAt, ArrivedAt: x.ArrivedAt})
	}
	return f, nil
}

// ListFilter selects calls for the rail and the export.
type ListFilter struct {
	Status    string // Arabic label or "" for all
	OfficerID int64
	Q         string
	DateFrom  string // inclusive YYYY-MM-DD
	DateTo    string // inclusive YYYY-MM-DD
	Limit     int64
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]Call, error) {
	st := ""
	if f.Status != "" {
		st = statusCode(f.Status)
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
		Status: st, OfficerID: f.OfficerID, DateFrom: f.DateFrom, DateTo: to, Q: strings.TrimSpace(f.Q), Lim: f.Limit,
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
	byCall := map[int64][]Party{}
	for _, p := range ps {
		byCall[p.CallID] = append(byCall[p.CallID], Party{p.ContactCode, p.ContactName, p.Department})
	}
	for i := range out {
		out[i].setParties(byCall[out[i].ID])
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
	cmp("الحالة", p.CaseCode, in.CaseCode)
	cmp("المستوى", p.Level, in.Level)
	cmp("المشعر", p.Location, in.Location)
	cmp("حالة البلاغ", p.Status, in.Status)
	cmp("المطلوب", p.RequestedCode, strings.Join(in.Requested, " | "))
	cmp("الطالب", p.CallerCode, in.CallerCode)
	cmp("رقم مالك", p.MalikRef, strings.TrimSpace(in.MalikRef))
	if strings.TrimSpace(p.Notes) != strings.TrimSpace(in.Notes) {
		ch = append(ch, "الملاحظات")
	}
	if len(ch) == 0 {
		return "تحديث السجل"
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
