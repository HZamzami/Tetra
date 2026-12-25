// Package views holds the templ components and the small view models they render.
package views

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/HZamzami/tetra/internal/auth"
	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/places"
	"github.com/HZamzami/tetra/internal/shift"
)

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
// Times (…At) are what the operator gave; "" = not known.
type StationState struct {
	Name       string      `json:"name"`
	Prepared   bool        `json:"prepared"`
	Arrived    bool        `json:"arrived"`
	PreparedAt string      `json:"preparedAt"`
	ArrivedAt  string      `json:"arrivedAt"`
	Source     string      `json:"source"`
	Units      []UnitState `json:"units"`
}

// UnitState is a call-sign of a station on the form (اسكان 20).
type UnitState struct {
	Code       string `json:"code"`
	Prepared   bool   `json:"prepared"`
	Arrived    bool   `json:"arrived"`
	PreparedAt string `json:"preparedAt"`
	ArrivedAt  string `json:"arrivedAt"`
}

func unitsOut(us []UnitState) []calls.Unit {
	out := make([]calls.Unit, 0, len(us))
	for _, u := range us {
		out = append(out, calls.Unit(u))
	}
	return out
}

func unitsIn(us []calls.Unit) []UnitState {
	out := make([]UnitState, 0, len(us))
	for _, u := range us {
		out = append(out, UnitState(u))
	}
	return out
}

type NoteEdit struct {
	ID     int64  `json:"id"`
	Text   string `json:"text"`
	Delete bool   `json:"delete,omitempty"`
}

// TimeEdit corrects when a saved log line happened.
type TimeEdit struct {
	ID int64  `json:"id"`
	At string `json:"at"`
}

type NewNote struct {
	At   string `json:"at"`
	Text string `json:"text"`
}

type CallState struct {
	ID          int64          `json:"id"`
	Type        string         `json:"type"`
	Date        string         `json:"date"`
	Time        string         `json:"time"`
	Manual      bool           `json:"manual"` // the operator typed the call time
	Live        bool           `json:"live"`   // the operator said the call is happening now
	OfficerID   int64          `json:"officerId"`
	Channel     string         `json:"channel"`
	CallerCode  string         `json:"callerCode"`
	Requested   []string       `json:"requested"`
	Responses   []string       `json:"responses"`
	ResponsesAt []string       `json:"responsesAt"`
	CaseCode    string         `json:"caseCode"`
	Level       string         `json:"level"`
	Location    string         `json:"location"`
	PlaceID     int64          `json:"placeId"`
	Place       *places.Entry  `json:"place"` // display only; filled by the handler
	Site        string         `json:"site"`
	Lat         *float64       `json:"lat"`
	Lng         *float64       `json:"lng"`
	Notes       string         `json:"notes"`
	Status      string         `json:"status"`
	StatusAt    string         `json:"statusAt"`
	MalikRef    string         `json:"malikRef"`
	Stations    []StationState `json:"stations"`
	StartedAt   int64          `json:"startedAt"`
	Outcome     string         `json:"outcome"`
	DuplicateOf int64          `json:"duplicateOf"`
	Agencies    []string       `json:"agencies"`
	Events      []calls.Event  `json:"events"`
	NewNotes    []NewNote      `json:"newNotes"`
	NoteEdits   []NoteEdit     `json:"noteEdits"`
	TimeEdits   []TimeEdit     `json:"timeEdits"`

	// Saved is what the database already holds ("party|code" → response,
	// "prepared|station|unit" → "1", "status"), so the form can show what a save
	// will add. Set by StateFromFull only.
	Saved map[string]string `json:"saved"`
}

func StateFromFull(f calls.Full) CallState {
	s := CallState{
		ID: f.ID, Type: f.Type, Date: f.CallDate, Time: f.CallTime, Manual: true, OfficerID: f.OfficerUserID,
		Channel: f.Channel, CallerCode: f.CallerCode, CaseCode: f.CaseCode, Level: f.Level, Location: f.Location,
		Site: f.Site, Lat: f.Lat, Lng: f.Lng, Notes: f.Notes, Status: f.Status, MalikRef: f.MalikRef,
		Stations: []StationState{}, Requested: []string{}, Responses: []string{}, Events: f.Events,
		NewNotes: []NewNote{}, NoteEdits: []NoteEdit{}, Outcome: f.Outcome, Agencies: f.Agencies,
		Saved: map[string]string{"status": f.Status},
	}
	if f.PlaceID != nil {
		s.PlaceID = *f.PlaceID
	}
	if f.DuplicateOf != nil {
		s.DuplicateOf = *f.DuplicateOf
	}
	if s.Agencies == nil {
		s.Agencies = []string{}
	}
	if s.Events == nil {
		s.Events = []calls.Event{}
	}
	for _, p := range f.Parties {
		s.Requested = append(s.Requested, p.Code)
		s.Responses = append(s.Responses, p.Response)
		s.Saved["party|"+p.Code] = p.Response
	}
	mark := func(key string, prepared, arrived bool) {
		if prepared {
			s.Saved["prepared|"+key] = "1"
		}
		if arrived {
			s.Saved["arrived|"+key] = "1"
		}
	}
	for _, st := range f.Stations {
		x := StationState{Name: st.Name, Prepared: st.Prepared, Arrived: st.Arrived, Source: st.Source, Units: []UnitState{}}
		mark(st.Name+"|", st.Prepared, st.Arrived)
		for _, u := range st.Units {
			x.Units = append(x.Units, UnitState{Code: u.Code, Prepared: u.Prepared, Arrived: u.Arrived})
			mark(st.Name+"|"+u.Code, u.Prepared, u.Arrived)
		}
		s.Stations = append(s.Stations, x)
	}
	return s
}

// StateFromInput rebuilds the form after a validation error (events re-added by caller).
func StateFromInput(in calls.Input) CallState {
	s := CallState{
		ID: in.ID, Type: in.Type, Date: in.Date, Time: in.Time, OfficerID: in.OfficerID, Channel: in.Channel,
		CallerCode: in.CallerCode, Requested: in.Requested, Responses: in.Responses, ResponsesAt: in.ResponsesAt, CaseCode: in.CaseCode, Level: in.Level,
		Location: in.Location, Site: in.Site, Lat: in.Lat, Lng: in.Lng, Notes: in.Notes, Status: in.Status, StatusAt: in.StatusAt, MalikRef: in.MalikRef,
		StartedAt: in.StartedAt, Stations: []StationState{}, Events: []calls.Event{}, NewNotes: []NewNote{}, NoteEdits: []NoteEdit{},
		PlaceID: in.PlaceID, Outcome: in.Outcome, DuplicateOf: in.DuplicateOf, Agencies: append([]string{}, in.Agencies...),
	}
	if s.Requested == nil {
		s.Requested, s.Responses = []string{}, []string{}
	}
	for _, n := range in.NewNotes {
		s.NewNotes = append(s.NewNotes, NewNote{At: n.At, Text: n.Text})
	}
	for _, n := range in.NoteEdits {
		s.NoteEdits = append(s.NoteEdits, NoteEdit{ID: n.ID, Text: n.Text, Delete: n.Delete})
	}
	for _, e := range in.TimeEdits {
		s.TimeEdits = append(s.TimeEdits, TimeEdit(e))
	}
	for _, st := range in.Stations {
		s.Stations = append(s.Stations, StationState{Name: st.Name, Prepared: st.Prepared, Arrived: st.Arrived,
			PreparedAt: st.PreparedAt, ArrivedAt: st.ArrivedAt, Source: st.Source, Units: unitsIn(st.Units)})
	}
	return s
}

// ToInput converts the posted state into the service input.
func (s CallState) ToInput() calls.Input {
	in := calls.Input{
		ID: s.ID, Type: s.Type, Date: s.Date, Time: s.Time, OfficerID: s.OfficerID, Channel: s.Channel, CallerCode: s.CallerCode,
		Requested: s.Requested, Responses: s.Responses, ResponsesAt: s.ResponsesAt, CaseCode: s.CaseCode, Level: s.Level, Location: s.Location,
		Site: s.Site, Lat: s.Lat, Lng: s.Lng, Notes: s.Notes, Status: s.Status, StatusAt: s.StatusAt, MalikRef: s.MalikRef, StartedAt: s.StartedAt,
		PlaceID: s.PlaceID, Outcome: s.Outcome, DuplicateOf: s.DuplicateOf, Agencies: s.Agencies,
		TimeGuessed: !s.Manual && !s.Live,
	}
	for _, x := range s.Stations {
		in.Stations = append(in.Stations, calls.Station{Name: x.Name, Prepared: x.Prepared, Arrived: x.Arrived,
			PreparedAt: x.PreparedAt, ArrivedAt: x.ArrivedAt, Source: x.Source, Units: unitsOut(x.Units)})
	}
	for _, n := range s.NewNotes {
		in.NewNotes = append(in.NewNotes, calls.NoteInput{At: n.At, Text: n.Text})
	}
	for _, n := range s.NoteEdits {
		in.NoteEdits = append(in.NoteEdits, calls.NoteEdit{ID: n.ID, Text: n.Text, Delete: n.Delete})
	}
	for _, e := range s.TimeEdits {
		in.TimeEdits = append(in.TimeEdits, calls.TimeEdit(e))
	}
	return in
}

// NewState is a blank call for the given officer at time now.
func NewState(now time.Time, officerID int64) CallState {
	c, d := calls.Clock(now)
	return CallState{
		Type: directory.TypeIncident, Date: d, Time: c, OfficerID: officerID, Location: directory.Locations[0],
		Status: calls.StatusOpen, Requested: []string{}, Responses: []string{}, Stations: []StationState{}, StartedAt: now.Unix(),
		Events: []calls.Event{}, NewNotes: []NewNote{}, NoteEdits: []NoteEdit{}, Agencies: []string{},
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
	UserID   int64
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
	T   string              `json:"t"`   // call type code
	Cat string              `json:"cat"` // category
	K   string              `json:"k,omitempty"`
	R   []string            `json:"r"`
	Num bool                `json:"num"`
	St  map[string][]string `json:"st,omitempty"`
	Txt string              `json:"txt,omitempty"`
}

type dirOutcome struct {
	C string `json:"c"`
	N string `json:"n"`
}

type dirShift struct {
	N string `json:"n"`
	S int    `json:"s"`
}

type dirType struct {
	C   string `json:"c"`
	N   string `json:"n"`
	Def string `json:"def"` // default status label
}

func DirJSON(dir *directory.Directory) string {
	var out struct {
		Contacts []dirContact      `json:"contacts"`
		Codes    []dirCode         `json:"codes"`
		Types    []dirType         `json:"types"`
		Shifts   []dirShift        `json:"shifts"`
		Assess   string            `json:"assess"`
		Stations map[string]string `json:"homeStation"` // call-sign → station
		Agencies []string          `json:"agencies"`    // external agencies (call_agencies)
		Outcomes []dirOutcome      `json:"outcomes"`
	}
	out.Stations = map[string]string{}
	for _, c := range dir.Contacts() {
		out.Contacts = append(out.Contacts, dirContact{C: c.Code, N: c.Name, D: c.Department, P: c.Phone, K: PlateClass(c.Department)})
		if c.Station != "" {
			out.Stations[c.Code] = c.Station
		}
	}
	for _, c := range dir.Codes() {
		dc := dirCode{C: c.Code, D: c.Description, T: c.Type, Cat: c.Category, K: c.Key, R: c.Risks(), Num: c.NumericRisk(), Txt: c.DefaultText}
		if c.Type == directory.TypeIncident {
			dc.St = map[string][]string{}
			for _, l := range directory.Locations {
				dc.St[l] = c.Stations(l)
			}
		}
		out.Codes = append(out.Codes, dc)
	}
	for _, t := range dir.CallTypes() {
		def := calls.StatusOpen
		if t.DefaultStatus == "closed" {
			def = calls.StatusClosed
		}
		out.Types = append(out.Types, dirType{C: t.Code, N: t.Name, Def: def})
	}
	out.Shifts = dirShifts(dir)
	out.Assess = calls.LevelAssessing
	for _, a := range dir.Agencies() {
		out.Agencies = append(out.Agencies, a.Code)
	}
	out.Outcomes = dirOutcomes()
	b, _ := json.Marshal(out)
	return string(b)
}

// MapDirJSON is the little the wall screen needs of the directory, and the boxes it can show.
func MapDirJSON(dir *directory.Directory, chart *places.Chart) string {
	out := struct {
		Contacts []dirContact    `json:"contacts"`
		Codes    []dirCode       `json:"codes"`
		Shifts   []dirShift      `json:"shifts"`
		Outcomes []dirOutcome    `json:"outcomes"`
		Regions  []places.Region `json:"regions"`
	}{Contacts: []dirContact{}, Codes: []dirCode{}, Shifts: dirShifts(dir), Outcomes: dirOutcomes(), Regions: chart.Regions}
	return JSON(out)
}

func dirShifts(dir *directory.Directory) (out []dirShift) {
	for _, s := range dir.Shifts() {
		out = append(out, dirShift{N: s.Name, S: s.Start})
	}
	return out
}

func dirOutcomes() (out []dirOutcome) {
	for _, o := range calls.Outcomes {
		out = append(out, dirOutcome{C: o.Code, N: o.Label})
	}
	return out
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

var StatusOpen, StatusInProgress, StatusClosed = calls.StatusOpen, calls.StatusInProgress, calls.StatusClosed
var Statuses = calls.Statuses
var Locations = directory.Locations
