package calls

import (
	"strings"

	"tetra/internal/db/gen"
)

// Call is the flattened read model used by the UI and the Excel export.
type Call struct {
	ID            int64
	CalledAt      string // YYYY-MM-DD HH:MM:SS
	CallDate      string
	CallTime      string
	OfficerUserID int64
	OfficerName   string
	WriterUserID  int64
	WriterName    string
	Channel       string
	CallerCode    string
	CallerName    string
	CallerDept    string
	RequestedCode string // "A | B" for display/export; rows live in call_parties
	RequestedName string
	RequestedDept string
	CaseCode      string
	CaseDesc      string
	CaseType      string
	Level         string
	RiskSeverity  *int64
	Location      string
	Shift         string
	Status        string // Arabic label (مفتوح / مغلق)
	MalikRef      string
	CallLog       string
	Notes         string
	ClosedAt      *string
	DurationSec   *int64
	CreatedAt     string
	UpdatedAt     string
}

type StationState struct {
	StationID  int64
	Name       string
	Source     string
	PreparedAt *string
	ArrivedAt  *string
}

// Full is a call with its parties and stations, for editing / printing.
type Full struct {
	Call
	Parties  []string
	Stations []StationState
}

// Party is one requested party with resolved directory info.
type Party struct {
	Code, Name, Dept string
}

// StatusLabel / statusCode map between the stored enum and the Arabic label.
func StatusLabel(code string) string {
	if code == "closed" {
		return StatusClosed
	}
	return StatusOpen
}

func statusCode(label string) string {
	if label == StatusClosed {
		return "closed"
	}
	return "open"
}

func fromRow(r gen.GetCallViewRow) Call {
	c := Call{
		ID: r.ID, CalledAt: r.CalledAt, OfficerUserID: r.OfficerUserID, OfficerName: r.OfficerName,
		WriterUserID: r.WriterUserID, WriterName: r.WriterName, Channel: r.Channel,
		CallerCode: r.CallerCode, CallerName: r.CallerName, CallerDept: r.CallerDept,
		CaseCode: r.CaseCode, CaseDesc: r.CaseDesc, CaseType: r.CaseType, Level: r.RiskLabel, RiskSeverity: r.RiskSeverity,
		Location: r.Location, Shift: r.Shift, Status: StatusLabel(r.Status), MalikRef: r.MalikRef,
		CallLog: r.CallLog, Notes: r.Notes, ClosedAt: r.ClosedAt, DurationSec: r.DurationSec,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if len(r.CalledAt) >= 19 {
		c.CallDate, c.CallTime = r.CalledAt[:10], r.CalledAt[11:19]
	}
	return c
}

func (c *Call) setParties(ps []Party) {
	var codes, names, depts []string
	for _, p := range ps {
		codes = append(codes, p.Code)
		if p.Name != "" {
			names = append(names, p.Name)
		}
		if p.Dept != "" && !contains(depts, p.Dept) {
			depts = append(depts, p.Dept)
		}
	}
	c.RequestedCode = strings.Join(codes, " | ")
	c.RequestedName = strings.Join(names, " | ")
	c.RequestedDept = strings.Join(depts, " | ")
}
