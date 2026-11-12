package calls

import (
	"context"
	"strings"

	"tetra/internal/clock"
	"tetra/internal/db/gen"
	"tetra/internal/directory"
	"tetra/internal/shift"
)

// ImportRow is one legacy spreadsheet row, already parsed to text.
type ImportRow struct {
	LegacyID, Date, Time, Officer, Writer, Channel, CallerCode, Requested, CaseCode string
	Level, Location, Log, Notes, Status, MalikRef, ClosedDate, Shift              string
	DurationSec                                                                    *int64
}

// Import stores a legacy row inside an existing transaction. Officer / writer
// names that match a user are linked; others fall back to the importing admin.
func (s *Service) Import(ctx context.Context, q *gen.Queries, actor Actor, users map[string]int64, r ImportRow) (int64, error) {
	now := clock.TS(s.Now())
	officerID, writerID := actor.ID, actor.ID
	if id, ok := users[directory.CleanText(r.Officer)]; ok {
		officerID = id
	}
	if id, ok := users[directory.CleanText(r.Writer)]; ok {
		writerID = id
	} else if id, ok := users[directory.CleanText(r.Officer)]; ok && r.Writer == "" {
		writerID = id
	}
	caller := directory.CleanCode(r.CallerCode)
	var callerID, caseID, riskID, shiftID *int64
	if c, ok := s.dir.Contact(caller); ok {
		callerID = &c.ID
	}
	code := strings.TrimSpace(r.CaseCode)
	if cc, ok := s.dir.Code(code); ok {
		caseID = &cc.ID
		if l, ok := cc.Level(strings.TrimSpace(r.Level)); ok {
			riskID = &l.ID
		}
	}
	loc := strings.TrimSpace(r.Location)
	locID, ok := s.dir.LocationID(loc)
	if !ok {
		locID, _ = s.dir.LocationID(directory.Locations[0])
	}
	if sh := shift.FindClock(s.dir.Shifts(), r.Time); sh.ID != 0 {
		shiftID = &sh.ID
	}
	status := "open"
	if r.Status == StatusClosed {
		status = "closed"
	}
	var closedAt *string
	if status == "closed" && r.ClosedDate != "" {
		v := r.ClosedDate
		if len(v) == 10 {
			v += " 00:00:00"
		}
		closedAt = &v
	}
	id, err := q.CreateCall(ctx, gen.CreateCallParams{
		CalledAt: r.Date + " " + r.Time, OfficerUserID: officerID, WriterUserID: writerID,
		ChannelID: s.dir.ChannelID(strings.TrimSpace(r.Channel)), CallerContactID: callerID, CallerCode: caller,
		CaseCodeID: caseID, CaseCode: code, RiskLevelID: riskID, LocationID: locID, ShiftID: shiftID,
		Status: status, MalikRef: strings.TrimSpace(r.MalikRef), CallLog: r.Log, Notes: r.Notes,
		ClosedAt: closedAt, DurationSec: r.DurationSec, Source: "import", LegacyID: strings.TrimSpace(r.LegacyID),
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return 0, err
	}
	var codes []string
	for _, c := range strings.Split(r.Requested, "|") {
		if c = directory.CleanCode(c); c != "" {
			codes = append(codes, c)
		}
	}
	if err := s.writeParties(ctx, q, id, codes); err != nil {
		return 0, err
	}
	detail := "من ملف Excel"
	if r.LegacyID != "" {
		detail += " (رقم قديم " + r.LegacyID + ")"
	}
	return id, q.InsertAudit(ctx, gen.InsertAuditParams{At: now, UserID: actor.ID, CallID: &id, Action: "import", Detail: detail})
}
