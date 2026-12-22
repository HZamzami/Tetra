// Package directory caches reference data (contacts, case codes, locations,
// stations, channels, shifts, risk levels) in memory and resolves the text the
// operators work with to database ids. The cache is reloaded after admin edits.
package directory

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/shift"
)

// Locations (المشاعر) in display order; codes are the stable keys stored in the DB.
// Locations are the three Mashaer on the form's toggle (Alt+1/2/3); AllLocations adds
// حمى المشاعر (Maximo site EXTERNAL), reached by picking one of its places.
var Locations = []string{"منى", "مزدلفة", "عرفات"}

const LocationExternal = "حمى المشاعر"

var AllLocations = append(append([]string(nil), Locations...), LocationExternal)

var LocationCodes = map[string]string{"منى": "mina", "مزدلفة": "muzdalifa", "عرفات": "arafat", LocationExternal: "external"}

const (
	NotApplicable  = "لا ينطبق"
	LevelAssessing = "جاري التقييم"
)

// Call types (stable codes stored in call_types.code).
const (
	TypeIncident   = "incident"
	TypeUnitStatus = "unit_status"
	TypeRadioCheck = "radio_check"
	TypePatch      = "patch"
	TypeRequest    = "request"
	TypeBroadcast  = "broadcast"
	TypeViolation  = "violation"
)

type CallType struct {
	ID            int64
	Code          string
	Name          string
	DefaultStatus string // open | closed
}

// CallTypeDefs is the seeded set in display / F-key order.
var CallTypeDefs = []CallType{
	{Code: TypeIncident, Name: "بلاغ", DefaultStatus: "open"},
	{Code: TypeUnitStatus, Name: "حالة وحدة", DefaultStatus: "closed"},
	{Code: TypeRadioCheck, Name: "تجربة جهاز", DefaultStatus: "closed"},
	{Code: TypePatch, Name: "توصيل", DefaultStatus: "closed"},
	{Code: TypeRequest, Name: "طلب", DefaultStatus: "open"},
	{Code: TypeBroadcast, Name: "تعميم", DefaultStatus: "closed"},
	{Code: TypeViolation, Name: "محضر", DefaultStatus: "closed"},
}

type Contact struct {
	ID           int64
	Code         string
	Name         string
	Department   string
	DepartmentID *int64
	StationID    *int64
	Station      string
	OrgType      string
	Organization string
	Phone        string
	PhoneIssue   string
	Active       bool
	Sort         int64
}

type Level struct {
	ID       int64
	Label    string
	Severity *int64
}

type CaseCode struct {
	ID          int64
	Code        string
	Key         string // stable system meaning ('available', 'clear'…)
	Description string
	Type        string // call type code
	TypeID      int64
	Category    string
	CategoryID  *int64
	DefaultText string
	Active      bool
	Sort        int64
	Levels      []Level
	stations    map[string][]string // location name → station names
}

// Risks returns the selectable level labels; nil when not applicable.
func (c CaseCode) Risks() []string {
	out := make([]string, 0, len(c.Levels))
	for _, l := range c.Levels {
		out = append(out, l.Label)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// NumericRisk: numeric scales (1/5/10) also offer "جاري التقييم".
func (c CaseCode) NumericRisk() bool {
	if len(c.Levels) == 0 {
		return false
	}
	ch := c.Levels[0].Label[0]
	return ch >= '0' && ch <= '9'
}

func (c CaseCode) Level(label string) (Level, bool) {
	for _, l := range c.Levels {
		if l.Label == label {
			return l, true
		}
	}
	return Level{}, false
}

func (c CaseCode) Stations(loc string) []string { return c.stations[loc] }

// RiskText / StationsText render the editable admin form values.
func (c CaseCode) RiskText() string {
	if len(c.Levels) == 0 {
		return NotApplicable
	}
	return strings.Join(c.Risks(), ", ")
}

func (c CaseCode) StationsText(loc string) string { return strings.Join(c.stations[loc], "/") }

// SplitList splits "a, b, c" (risk) or "a/b/c" (stations) and drops "لا ينطبق".
func SplitList(raw, sep string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == NotApplicable {
		return nil
	}
	var out []string
	for _, s := range strings.Split(raw, sep) {
		if s = CleanText(s); s != "" && s != NotApplicable {
			out = append(out, s)
		}
	}
	return out
}

// SplitStations is kept for callers that parse the legacy "/" format.
func SplitStations(raw string) []string { return SplitList(raw, "/") }

// Severity maps a level label to a 0–10 number for analysis (nil = not assessed).
func Severity(label string) *int64 {
	label = CleanText(label)
	if f := strings.Fields(label); len(f) > 0 {
		if n, err := strconv.ParseInt(f[0], 10, 64); err == nil && n >= 0 && n <= 10 {
			return &n
		}
	}
	v := func(n int64) *int64 { return &n }
	switch label {
	case "كلي", "عاجل وهام":
		return v(10)
	case "جزئي", "تعميم هام":
		return v(5)
	case "تعميم":
		return v(1)
	}
	return nil
}

type Location struct {
	ID   int64
	Code string
	Name string
}

type Directory struct {
	db *db.DB

	mu        sync.RWMutex
	contacts  []Contact
	byCode    map[string]Contact
	byFold    map[string]Contact
	codes     []CaseCode
	codeByKey map[string]CaseCode
	locations []Location
	locByName map[string]int64
	stations  map[string]int64
	channels  []gen.Channel
	shifts    []shift.Shift
	assessID  int64
	types     []CallType
}

func New(d *db.DB) *Directory { return &Directory{db: d} }

func (d *Directory) Reload(ctx context.Context) error {
	q := d.db.Q
	cs, err := q.ListContacts(ctx)
	if err != nil {
		return err
	}
	ccs, err := q.ListCodes(ctx)
	if err != nil {
		return err
	}
	lv, err := q.ListAllCodeRiskLevels(ctx)
	if err != nil {
		return err
	}
	sts, err := q.ListAllCodeStations(ctx)
	if err != nil {
		return err
	}
	locs, err := q.ListLocations(ctx)
	if err != nil {
		return err
	}
	stl, err := q.ListStations(ctx)
	if err != nil {
		return err
	}
	chs, err := q.ListChannels(ctx)
	if err != nil {
		return err
	}
	shs, err := q.ListShifts(ctx)
	if err != nil {
		return err
	}
	rls, err := q.ListRiskLevels(ctx)
	if err != nil {
		return err
	}
	cts, err := q.ListCallTypes(ctx)
	if err != nil {
		return err
	}

	contacts := make([]Contact, len(cs))
	byCode := make(map[string]Contact, len(cs))
	byFold := make(map[string]Contact, len(cs))
	for i, c := range cs {
		contacts[i] = Contact{ID: c.ID, Code: c.Code, Name: c.Name, Department: c.Department, DepartmentID: c.DepartmentID,
			StationID: c.StationID, Station: c.Station, OrgType: c.OrgType, Organization: c.Organization,
			Phone: c.Phone, PhoneIssue: c.PhoneIssue, Active: c.IsActive == 1, Sort: c.Sort}
		if c.IsActive == 1 {
			byCode[c.Code] = contacts[i]
			if _, dup := byFold[Fold(c.Code)]; !dup {
				byFold[Fold(c.Code)] = contacts[i]
			}
		}
	}
	locName := map[int64]string{}
	locations := make([]Location, len(locs))
	locByName := map[string]int64{}
	for i, l := range locs {
		locations[i] = Location{ID: l.ID, Code: l.Code, Name: l.NameAr}
		locName[l.ID] = l.NameAr
		locByName[l.NameAr] = l.ID
	}
	levels := map[int64][]Level{}
	for _, l := range lv {
		levels[l.CodeID] = append(levels[l.CodeID], Level{ID: l.RiskLevelID, Label: l.LabelAr, Severity: l.Severity})
	}
	stByCode := map[int64]map[string][]string{}
	for _, s := range sts {
		m := stByCode[s.CodeID]
		if m == nil {
			m = map[string][]string{}
			stByCode[s.CodeID] = m
		}
		loc := locName[s.LocationID]
		m[loc] = append(m[loc], s.Station)
	}
	codes := make([]CaseCode, len(ccs))
	byKey := map[string]CaseCode{}
	for i, c := range ccs {
		codes[i] = CaseCode{ID: c.ID, Code: c.Code, Key: c.Key, Description: c.Description, Type: c.CallType, TypeID: c.CallTypeID,
			Category: c.Category, CategoryID: c.CategoryID, DefaultText: c.DefaultText, Active: c.IsActive == 1, Sort: c.Sort,
			Levels: levels[c.ID], stations: stByCode[c.ID]}
		if c.IsActive == 1 {
			byKey[c.Code] = codes[i]
		}
	}
	stations := map[string]int64{}
	for _, s := range stl {
		stations[s.NameAr] = s.ID
	}
	sh := make([]shift.Shift, len(shs))
	for i, s := range shs {
		sh[i] = shift.Shift{ID: s.ID, Name: s.NameAr, Start: int(s.StartMinute)}
	}
	var assess int64
	for _, r := range rls {
		if r.LabelAr == LevelAssessing {
			assess = r.ID
		}
	}
	types := make([]CallType, len(cts))
	for i, t := range cts {
		types[i] = CallType{ID: t.ID, Code: t.Code, Name: t.NameAr, DefaultStatus: t.DefaultStatus}
	}

	d.mu.Lock()
	d.contacts, d.byCode, d.byFold, d.codes, d.codeByKey = contacts, byCode, byFold, codes, byKey
	d.locations, d.locByName, d.stations, d.channels, d.shifts, d.assessID, d.types = locations, locByName, stations, chs, sh, assess, types
	d.mu.Unlock()
	return nil
}

func (d *Directory) CallTypes() []CallType {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]CallType(nil), d.types...)
}

func (d *Directory) CallType(code string) (CallType, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, t := range d.types {
		if t.Code == code {
			return t, true
		}
	}
	return CallType{}, false
}

// CodeByKey finds an active code of a call type by its system key.
func (d *Directory) CodeByKey(typeCode, key string) (CaseCode, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, c := range d.codes {
		if c.Active && c.Type == typeCode && c.Key == key {
			return c, true
		}
	}
	return CaseCode{}, false
}

// Contact resolves a call-sign as typed: exact first, then ignoring alef / hamza /
// ta marbuta spelling ("امن 2" finds "أمن 2").
func (d *Directory) Contact(code string) (Contact, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if c, ok := d.byCode[CleanCode(code)]; ok {
		return c, true
	}
	c, ok := d.byFold[Fold(code)]
	return c, ok
}

// StationUnits returns the active call-signs whose home station is st (اسكان 20 … for محطة إسكان).
func (d *Directory) StationUnits(st string) []Contact {
	d.mu.RLock()
	defer d.mu.RUnlock()
	var out []Contact
	for _, c := range d.contacts {
		if c.Active && c.Station == st && c.OrgType != "station" {
			out = append(out, c)
		}
	}
	return out
}

// Agencies returns the external agencies (org_type external), for call_agencies.
func (d *Directory) Agencies() []Contact {
	d.mu.RLock()
	defer d.mu.RUnlock()
	var out []Contact
	for _, c := range d.contacts {
		if c.Active && c.OrgType == "external" {
			out = append(out, c)
		}
	}
	return out
}

// Contacts returns active contacts (pickers); AllContacts includes inactive (admin).
func (d *Directory) Contacts() []Contact {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Contact, 0, len(d.byCode))
	for _, c := range d.contacts {
		if c.Active {
			out = append(out, c)
		}
	}
	return out
}

func (d *Directory) AllContacts() []Contact {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]Contact(nil), d.contacts...)
}

func (d *Directory) Code(code string) (CaseCode, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	c, ok := d.codeByKey[strings.TrimSpace(code)]
	return c, ok
}

// Codes returns active codes; AllCodes includes inactive (admin).
func (d *Directory) Codes() []CaseCode {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]CaseCode, 0, len(d.codeByKey))
	for _, c := range d.codes {
		if c.Active {
			out = append(out, c)
		}
	}
	return out
}

func (d *Directory) AllCodes() []CaseCode {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]CaseCode(nil), d.codes...)
}

func (d *Directory) LocationList() []Location {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]Location(nil), d.locations...)
}

func (d *Directory) LocationID(name string) (int64, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	id, ok := d.locByName[name]
	return id, ok
}

func (d *Directory) StationID(name string) (int64, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	id, ok := d.stations[CleanText(name)]
	return id, ok
}

// Channels returns active channel names; ChannelRows includes inactive (admin).
func (d *Directory) Channels() []string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	var out []string
	for _, c := range d.channels {
		if c.IsActive == 1 {
			out = append(out, c.Name)
		}
	}
	return out
}

func (d *Directory) ChannelRows() []gen.Channel {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]gen.Channel(nil), d.channels...)
}

func (d *Directory) ChannelID(name string) *int64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, c := range d.channels {
		if c.Name == name {
			id := c.ID
			return &id
		}
	}
	return nil
}

func (d *Directory) Shifts() []shift.Shift {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]shift.Shift(nil), d.shifts...)
}

// AssessingLevelID is the id of "جاري التقييم".
func (d *Directory) AssessingLevelID() int64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.assessID
}
