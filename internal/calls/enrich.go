package calls

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/places"
)

// Legacy is what the old spreadsheet log said in prose, read back into fields.
// Patterns run on directory.Fold(text): alef/ta marbuta/ya merged, ASCII
// digits, a space between a word and its number.
type Legacy struct {
	PlaceCodes []string // sign / toilet numbers, last one wins (corrections come later)
	Prepared   []string // station names (directory spelling)
	Arrived    []string
	Units      []LegacyUnit
	MalikRef   string
	Severity   int // 0 = not stated
	Outcome    string
	Agencies   []string // directory codes of external agencies
}

// LegacyUnit is "اسكان 20 تم الوصول" (optionally "04:08 …").
type LegacyUnit struct {
	Code    string // directory call-sign
	Station string
	Clock   string // HH:MM, "" when not written
}

var (
	// "شاخص 17/404", "شاخص رقم 2 على 513", "الشاخص 11-204"
	reSign = regexp.MustCompile(`شاخص[^0-9\n]{0,15}?([a-z]?\d{1,3})\s*(?:/|-|علي|\\)\s*(\d{1,4})`)
	// "دورة مياه رقم 311016", "دورة مياه 1 0 6 0 8 9"
	reWC       = regexp.MustCompile(`(?:دوره مياه|رقم الدوره|دوره)[^0-9\n]{0,15}?(\d(?:\s?\d){5})(?:\D|$)`)
	rePrepared = regexp.MustCompile(`تم تحضير ([^\n]+)`)
	reArrived  = regexp.MustCompile(`تم وصول ([^\n]+)`)
	// "00:16 سلامة 16 تم الوصول للموقع", "إسكان 8 تم الوصول لموقع الحالة 08:09:36"
	reUnit     = regexp.MustCompile(`(?m)(?:^|[^\d:])(?:(\d{1,2}):(\d{2})(?::\d{2})?[ \t]+)?(\pL+)[ \t]+(\d{1,3})[ \t]*:?[ \t]*(?:تم[ \t]*)?(?:الوصول|وصل)(?:[^\n\d]{0,25}(\d{1,2}):(\d{2}))?`)
	reMalik    = regexp.MustCompile(`(?:رقم البلاغ|رقم بلاغ|بلاغ مالك|برقم)\s*:?\s*(\d{5,6})`)
	reSeverity = regexp.MustCompile(`مستوي الخطوره\s*(?:هو|=|:)?\s*(\d{1,2})`)
	reListSep  = regexp.MustCompile(`،|,|\sو\s`)
	reUnitHead = regexp.MustCompile(`^(?:محطه\s+)?(\pL+)\s+(\d{1,3})(?:\s|$)`)
)

var legacyOutcomes = []struct{ code, folded string }{
	{"false_alarm", "اشتباه"}, {"false_alarm", "لا توجد الحاله"}, {"false_alarm", "لاتوجد الحاله"}, {"false_alarm", "بلاغ كاذب"},
	{"referred_external", "خارج اختصاص"},
	{"resolved", "تم الانتهاء"}, {"resolved", "تمت معالجه"}, {"resolved", "تم معالجه"}, {"resolved", "تمت المعالجه"}, {"resolved", "تم حل"},
}

var legacyAgencies = []struct{ folded, code string }{
	{"الدفاع المدني", "مديرية الدفاع المدني"}, {"الهلال الاحمر", "الهلال الأحمر السعودي"}, {"وزاره الحج", "وزارة الحج"},
	{"الامن العام", "الأمن العام"}, {"المرور", "الادارة العامة للمرور"}, {"امانه العاصمه", "أمانة العاصمة المقدسة"},
	{"وزاره الصحه", "وزارة الصحة"}, {"المياه الوطنيه", "شركة المياه الوطنية"}, {"السعوديه للكهرباء", "الشركة السعودية للكهرباء"},
}

// ParseLegacy reads one call's old log + notes. Contacts resolve unit call-signs.
func ParseLegacy(text string, contact func(string) (directory.Contact, bool)) Legacy {
	// Fold each line: CleanText would join lines, and list patterns stop at a line end.
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	for i := range lines {
		lines[i] = directory.Fold(lines[i])
	}
	t := strings.Join(lines, "\n")

	var l Legacy
	for _, m := range reSign.FindAllStringSubmatch(t, -1) {
		l.PlaceCodes = append(l.PlaceCodes, strings.ToUpper(m[1])+"/"+m[2])
	}
	for _, m := range reWC.FindAllStringSubmatch(t, -1) {
		l.PlaceCodes = append(l.PlaceCodes, strings.ReplaceAll(m[1], " ", ""))
	}
	seen := map[string]bool{}
	addUnit := func(prefix, num, clk string) bool {
		u, ok := legacyUnit(prefix, num, contact)
		if !ok {
			return false
		}
		if !seen[u.Code] {
			seen[u.Code] = true
			u.Clock = clk
			l.Units = append(l.Units, u)
		}
		return true
	}
	stations := func(re *regexp.Regexp) []string {
		var out []string
		for _, m := range re.FindAllStringSubmatch(t, -1) {
			for _, part := range reListSep.Split(m[1], -1) {
				part = strings.TrimSpace(part)
				if st := directory.StationFor(part); st != "" {
					if !contains(out, st) {
						out = append(out, st)
					}
				} else if w := reUnitHead.FindStringSubmatch(part); w != nil {
					addUnit(w[1], w[2], "") // "تم وصول تسليم 36 وأفاد …"
				}
			}
		}
		return out
	}
	l.Prepared, l.Arrived = stations(rePrepared), stations(reArrived)
	for _, m := range reUnit.FindAllStringSubmatch(t, -1) {
		addUnit(m[3], m[4], hhmm(m[1], m[2], m[5], m[6]))
	}
	if m := reMalik.FindStringSubmatch(t); m != nil {
		l.MalikRef = m[1]
	}
	if m := reSeverity.FindStringSubmatch(t); m != nil {
		l.Severity, _ = strconv.Atoi(m[1])
	}
	for _, o := range legacyOutcomes {
		if strings.Contains(t, o.folded) {
			l.Outcome = o.code
			break
		}
	}
	for _, a := range legacyAgencies {
		if strings.Contains(t, a.folded) && !contains(l.Agencies, a.code) {
			l.Agencies = append(l.Agencies, a.code)
		}
	}
	return l
}

// legacyUnit resolves "اسكان" + "20" to a call-sign of a station: the directory
// contact when there is one, else the station prefix spelled as in the directory.
func legacyUnit(prefix, num string, contact func(string) (directory.Contact, bool)) (LegacyUnit, bool) {
	if c, ok := contact(prefix + " " + num); ok && c.Station != "" && c.OrgType != "station" {
		return LegacyUnit{Code: c.Code, Station: c.Station}, true
	}
	if code, st, ok := directory.UnitCode(prefix, num); ok {
		return LegacyUnit{Code: code, Station: st}, true
	}
	return LegacyUnit{}, false
}

// hhmm returns the first valid clock of the pairs as "HH:MM" ("" when none).
func hhmm(pairs ...string) string {
	for i := 0; i+1 < len(pairs); i += 2 {
		h, err1 := strconv.Atoi(pairs[i])
		m, err2 := strconv.Atoi(pairs[i+1])
		if err1 == nil && err2 == nil && h < 24 && m < 60 {
			return fmt.Sprintf("%02d:%02d", h, m)
		}
	}
	return ""
}

// unitTime places an HH:MM written in the log on the day nearest the call
// time: a call at 23:50 and "00:16" is the next day; a row logged at 01:37 for
// an arrival at "00:16" is the same day.
func unitTime(calledAt, clk string) string {
	t, err := clock.Parse(calledAt)
	if err != nil || clk == "" {
		return calledAt
	}
	h, _ := strconv.Atoi(clk[:2])
	m, _ := strconv.Atoi(clk[3:])
	best := time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, t.Location())
	for _, d := range []int{-1, 1} {
		if c := best.AddDate(0, 0, d); c.Sub(t).Abs() < best.Sub(t).Abs() {
			best = c
		}
	}
	return clock.TS(best)
}

// EnrichReport counts what the backfill found.
type EnrichReport struct {
	Calls, Incidents int
	Filled           map[string]int // field → calls filled
	UnknownPlaces    map[string]int // codes written in notes but not in the place list
}

func (r EnrichReport) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "imported calls: %d (incidents %d)\n", r.Calls, r.Incidents)
	keys := make([]string, 0, len(r.Filled))
	for k := range r.Filled {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "  %-14s %d\n", k, r.Filled[k])
	}
	if len(r.UnknownPlaces) > 0 {
		fmt.Fprintf(&b, "  place codes not in the list: %d (", len(r.UnknownPlaces))
		n := 0
		for c := range r.UnknownPlaces {
			if n == 8 {
				b.WriteString("…")
				break
			}
			if n > 0 {
				b.WriteString(", ")
			}
			b.WriteString(c)
			n++
		}
		b.WriteString(")\n")
	}
	return b.String()
}

// EnrichLegacy fills structured fields of imported calls from their old log and
// notes. Only empty fields are filled, so it is safe to run again. With apply
// false nothing is written (dry run).
func (s *Service) EnrichLegacy(ctx context.Context, apply bool) (EnrichReport, error) {
	rep := EnrichReport{Filled: map[string]int{}, UnknownPlaces: map[string]int{}}
	rows, err := s.db.Q.ListImportedCalls(ctx)
	if err != nil {
		return rep, err
	}
	rep.Calls = len(rows)
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	notes := map[int64][]string{}
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		evs, err := s.db.Q.ListEventsForCalls(ctx, ids[start:end])
		if err != nil {
			return rep, err
		}
		for _, e := range evs {
			if e.Kind == "note" {
				notes[e.CallID] = append(notes[e.CallID], e.Detail)
			}
		}
	}
	err = s.db.Tx(ctx, func(q *gen.Queries) error {
		for _, r := range rows {
			if r.CallTypeCode == directory.TypeIncident {
				rep.Incidents++
			}
			text := strings.Join(append(notes[r.ID], r.Notes), "\n")
			if err := s.enrichOne(ctx, q, r, text, apply, &rep); err != nil {
				return fmt.Errorf("call %d: %w", r.ID, err)
			}
		}
		if !apply {
			return errDryRun
		}
		return nil
	})
	if errors.Is(err, errDryRun) {
		err = nil
	}
	return rep, err
}

var errDryRun = errors.New("dry run")

func (s *Service) enrichOne(ctx context.Context, q *gen.Queries, r gen.ListImportedCallsRow, text string, apply bool, rep *EnrichReport) error {
	l := ParseLegacy(text, s.dir.Contact)
	incident := r.CallTypeCode == directory.TypeIncident
	p := gen.FillCallFromLegacyParams{ID: r.ID, PlaceCode: "", UpdatedAt: clock.TS(s.Now())}
	var changed []string

	if r.MalikRef == "" && l.MalikRef != "" {
		p.MalikRef = l.MalikRef
		changed = append(changed, "malik_ref")
	}
	if incident && r.PlaceID == nil && len(l.PlaceCodes) > 0 {
		code := l.PlaceCodes[len(l.PlaceCodes)-1]
		e, ok := s.places.Find(code, r.Location)
		if a, b, cut := strings.Cut(code, "/"); !ok && cut {
			e, ok = s.places.Find(b+"/"+a, r.Location) // "1-408" written either way round
		}
		if ok {
			id := e.ID
			p.PlaceID, p.PlaceCode = &id, e.Code
			if r.Latitude == nil && e.Lat != nil && e.Quality != places.CoordSuspect {
				p.Lat, p.Lng = e.Lat, e.Lng
			}
			changed = append(changed, "place")
		} else {
			rep.UnknownPlaces[code]++
		}
	}
	if incident && r.RiskLevelID == nil && l.Severity > 0 {
		if cc, ok := s.dir.Code(r.Code); ok {
			var best *directory.Level
			for i, lv := range cc.Levels {
				if lv.Severity != nil && *lv.Severity <= int64(l.Severity) && (best == nil || *lv.Severity > *best.Severity) {
					best = &cc.Levels[i]
				}
			}
			if best != nil {
				p.RiskLevelID = &best.ID
				changed = append(changed, "risk")
			}
		}
	}
	if incident && r.Outcome == "" && r.Status == "closed" && l.Outcome != "" {
		o := l.Outcome
		p.Outcome = &o
		changed = append(changed, "outcome")
	}
	if apply && len(changed) > 0 {
		if err := q.FillCallFromLegacy(ctx, p); err != nil {
			return err
		}
	}

	if incident && r.Stations == 0 && (len(l.Prepared)+len(l.Arrived)+len(l.Units)) > 0 {
		// Times the log did not state are stored as the call time; the reporting
		// views treat that as unknown (see 0007_bi_views_v2.sql).
		type stRow struct {
			prep, arr *string
			units     []LegacyUnit
		}
		order := []string{}
		sts := map[string]*stRow{}
		get := func(name string) *stRow {
			if sts[name] == nil {
				sts[name] = &stRow{}
				order = append(order, name)
			}
			return sts[name]
		}
		called := r.CalledAt
		for _, n := range l.Prepared {
			get(n).prep = &called
		}
		for _, n := range l.Arrived {
			x := get(n)
			x.prep, x.arr = &called, &called
		}
		for _, u := range l.Units {
			x := get(u.Station)
			x.units = append(x.units, u)
			at := unitTime(called, u.Clock)
			if x.prep == nil {
				x.prep = &called
			}
			if x.arr == nil || at < *x.arr || *x.arr == called {
				x.arr = &at
			}
		}
		if apply {
			for i, name := range order {
				sid, ok := s.dir.StationID(name)
				if !ok {
					continue
				}
				x := sts[name]
				if err := q.AddCallStation(ctx, gen.AddCallStationParams{CallID: r.ID, StationID: sid, Pos: int64(i), Source: "main", PreparedAt: x.prep, ArrivedAt: x.arr}); err != nil {
					return err
				}
				for j, u := range x.units {
					at := unitTime(called, u.Clock)
					var cid *int64
					if c, ok := s.dir.Contact(u.Code); ok {
						cid = &c.ID
					}
					if err := q.AddCallStationUnit(ctx, gen.AddCallStationUnitParams{CallID: r.ID, StationID: sid, ContactID: cid,
						ContactCode: u.Code, Pos: int64(j), PreparedAt: &called, ArrivedAt: &at}); err != nil {
						return err
					}
				}
			}
		}
		changed = append(changed, "stations")
		if len(l.Units) > 0 {
			changed = append(changed, "units")
		}
	}
	if incident && r.Agencies == 0 && len(l.Agencies) > 0 {
		if apply {
			for _, a := range l.Agencies {
				var cid *int64
				if c, ok := s.dir.Contact(a); ok {
					cid = &c.ID
				}
				if err := q.AddCallAgency(ctx, gen.AddCallAgencyParams{CallID: r.ID, ContactID: cid, ContactCode: a}); err != nil {
					return err
				}
			}
		}
		changed = append(changed, "agencies")
	}
	for _, c := range changed {
		rep.Filled[c]++
	}
	if apply && len(changed) > 0 {
		id := r.ID
		return q.InsertAudit(ctx, gen.InsertAuditParams{At: clock.TS(s.Now()), UserID: r.WriterUserID, CallID: &id, Action: "update",
			Detail: "استخراج من السجل القديم: " + strings.Join(changed, "، ")})
	}
	return nil
}
