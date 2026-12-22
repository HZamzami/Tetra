package calls

import (
	"strings"

	"github.com/HZamzami/tetra/internal/db/gen"
)

// Call is the flattened read model used by the UI and the Excel export.
type Call struct {
	ID             int64
	CalledAt       string
	CallDate       string
	CallTime       string
	Type           string // call type code
	TypeName       string
	OfficerUserID  int64
	OfficerName    string
	WriterUserID   int64
	WriterName     string
	Channel        string
	CallerCode     string
	CallerName     string
	CallerDept     string
	RequestedCode  string // "A | B"
	RequestedName  string
	RequestedDept  string
	CaseCode       string
	CodeKey        string
	CaseDesc       string
	Category       string
	InitialCode    string
	Level          string
	RiskSeverity   *int64
	Location       string
	Site           string
	PlaceID        *int64
	PlaceCode      string
	PlaceLabel     string // شاخص 17/404
	PlaceZone      string
	PlaceBlock     string
	Outcome        string // outcome code
	DuplicateOf    *int64
	Lat, Lng       *float64
	Shift          string
	Status         string // Arabic label
	MalikRef       string
	Notes          string
	AcknowledgedAt *string
	InProgressAt   *string
	ClosedAt       *string
	DurationSec    *int64
	CreatedAt      string
	UpdatedAt      string
	NoResponse     int
	Log            string // rendered events (export only)
}

// StationState is a responding station. PreparedAt / ArrivedAt are nil when it
// did not happen, or when it did (Prepared / Arrived) but the time is unknown.
type StationState struct {
	StationID  int64
	Name       string
	Source     string
	Prepared   bool
	Arrived    bool
	PreparedAt *string
	ArrivedAt  *string
	Units      []UnitState
}

// UnitState is one call-sign of a station on a call.
type UnitState struct {
	Code       string
	Prepared   bool
	Arrived    bool
	PreparedAt *string
	ArrivedAt  *string
}

type Party struct {
	Code, Name, Dept, Response string
	RespondedAt                *string
}

// Full is a call with parties, stations and events, for editing / printing.
type Full struct {
	Call
	Parties  []Party
	Stations []StationState
	Agencies []string
	Events   []Event
}

func (f Full) PartyCodes() []string {
	out := make([]string, len(f.Parties))
	for i, p := range f.Parties {
		out[i] = p.Code
	}
	return out
}

func StatusLabel(code string) string {
	switch code {
	case "closed":
		return StatusClosed
	case "in_progress":
		return StatusInProgress
	}
	return StatusOpen
}

func statusCode(label string) string {
	switch label {
	case StatusClosed:
		return "closed"
	case StatusInProgress:
		return "in_progress"
	}
	return "open"
}

func fromRow(r gen.GetCallViewRow) Call {
	c := Call{
		ID: r.ID, CalledAt: r.CalledAt, Type: r.CallTypeCode, TypeName: r.CallType,
		OfficerUserID: r.OfficerUserID, OfficerName: r.OfficerName, WriterUserID: r.WriterUserID, WriterName: r.WriterName,
		Channel: r.Channel, CallerCode: r.CallerCode, CallerName: r.CallerName, CallerDept: r.CallerDept,
		CaseCode: r.Code, CodeKey: r.CodeKey, CaseDesc: r.CodeDesc, Category: r.Category, InitialCode: r.InitialCode,
		Level: r.RiskLabel, RiskSeverity: r.RiskSeverity, Location: r.Location, Site: r.Site, Lat: r.Latitude, Lng: r.Longitude,
		Shift: r.Shift, Status: StatusLabel(r.Status), MalikRef: r.MalikRef, Notes: r.Notes,
		AcknowledgedAt: r.AcknowledgedAt, InProgressAt: r.InProgressAt, ClosedAt: r.ClosedAt, DurationSec: r.DurationSec,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		PlaceID: r.PlaceID, PlaceCode: r.PlaceCode, PlaceLabel: r.PlaceLabel, PlaceZone: r.PlaceZone, PlaceBlock: r.PlaceBlock,
		Outcome: r.Outcome, DuplicateOf: r.DuplicateOfCallID,
	}
	if len(r.CalledAt) >= 19 {
		c.CallDate, c.CallTime = r.CalledAt[:10], r.CalledAt[11:19]
	}
	return c
}

func (c *Call) setParties(ps []Party) {
	var codes, names, depts []string
	c.NoResponse = 0
	for _, p := range ps {
		codes = append(codes, p.Code)
		if p.Name != "" {
			names = append(names, p.Name)
		}
		if p.Dept != "" && !contains(depts, p.Dept) {
			depts = append(depts, p.Dept)
		}
		if p.Response == "no_response" {
			c.NoResponse++
		}
	}
	c.RequestedCode = strings.Join(codes, " | ")
	c.RequestedName = strings.Join(names, " | ")
	c.RequestedDept = strings.Join(depts, " | ")
}

func eventsFrom(rows []gen.ListEventsForCallsRow) map[int64][]Event {
	out := map[int64][]Event{}
	for _, e := range rows {
		out[e.CallID] = append(out[e.CallID], Event{
			ID: e.ID, At: e.At, TimeKnown: e.IsTimeKnown == 1, Kind: e.Kind, UserID: e.UserID, UserName: e.UserName, ContactCode: e.ContactCode,
			Station: e.Station, Detail: e.Detail, Text: EventText(e.Kind, e.ContactCode, e.Station, e.Detail),
		})
	}
	return out
}

func partiesFrom(rows []gen.ListPartiesForCallsRow) map[int64][]Party {
	out := map[int64][]Party{}
	for _, p := range rows {
		out[p.CallID] = append(out[p.CallID], Party{Code: p.ContactCode, Name: p.ContactName, Dept: p.Department, Response: p.Response, RespondedAt: p.RespondedAt})
	}
	return out
}
