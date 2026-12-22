package calls

import (
	"context"
	"strings"

	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/shift"
)

// ImportRow is one legacy spreadsheet row, already parsed to text.
type ImportRow struct {
	LegacyID, Date, Time, Officer, Writer, Channel, CallerCode, Requested, CaseCode string
	Level, Location, Log, Notes, Status, MalikRef, ClosedAt                         string
	DurationSec                                                                     *int64
}

// legacyType maps the old mixed code list onto call types.
func (s *Service) legacyType(code string) (typeCode string, cc directory.CaseCode, found bool, noResponse bool) {
	if c, ok := s.dir.Code(code); ok {
		return c.Type, c, true, false
	}
	switch {
	case code == "تجربة جهاز":
		return directory.TypeRadioCheck, cc, false, false
	case code == "توصيل":
		c, ok := s.dir.CodeByKey(directory.TypePatch, "connected")
		return directory.TypePatch, c, ok, false
	case code == "طلب":
		return directory.TypeRequest, cc, false, false
	case code == "لم يستجب":
		return directory.TypeRequest, cc, false, true
	case strings.HasPrefix(code, "تعميم"):
		return directory.TypeBroadcast, cc, false, false
	case strings.HasPrefix(code, "محضر"):
		return directory.TypeViolation, cc, false, false
	}
	return directory.TypeIncident, cc, false, false
}

// Import stores a legacy row inside an existing transaction.
func (s *Service) Import(ctx context.Context, q *gen.Queries, actor Actor, users map[string]int64, r ImportRow) (int64, error) {
	now := clock.TS(s.Now())
	officerID, writerID := actor.ID, actor.ID
	if id, ok := users[directory.CleanText(r.Officer)]; ok {
		officerID, writerID = id, id
	}
	if id, ok := users[directory.CleanText(r.Writer)]; ok {
		writerID = id
	}
	caller := directory.CleanCode(r.CallerCode)
	code := strings.TrimSpace(r.CaseCode)
	typeCode, cc, found, noResp := s.legacyType(code)
	ct, _ := s.dir.CallType(typeCode)
	var callerID, codeID, riskID, shiftID, locID *int64
	if c, ok := s.dir.Contact(caller); ok {
		callerID = &c.ID
	}
	if found {
		codeID = &cc.ID
		code = cc.Code
		if l, ok := cc.Level(strings.TrimSpace(r.Level)); ok {
			riskID = &l.ID
		}
	}
	if usesLocation(typeCode) {
		if id, ok := s.dir.LocationID(strings.TrimSpace(r.Location)); ok {
			locID = &id
		}
	}
	if sh := shift.FindClock(s.dir.Shifts(), r.Time); sh.ID != 0 {
		shiftID = &sh.ID
	}
	status := "open"
	if r.Status == StatusClosed || ct.DefaultStatus == "closed" {
		status = "closed"
	}
	var closedAt *string
	if status == "closed" {
		switch {
		case len(r.ClosedAt) == 19:
			closedAt = &r.ClosedAt
		case ct.DefaultStatus == "closed": // over as soon as it was made
			v := r.Date + " " + r.Time
			closedAt = &v
		} // otherwise closed, but nobody wrote when: unknown
	}
	calledAt := r.Date + " " + r.Time
	id, err := q.CreateCall(ctx, gen.CreateCallParams{
		CalledAt: calledAt, CallTypeID: ct.ID, OfficerUserID: officerID, WriterUserID: writerID,
		ChannelID: s.dir.ChannelID(strings.TrimSpace(r.Channel)), CallerContactID: callerID, CallerCode: caller,
		CodeID: codeID, Code: code, InitialCodeID: codeID, RiskLevelID: riskID, LocationID: locID, ShiftID: shiftID,
		Status: status, MalikRef: strings.TrimSpace(r.MalikRef), Notes: strings.TrimSpace(r.Notes),
		ClosedAt: closedAt, DurationSec: r.DurationSec, Source: "import", LegacyID: strings.TrimSpace(r.LegacyID),
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return 0, err
	}
	pos := 0
	for _, c := range strings.Split(r.Requested, "|") {
		if c = directory.CleanCode(c); c == "" {
			continue
		}
		var cid *int64
		if x, ok := s.dir.Contact(c); ok {
			cid = &x.ID
		}
		resp := "pending"
		if noResp {
			resp = "no_response"
		}
		if err := q.AddCallParty(ctx, gen.AddCallPartyParams{CallID: id, Pos: int64(pos), ContactID: cid, ContactCode: c, Response: resp}); err != nil {
			return 0, err
		}
		pos++
	}
	if err := q.InsertEvent(ctx, gen.InsertEventParams{CallID: id, At: calledAt, IsTimeKnown: 1, Kind: "received", UserID: writerID, Detail: code}); err != nil {
		return 0, err
	}
	for _, line := range strings.Split(r.Log, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			// The old log is free text: any time it gives is inside the line.
			if err := q.InsertEvent(ctx, gen.InsertEventParams{CallID: id, At: calledAt, Kind: "note", UserID: writerID, Detail: line}); err != nil {
				return 0, err
			}
		}
	}
	detail := "من ملف Excel"
	if r.LegacyID != "" {
		detail += " (رقم قديم " + r.LegacyID + ")"
	}
	return id, q.InsertAudit(ctx, gen.InsertAuditParams{At: now, UserID: actor.ID, CallID: &id, Action: "import", Detail: detail})
}
