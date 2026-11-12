// Package views holds the templ components and the small view models they render.
package views

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"tetra/internal/auth"
	"tetra/internal/calls"
	"tetra/internal/db/gen"
	"tetra/internal/directory"
	"tetra/internal/shift"
)

// Officers lists active users for the acting-for control; set by the server.
var Officers = func(ctx context.Context) []gen.User { return nil }

// AssetVersion is appended to static URLs for cache busting (set at startup).
var AssetVersion = "dev"

func Asset(path string) string { return "/static/" + path + "?v=" + AssetVersion }

// PlateClass picks one of eight sign colours from the department, so the same
// department always reads the same colour across the screen.
func PlateClass(dept string) string {
	if dept == "" {
		return "plate-3"
	}
	h := fnv.New32a()
	h.Write([]byte(directory.CleanText(dept)))
	return [...]string{"plate-0", "plate-1", "plate-2", "plate-3", "plate-4", "plate-5", "plate-6", "plate-7"}[h.Sum32()%8]
}

// RiskTone maps a risk level to a tone utility.
func RiskTone(level string) string {
	switch {
	case strings.HasPrefix(level, "10"), level == "كلي", strings.Contains(level, "غير طبيعية"), strings.Contains(level, "عاجل"):
		return "tone-alarm"
	case strings.HasPrefix(level, "5"), level == "جزئي", strings.Contains(level, "هام"):
		return "tone-warn"
	case strings.HasPrefix(level, "1 "), level == "1", strings.Contains(level, "طبيعية"), level == "تعميم":
		return "tone-ok"
	}
	return "tone-ink"
}

func RiskDot(level string) string {
	switch RiskTone(level) {
	case "tone-alarm":
		return "bg-alarm"
	case "tone-warn":
		return "bg-warn"
	case "tone-ok":
		return "bg-ok"
	}
	return "bg-line-strong"
}

func LocationTone(loc string) string {
	switch loc {
	case "مزدلفة":
		return "tone-muzdalifa"
	case "عرفات":
		return "tone-arafat"
	}
	return "tone-mina"
}

func LocationBg(loc string) string {
	switch loc {
	case "مزدلفة":
		return "bg-muzdalifa"
	case "عرفات":
		return "bg-arafat"
	}
	return "bg-mina"
}

func LocationBorder(loc string) string {
	switch loc {
	case "مزدلفة":
		return "border-s-muzdalifa"
	case "عرفات":
		return "border-s-arafat"
	}
	return "border-s-mina"
}

// StationState / CallState are the shapes the Alpine call form works with.
type StationState struct {
	Name     string `json:"name"`
	Prepared bool   `json:"prepared"`
	Arrived  bool   `json:"arrived"`
	Source   string `json:"source"`
}

type CallState struct {
	ID         int64          `json:"id"`
	Date       string         `json:"date"`
	Time       string         `json:"time"`
	Manual     bool           `json:"manual"`
	OfficerID  int64          `json:"officerId"`
	Channel    string         `json:"channel"`
	CallerCode string         `json:"callerCode"`
	Requested  []string       `json:"requested"`
	CaseCode   string         `json:"caseCode"`
	Level      string         `json:"level"`
	Location   string         `json:"location"`
	Log        string         `json:"log"`
	Notes      string         `json:"notes"`
	Status     string         `json:"status"`
	MalikRef   string         `json:"malikRef"`
	Stations   []StationState `json:"stations"`
	StartedAt  int64          `json:"startedAt"`
}

func StateFromFull(f calls.Full) CallState {
	s := CallState{
		ID: f.ID, Date: f.CallDate, Time: f.CallTime, Manual: true, OfficerID: f.OfficerUserID,
		Channel: f.Channel, CallerCode: f.CallerCode, Requested: f.Parties, CaseCode: f.CaseCode,
		Level: f.Level, Location: f.Location, Log: f.CallLog, Notes: f.Notes, Status: f.Status,
		MalikRef: f.MalikRef, Stations: []StationState{},
	}
	if len(s.Requested) == 0 && f.RequestedCode != "" {
		s.Requested = []string{f.RequestedCode}
	}
	for _, st := range f.Stations {
		s.Stations = append(s.Stations, StationState{Name: st.Name, Prepared: st.PreparedAt != nil, Arrived: st.ArrivedAt != nil, Source: st.Source})
	}
	return s
}

func StateFromInput(in calls.Input) CallState {
	s := CallState{
		ID: in.ID, Date: in.Date, Time: in.Time, Manual: true, OfficerID: in.OfficerID, Channel: in.Channel,
		CallerCode: in.CallerCode, Requested: in.Requested, CaseCode: in.CaseCode, Level: in.Level,
		Location: in.Location, Log: in.Log, Notes: in.Notes, Status: in.Status, MalikRef: in.MalikRef,
		StartedAt: in.StartedAt, Stations: []StationState{},
	}
	for _, st := range in.Stations {
		s.Stations = append(s.Stations, StationState{Name: st.Name, Prepared: st.Prepared, Arrived: st.Arrived, Source: st.Source})
	}
	return s
}

// NewState is a blank call for the given officer at time now.
func NewState(now time.Time, officerID int64) CallState {
	c, d := calls.Clock(now)
	return CallState{
		Date: d, Time: c, OfficerID: officerID, Location: directory.Locations[0],
		Status: calls.StatusOpen, Requested: []string{}, Stations: []StationState{}, StartedAt: now.Unix(),
	}
}

// FormVM is everything the call form partial needs.
type FormVM struct {
	State    CallState
	Errors   map[string]string
	Officers []gen.User
	Channels []string
	Call     *calls.Full // nil for a new call
	Audit    []gen.ListAuditRow
	CanEdit  bool
	CanDel   bool
}

func (f FormVM) IsNew() bool { return f.State.ID == 0 }

func (f FormVM) Err(field string) string { return f.Errors[field] }

func (f FormVM) Invalid(field string) string {
	if f.Errors[field] != "" {
		return "true"
	}
	return "false"
}

// ConsoleVM is the main operator screen.
type ConsoleVM struct {
	Session  auth.Session
	Form     FormVM
	DirJSON  string
	Officers []gen.User
	Shifts   []shift.Shift
}

// DirData is shipped to the browser once per page load for instant lookups.
type dirContact struct {
	C string `json:"c"`
	N string `json:"n"`
	D string `json:"d"`
	P string `json:"p"`
	K string `json:"k"` // plate class
}

type dirCode struct {
	C   string              `json:"c"`
	D   string              `json:"d"`
	T   string              `json:"t"`
	R   []string            `json:"r"`
	Num bool                `json:"num"`
	St  map[string][]string `json:"st"`
	Log string              `json:"log,omitempty"`
}

type dirShift struct {
	N string `json:"n"`
	S int    `json:"s"`
}

func DirJSON(dir *directory.Directory) string {
	var out struct {
		Contacts []dirContact   `json:"contacts"`
		Codes    []dirCode      `json:"codes"`
		Quick    []calls.Quick  `json:"quick"`
		Shifts   []dirShift     `json:"shifts"`
		Assess   string         `json:"assess"`
	}
	for _, c := range dir.Contacts() {
		out.Contacts = append(out.Contacts, dirContact{C: c.Code, N: c.Name, D: c.Department, P: c.Phone, K: PlateClass(c.Department)})
	}
	for _, c := range dir.Codes() {
		st := map[string][]string{}
		for _, l := range directory.Locations {
			st[l] = c.Stations(l)
		}
		out.Codes = append(out.Codes, dirCode{C: c.Code, D: c.Description, T: c.Type, R: c.Risks(), Num: c.NumericRisk(), St: st, Log: c.DefaultLog})
	}
	for _, s := range dir.Shifts() {
		out.Shifts = append(out.Shifts, dirShift{N: s.Name, S: s.Start})
	}
	out.Quick = calls.QuickPhrases
	out.Assess = calls.LevelAssessing
	b, _ := json.Marshal(out)
	return string(b)
}

func JSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func Itoa(n int64) string { return fmt.Sprint(n) }

func CallURL(id int64, suffix string) string { return fmt.Sprintf("/calls/%d%s", id, suffix) }

// ShortTS trims a stored timestamp to minutes.
func ShortTS(ts string) string {
	if len(ts) >= 16 {
		return ts[:16]
	}
	return ts
}

// FirstParty returns the main requested code from "A | B".
func FirstParty(req string) (string, int) {
	parts := strings.Split(req, " | ")
	return strings.TrimSpace(parts[0]), len(parts) - 1
}

func Plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

var StatusOpen, StatusClosed = calls.StatusOpen, calls.StatusClosed
var Locations = directory.Locations
