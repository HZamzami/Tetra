// Package calls holds the business rules for radio calls (النداءات): typed
// calls, lifecycle timestamps, party responses, station progress, structured
// events (the call log) and audit.
package calls

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/places"
	"github.com/HZamzami/tetra/internal/shift"
)

// Station is a responding station. Its times, like every …At in Input, are as
// the operator gave them (see timeReader.read); "" = it happened, time unknown.
type Station struct {
	Name       string
	Prepared   bool
	Arrived    bool
	PreparedAt string
	ArrivedAt  string
	Source     string // main | peek | party
	Units      []Unit // which call-signs of the station (optional)
}

// Unit is one call-sign of a responding station (اسكان 20 of محطة إسكان).
type Unit struct {
	Code       string
	Prepared   bool
	Arrived    bool
	PreparedAt string
	ArrivedAt  string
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
	ID          int64
	Type        string // call type code
	Date        string
	Time        string
	OfficerID   int64
	Channel     string
	CallerCode  string
	Requested   []string
	Responses   []string // parallel to Requested: pending | responded | no_response
	ResponsesAt []string // parallel to Requested: when each answered, or was given up on
	CaseCode    string
	Level       string
	Location    string
	PlaceID     int64  // picked from the place list (Maximo locations)
	PlaceCode   string // set from PlaceID by Validate
	Site        string // landmark text, or the location when it is not in the list
	Lat, Lng    *float64
	Notes       string // internal operator notes
	NewNotes    []NoteInput
	NoteEdits   []NoteEdit
	Status      string // Arabic label
	StatusAt    string // when Status changed to its new value
	MalikRef    string
	Stations    []Station
	StartedAt   int64
	TimeEdits   []TimeEdit
	TimeGuessed bool     // Date/Time are just when the form was filled in; the operator did not confirm them
	Outcome     string   // outcome code, required when an incident is closed
	DuplicateOf int64    // with outcome "duplicate": the earlier call
	Agencies    []string // external agencies involved (contact codes)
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
	db     *db.DB
	dir    *directory.Directory
	places *places.Index
	Now    func() time.Time
}

func NewService(d *db.DB, dir *directory.Directory, ix *places.Index, loc *time.Location) *Service {
	if ix == nil {
		ix = &places.Index{}
	}
	return &Service{db: d, dir: dir, places: ix, Now: func() time.Time { return time.Now().In(loc) }}
}

// Places is the place index the service resolves picked places with.
func (s *Service) Places() *places.Index { return s.places }

func (s *Service) Validate(in *Input) FieldErrors {
	fe := FieldErrors{}
	if _, ok := s.dir.CallType(in.Type); !ok {
		in.Type = directory.TypeIncident
	}
	in.Channel = strings.TrimSpace(in.Channel)
	in.CallerCode = directory.CleanCode(in.CallerCode)
	in.CaseCode = strings.TrimSpace(in.CaseCode)
	in.Site = directory.CleanText(in.Site)
	var req, resp, respAt []string
	for i, r := range in.Requested {
		r = directory.CleanCode(r)
		if r == "" || r == in.CallerCode || contains(req, r) {
			continue
		}
		req = append(req, r)
		x, at := "pending", ""
		if i < len(in.Responses) && (in.Responses[i] == "responded" || in.Responses[i] == "no_response") {
			x = in.Responses[i]
			if i < len(in.ResponsesAt) {
				at = in.ResponsesAt[i]
			}
		}
		resp, respAt = append(resp, x), append(respAt, at)
	}
	if !usesRequested(in.Type) {
		req, resp, respAt = nil, nil, nil
	}
	if !usesCaller(in.Type) {
		in.CallerCode = ""
	}
	in.Requested, in.Responses, in.ResponsesAt = req, resp, respAt
	if in.Status != StatusClosed && in.Status != StatusInProgress {
		in.Status = StatusOpen
	}
	in.PlaceCode = ""
	if usesLocation(in.Type) {
		if in.PlaceID != 0 {
			if p, ok := s.places.Get(in.PlaceID); ok {
				in.Location, in.PlaceCode = p.Location, p.Code
			} else {
				in.PlaceID = 0
			}
		}
		if _, ok := s.dir.LocationID(in.Location); !ok {
			in.Location = directory.Locations[0]
		}
	} else {
		in.Location, in.Site, in.Stations, in.PlaceID = "", "", nil, 0
	}
	in.Stations = s.cleanStations(in.Stations)
	in.MalikRef = directory.Fold(in.MalikRef)
	if in.MalikRef != "" && strings.Trim(in.MalikRef, "0123456789") != "" {
		fe["malik_ref"] = "رقم بلاغ مالك أرقام فقط"
	}
	if in.Type == directory.TypeIncident {
		if in.PlaceID == 0 && in.Site == "" {
			fe["place"] = "اختر الموقع: رقم الشاخص أو الدورة أو المبنى"
		}
		if OutcomeLabel(in.Outcome) == "" {
			in.Outcome = ""
		}
		if in.Status == StatusClosed && in.Outcome == "" {
			fe["outcome"] = "اختر نتيجة البلاغ قبل الإغلاق"
		}
		in.Agencies = s.cleanAgencies(in.Agencies)
	} else {
		in.Outcome, in.Agencies = "", nil
	}
	if in.Outcome != "duplicate" || in.DuplicateOf == in.ID {
		in.DuplicateOf = 0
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
	if fe["date"] == "" && fe["time"] == "" {
		called, err := clock.Parse(in.Date + " " + in.Time)
		switch {
		case err != nil:
			fe["time"] = "الوقت غير صحيح"
		case called.Sub(s.Now()) > clockSkew:
			fe["time"] = "وقت النداء لم يأتِ بعد"
		case in.TimeGuessed && in.ID == 0 && in.Type == directory.TypeIncident && in.looksFinished():
			// Every response time is measured from the call time, so a finished
			// incident must not silently get the moment it was written up.
			fe["time"] = "متى كان النداء؟ اكتب وقته، أو اضغط «مباشر» إن كنت تسجّله لحظة حدوثه"
		}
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

// looksFinished says the incident had already been handled when it was entered.
func (in *Input) looksFinished() bool {
	return in.Status == StatusClosed || slices.ContainsFunc(in.Stations, func(st Station) bool { return st.Arrived })
}

// cleanStations keeps each station once and each unit once, with units
// resolved to their directory call-sign ("امن 2" → "أمن 2").
func (s *Service) cleanStations(in []Station) []Station {
	var out []Station
	seen := map[string]bool{}
	for _, st := range in {
		st.Name = directory.CleanText(st.Name)
		if st.Name == "" || seen[st.Name] {
			continue
		}
		seen[st.Name] = true
		var units []Unit
		for _, u := range st.Units {
			c, ok := s.dir.Contact(u.Code)
			if !ok || seen[st.Name+"|"+c.Code] {
				continue
			}
			seen[st.Name+"|"+c.Code] = true
			u.Code = c.Code
			u.Prepared = u.Prepared || u.Arrived
			units = append(units, u)
			st.Prepared = st.Prepared || u.Prepared
			st.Arrived = st.Arrived || u.Arrived
		}
		st.Units = units
		out = append(out, st)
	}
	return out
}

// cleanAgencies keeps known external agencies, once each, in directory spelling.
func (s *Service) cleanAgencies(in []string) []string {
	var out []string
	for _, a := range in {
		if c, ok := s.dir.Contact(a); ok && c.OrgType == "external" && !contains(out, c.Code) {
			out = append(out, c.Code)
		}
	}
	return out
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

	calledAt := in.Date + " " + in.Time
	called, err := clock.Parse(calledAt)
	if err != nil {
		return 0, FieldErrors{"time": "الوقت غير صحيح"}
	}
	times := timeReader{called: called, now: now}

	prevStatus := ""
	var fixes []timeFix
	var ackAt, progAt, closedAt *string
	prevResp := map[string]Party{}
	prevSt := map[int64]StationState{}
	prevUnit := map[string]UnitState{}
	logEnd := calledAt // lines whose time is unknown go after what is already logged
	if prev != nil {
		fixes = prev.correctTimes(&times, in.TimeEdits, actor.ID)
		prevStatus, ackAt, progAt, closedAt = prev.Status, prev.AcknowledgedAt, prev.InProgressAt, prev.ClosedAt
		for _, p := range prev.Parties {
			prevResp[p.Code] = p
		}
		for _, st := range prev.Stations {
			prevSt[st.StationID] = st
			for _, u := range st.Units {
				prevUnit[fmt.Sprint(st.StationID)+"|"+u.Code] = u
			}
		}
		for _, e := range prev.Events {
			logEnd = max(logEnd, e.At)
		}
	}

	var events []gen.InsertEventParams
	add := func(kind, contact, detail string, station *int64, at *string, after string) {
		e := gen.InsertEventParams{At: after, Kind: kind, UserID: actor.ID, ContactCode: contact, StationID: station, Detail: detail}
		if at != nil {
			e.At, e.IsTimeKnown = *at, 1
		}
		events = append(events, e)
	}
	if prev == nil {
		add("received", "", in.CaseCode, nil, &calledAt, "")
	}
	if prev != nil && prev.CaseCode != in.CaseCode {
		add("code_changed", "", prev.CaseCode+" ← "+in.CaseCode, nil, &nowTS, "")
	}
	if prev != nil && prev.Level != in.Level && in.Level != "" {
		add("risk_changed", "", strings.TrimSpace(prev.Level+" ← "+in.Level), nil, &nowTS, "")
	}

	// parties: the earliest known answer acknowledges the call
	respAt := make([]*string, len(in.Requested))
	var answers []*string
	answered := false
	for i, code := range in.Requested {
		resp, old := in.Responses[i], prevResp[code]
		at, isNew := times.step(resp != "pending", old.Response == resp, old.RespondedAt, "رد "+code, in.ResponsesAt[i])
		respAt[i] = at
		if resp == "responded" {
			answered, answers = true, append(answers, at)
		}
		if isNew {
			add("party_"+resp, code, "", nil, at, logEnd)
		}
	}
	if answered {
		ackAt = earliest(answers...)
	}

	// stations: a station's own time is the first of its units'
	type stationRow struct {
		station gen.AddCallStationParams
		units   []gen.AddCallStationUnitParams
	}
	var stations []stationRow
	seen := map[int64]bool{}
	for i, st := range in.Stations {
		sid, ok := s.dir.StationID(st.Name)
		if !ok || seen[sid] {
			continue
		}
		seen[sid] = true
		old := prevSt[sid]
		row := stationRow{station: gen.AddCallStationParams{StationID: sid, Pos: int64(i), Source: "main",
			IsPrepared: flag(st.Prepared || st.Arrived), IsArrived: flag(st.Arrived)}}
		if st.Source == "peek" || st.Source == "party" {
			row.station.Source = st.Source
		}
		// Units first: "تم تحضير اسكان 20 (محطة إسكان)" says who, so the station
		// line is only logged when no unit was named.
		var preps, arrs []*string
		unitPrep, unitArr := false, false
		for j, u := range st.Units {
			ou := prevUnit[fmt.Sprint(sid)+"|"+u.Code]
			prep, newPrep := times.step(u.Prepared, ou.Prepared, ou.PreparedAt, "تحضير "+u.Code, u.PreparedAt)
			arr, newArr := times.step(u.Arrived, ou.Arrived, ou.ArrivedAt, "وصول "+u.Code, u.ArrivedAt)
			times.inOrder(u.Code, prep, arr)
			if newPrep {
				add("station_prepared", u.Code, "", &sid, prep, logEnd)
			}
			if newArr {
				add("station_arrived", u.Code, "", &sid, arr, lastOf(logEnd, prep))
			}
			unitPrep, unitArr = unitPrep || newPrep, unitArr || newArr
			preps, arrs = append(preps, prep), append(arrs, arr)
			c, _ := s.dir.Contact(u.Code)
			row.units = append(row.units, gen.AddCallStationUnitParams{StationID: sid, ContactID: &c.ID, ContactCode: u.Code, Pos: int64(j),
				IsPrepared: flag(u.Prepared), PreparedAt: prep, IsArrived: flag(u.Arrived), ArrivedAt: arr})
		}
		prep, newPrep := times.step(st.Prepared || st.Arrived, old.Prepared || unitPrep, old.PreparedAt, "تحضير "+st.Name, st.PreparedAt)
		arr, newArr := times.step(st.Arrived, old.Arrived || unitArr, old.ArrivedAt, "وصول "+st.Name, st.ArrivedAt)
		if newPrep {
			add("station_prepared", "", "", &sid, prep, logEnd)
		}
		if newArr {
			add("station_arrived", "", "", &sid, arr, lastOf(logEnd, prep))
		}
		row.station.PreparedAt = earliest(append(preps, prep)...)
		row.station.ArrivedAt = earliest(append(arrs, arr)...)
		if len(st.Units) == 0 {
			times.inOrder(st.Name, prep, arr)
		}
		stations = append(stations, row)
	}

	for _, n := range in.NewNotes {
		if text := strings.TrimSpace(n.Text); text != "" {
			add("note", "", text, nil, times.read("«"+text+"»", n.At), logEnd)
		}
	}

	// status last: it closes the log
	instant := ct.DefaultStatus == "closed"
	if in.Status != prevStatus {
		for _, e := range events {
			logEnd = max(logEnd, e.At)
		}
		switch in.Status {
		case StatusInProgress:
			at := times.read("بدء المعالجة", in.StatusAt)
			if progAt == nil {
				progAt = at
			}
			closedAt = nil
			add("in_progress", "", "", nil, at, logEnd)
		case StatusClosed:
			if prev == nil && instant {
				closedAt = &calledAt // over as soon as it was said
				break
			}
			closedAt = times.read("الإغلاق", in.StatusAt)
			add("closed", "", OutcomeLabel(in.Outcome), nil, closedAt, logEnd)
		case StatusOpen:
			closedAt = nil
			if prevStatus == StatusClosed {
				add("reopened", "", "", nil, times.read("إعادة الفتح", in.StatusAt), logEnd)
			}
		}
	} else if instant && prev != nil && prev.ClosedAt != nil && *prev.ClosedAt == prev.CalledAt {
		closedAt = &calledAt
	}
	if len(times.errs) > 0 {
		return 0, FieldErrors{"times": strings.Join(times.errs, " · ")}
	}
	if prev != nil && calledAt != prev.CalledAt {
		first := earliest(append([]*string{progAt, closedAt}, respAt...)...)
		for _, row := range stations {
			first = earliest(first, row.station.PreparedAt, row.station.ArrivedAt)
		}
		if first != nil && *first < calledAt {
			return 0, FieldErrors{"time": "وقت النداء بعد أوقات مسجلة في السجل. صحّحها أيضًا"}
		}
	}

	// A picked place brings its coordinates unless the operator set their own.
	if in.Lat == nil && in.PlaceID != 0 {
		if p, ok := s.places.Get(in.PlaceID); ok && p.Lat != nil && p.Quality != places.CoordSuspect {
			in.Lat, in.Lng = p.Lat, p.Lng
		}
	}
	var placeID, dupOf *int64
	if in.PlaceID != 0 {
		placeID = &in.PlaceID
	}
	if in.DuplicateOf != 0 {
		dupOf = &in.DuplicateOf
	}
	var outcome *string
	if in.Outcome != "" {
		outcome = &in.Outcome
	}

	var id int64
	err = s.db.Tx(ctx, func(q *gen.Queries) error {
		if prev == nil {
			var dur *int64
			var started *string
			if in.StartedAt > 0 {
				started = clock.Ptr(time.Unix(in.StartedAt, 0))
				// Filling in the form took as long as the call only when it was live.
				late := time.Unix(in.StartedAt, 0).Sub(called) >= lateAfter
				if d := now.Unix() - in.StartedAt; !late && d >= 0 && d <= 24*3600 {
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
				PlaceID: placeID, PlaceCode: in.PlaceCode, Outcome: outcome, DuplicateOfCallID: dupOf,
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
				PlaceID: placeID, PlaceCode: in.PlaceCode, Outcome: outcome, DuplicateOfCallID: dupOf,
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
		if err := q.DeleteCallStationUnits(ctx, id); err != nil {
			return err
		}
		for _, row := range stations {
			for _, u := range row.units {
				u.CallID = id
				if err := q.AddCallStationUnit(ctx, u); err != nil {
					return err
				}
			}
			row.station.CallID = id
			if err := q.AddCallStation(ctx, row.station); err != nil {
				return err
			}
		}
		if err := q.DeleteCallAgencies(ctx, id); err != nil {
			return err
		}
		for _, a := range in.Agencies {
			var cid *int64
			if c, ok := s.dir.Contact(a); ok {
				cid = &c.ID
			}
			if err := q.AddCallAgency(ctx, gen.AddCallAgencyParams{CallID: id, ContactID: cid, ContactCode: a}); err != nil {
				return err
			}
		}
		for _, e := range events {
			e.CallID = id
			if err := q.InsertEvent(ctx, e); err != nil {
				return err
			}
		}
		for _, f := range fixes {
			if err := q.SetEventTime(ctx, gen.SetEventTimeParams{At: f.At, IsTimeKnown: flag(f.TimeKnown), ID: f.ID, CallID: id}); err != nil {
				return err
			}
		}
		if prev != nil && calledAt != prev.CalledAt {
			if err := q.MoveReceivedEvent(ctx, gen.MoveReceivedEventParams{CalledAt: calledAt, CallID: id}); err != nil {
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
			action, detail = "update", diffSummary(*prev, in, officer.DisplayName, fixes)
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
	us, err := s.db.Q.ListCallStationUnits(ctx, id)
	if err != nil {
		return Full{}, err
	}
	units := map[int64][]UnitState{}
	for _, u := range us {
		units[u.StationID] = append(units[u.StationID], UnitState{Code: u.ContactCode, Prepared: u.IsPrepared == 1, PreparedAt: u.PreparedAt, Arrived: u.IsArrived == 1, ArrivedAt: u.ArrivedAt})
	}
	for _, x := range st {
		f.Stations = append(f.Stations, StationState{StationID: x.StationID, Name: x.Station, Source: x.Source,
			Prepared: x.IsPrepared == 1, PreparedAt: x.PreparedAt, Arrived: x.IsArrived == 1, ArrivedAt: x.ArrivedAt, Units: units[x.StationID]})
	}
	if f.Agencies, err = s.db.Q.ListCallAgencies(ctx, id); err != nil {
		return Full{}, err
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
	q := strings.TrimSpace(f.Q)
	if n := directory.Fold(q); strings.Trim(n, "0123456789./") == "" {
		q = n // ١٧/٤٠٤ = 17/404
	}
	rows, err := s.db.RQ.ListCallViews(ctx, gen.ListCallViewsParams{
		Status: st, CallType: f.Type, OfficerID: f.OfficerID, DateFrom: f.DateFrom, DateTo: to, Q: q, Lim: f.Limit,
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

func diffSummary(p Full, in Input, officer string, fixes []timeFix) string {
	var ch []string
	cmp := func(label, a, b string) {
		switch a {
		case b:
		case "":
			ch = append(ch, label+": "+b)
		default:
			ch = append(ch, label+": "+a+" ← "+b)
		}
	}
	cmp("الضابط", p.OfficerName, officer)
	cmp("الرمز", p.CaseCode, in.CaseCode)
	cmp("المستوى", p.Level, in.Level)
	cmp("المشعر", p.Location, in.Location)
	cmp("الموقع", p.Site, in.Site)
	cmp("الشاخص/المكان", p.PlaceCode, in.PlaceCode)
	cmp("النتيجة", OutcomeLabel(p.Outcome), OutcomeLabel(in.Outcome))
	cmp("حالة البلاغ", p.Status, in.Status)
	cmp("المطلوب", p.RequestedCode, strings.Join(in.Requested, " | "))
	cmp("المتصل", p.CallerCode, in.CallerCode)
	cmp("رقم بلاغ مالك", p.MalikRef, strings.TrimSpace(in.MalikRef))
	cmp("وقت النداء", p.CalledAt, in.Date+" "+in.Time)
	for _, f := range fixes {
		ch = append(ch, f.String())
	}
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
