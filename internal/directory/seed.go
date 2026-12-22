package directory

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"

	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/shift"
)

var defaultChannels = []string{
	"قناة 1 كدانة عام", "قناة 2 المقاولين و الاستشاريين", "قناة 3",
	"قناة 4 الجهات الخارجية", "قناة 5 اسناد كدانة عام",
}

// SeedContact is a cleaned contact row ready for insert.
type SeedContact struct {
	Code, Name, Department, Phone, NeedsFix string
	Station, OrgType, Organization          string
}

// ParseContacts reads the contacts TSV, cleans every field, drops exact
// duplicates and flags unusable phones. Returned notes describe what changed.
func ParseContacts(r io.Reader) ([]SeedContact, []string, error) {
	rows, err := readTSV(r)
	if err != nil {
		return nil, nil, err
	}
	var out []SeedContact
	var notes []string
	seen := map[string]int{}
	for _, row := range rows {
		row = append(row, "", "", "", "")
		c := SeedContact{
			Code:       CleanCode(row[0]),
			Name:       CleanText(row[1]),
			Department: CleanText(row[2]),
		}
		if c.Code == "" {
			continue
		}
		if c.Code != strings.TrimSpace(row[0]) {
			notes = append(notes, fmt.Sprintf("code %q → %q", row[0], c.Code))
		}
		c.Phone, c.NeedsFix = CleanPhone(row[3])
		if i, dup := seen[c.Code]; dup {
			if out[i] == c {
				notes = append(notes, fmt.Sprintf("duplicate %q dropped", c.Code))
			} else {
				notes = append(notes, fmt.Sprintf("conflicting duplicate %q kept first", c.Code))
			}
			continue
		}
		seen[c.Code] = len(out)
		out = append(out, c)
	}
	return out, notes, nil
}

// CaseCodeInput is the editable shape of a code (seed file and admin form).
type CaseCodeInput struct {
	CallType, Category, Code, Key, Description, RiskText, DefaultText string
	Stations                                                          map[string]string // location name → "a/b/c"
	Active                                                            bool
	Sort                                                              int64
}

// SortFor places a new code after the one it follows by number (4.9 after 4.8,
// 7.10 after 7.9). Codes with the same sort are listed by id, so it takes that
// code's own. A code that is not a number goes last.
func SortFor(codes []CaseCode, callType, code string) int64 {
	const last = 100000
	major, minor, ok := codeNumber(code)
	if !ok {
		return last
	}
	sort, a, b := int64(last), -1, -1
	for _, c := range codes {
		x, y, ok := codeNumber(c.Code)
		if !ok || c.Type != callType || x > major || (x == major && y > minor) || x < a || (x == a && y < b) {
			continue
		}
		sort, a, b = c.Sort, x, y
	}
	return sort
}

// codeNumber splits "7.10" into 7 and 10.
func codeNumber(code string) (major, minor int, ok bool) {
	x, y, _ := strings.Cut(strings.TrimSpace(code), ".")
	major, err := strconv.Atoi(x)
	if err != nil {
		return 0, 0, false
	}
	if y != "" {
		if minor, err = strconv.Atoi(y); err != nil {
			return 0, 0, false
		}
	}
	return major, minor, true
}

// SaveCaseCode creates (id == 0) or updates a code and rewrites its normalized
// risk levels and per-location stations. Returns the id.
func SaveCaseCode(ctx context.Context, q *gen.Queries, id int64, in CaseCodeInput, typeIDs, locIDs map[string]int64) (int64, error) {
	typeID, ok := typeIDs[in.CallType]
	if !ok {
		return 0, fmt.Errorf("unknown call type %q", in.CallType)
	}
	var catID *int64
	if c := CleanText(in.Category); c != "" {
		cid, err := q.UpsertCategory(ctx, gen.UpsertCategoryParams{CallTypeID: typeID, NameAr: c, Sort: in.Sort})
		if err != nil {
			return 0, err
		}
		catID = &cid
	}
	active := int64(0)
	if in.Active {
		active = 1
	}
	code := strings.TrimSpace(in.Code)
	if id == 0 {
		nid, err := q.CreateCode(ctx, gen.CreateCodeParams{
			CallTypeID: typeID, CategoryID: catID, Code: code, Key: strings.TrimSpace(in.Key),
			Description: CleanText(in.Description), DefaultText: in.DefaultText, IsActive: active, Sort: in.Sort,
		})
		if err != nil {
			return 0, err
		}
		id = nid
	} else if err := q.UpdateCode(ctx, gen.UpdateCodeParams{
		CallTypeID: typeID, CategoryID: catID, Code: code, Key: strings.TrimSpace(in.Key),
		Description: CleanText(in.Description), DefaultText: in.DefaultText, IsActive: active, ID: id,
	}); err != nil {
		return 0, err
	}
	if err := q.DeleteCodeRiskLevels(ctx, id); err != nil {
		return 0, err
	}
	for i, label := range SplitList(in.RiskText, ",") {
		rid, err := q.UpsertRiskLevel(ctx, gen.UpsertRiskLevelParams{LabelAr: label, Severity: Severity(label), Sort: int64(i)})
		if err != nil {
			return 0, err
		}
		if err := q.AddCodeRiskLevel(ctx, gen.AddCodeRiskLevelParams{CodeID: id, RiskLevelID: rid, Sort: int64(i)}); err != nil {
			return 0, err
		}
	}
	if err := q.DeleteCodeStations(ctx, id); err != nil {
		return 0, err
	}
	if in.CallType != TypeIncident {
		return id, nil
	}
	for loc, raw := range in.Stations {
		lid, ok := locIDs[loc]
		if !ok {
			continue
		}
		for i, name := range SplitList(raw, "/") {
			sid, err := q.UpsertStation(ctx, name)
			if err != nil {
				return 0, err
			}
			if err := q.AddCodeStation(ctx, gen.AddCodeStationParams{CodeID: id, LocationID: lid, StationID: sid, Sort: int64(i)}); err != nil {
				return 0, fmt.Errorf("station %q for %q: %w", name, code, err)
			}
		}
	}
	return id, nil
}

// CallTypeIDs returns call type code → id.
func CallTypeIDs(ctx context.Context, q *gen.Queries) (map[string]int64, error) {
	ts, err := q.ListCallTypes(ctx)
	if err != nil {
		return nil, err
	}
	m := map[string]int64{}
	for _, t := range ts {
		m[t.Code] = t.ID
	}
	return m, nil
}

// LocationIDs returns location name → id.
func LocationIDs(ctx context.Context, q *gen.Queries) (map[string]int64, error) {
	ls, err := q.ListLocations(ctx)
	if err != nil {
		return nil, err
	}
	m := map[string]int64{}
	for _, l := range ls {
		m[l.NameAr] = l.ID
	}
	return m, nil
}

// Seed fills empty reference tables. It never touches tables that have rows.
func Seed(ctx context.Context, d *db.DB, log *slog.Logger) error {
	q := d.Q
	now := clock.NowTS()

	// Locations are added when missing (حمى المشاعر arrived after the first seed).
	for i, name := range AllLocations {
		if err := q.CreateLocation(ctx, gen.CreateLocationParams{Code: LocationCodes[name], NameAr: name, Sort: int64(i)}); err != nil {
			return err
		}
	}
	if n, err := q.CountCallTypes(ctx); err != nil {
		return err
	} else if n == 0 {
		for i, t := range CallTypeDefs {
			if err := q.CreateCallType(ctx, gen.CreateCallTypeParams{Code: t.Code, NameAr: t.Name, DefaultStatus: t.DefaultStatus, Sort: int64(i)}); err != nil {
				return err
			}
		}
	}
	// Stations first, so contacts can point at their home station.
	for i, st := range KnownStations {
		if _, err := q.UpsertStation(ctx, st); err != nil {
			return err
		}
		_ = i
	}
	// "جاري التقييم" is offered for every numeric scale.
	if _, err := q.UpsertRiskLevel(ctx, gen.UpsertRiskLevelParams{LabelAr: LevelAssessing, Severity: nil, Sort: -1}); err != nil {
		return err
	}

	if n, err := q.CountContacts(ctx); err != nil {
		return err
	} else if n == 0 {
		f, err := db.SeedFS.Open("seed/contacts.tsv")
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		cs, notes, err := ParseContacts(f)
		if err != nil {
			return err
		}
		Classify(cs)
		if err := d.Tx(ctx, func(q *gen.Queries) error {
			for i, c := range cs {
				var dep, st *int64
				if c.Department != "" {
					id, err := q.UpsertDepartment(ctx, c.Department)
					if err != nil {
						return err
					}
					dep = &id
				}
				if c.Station != "" {
					id, err := q.UpsertStation(ctx, c.Station)
					if err != nil {
						return err
					}
					st = &id
				}
				if _, err := q.CreateContact(ctx, gen.CreateContactParams{
					Code: c.Code, Name: c.Name, DepartmentID: dep, StationID: st, OrgType: c.OrgType, Organization: c.Organization,
					Phone: c.Phone, PhoneIssue: c.NeedsFix, IsActive: 1, Sort: int64(i), CreatedAt: now, UpdatedAt: now,
				}); err != nil {
					return fmt.Errorf("contact %q: %w", c.Code, err)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		log.Info("seeded contacts", "count", len(cs), "cleanups", len(notes))
	}

	if n, err := q.CountCodes(ctx); err != nil {
		return err
	} else if n == 0 {
		f, err := db.SeedFS.Open("seed/codes.tsv")
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		rows, err := readTSV(f)
		if err != nil {
			return err
		}
		if err := d.Tx(ctx, func(q *gen.Queries) error {
			locIDs, err := LocationIDs(ctx, q)
			if err != nil {
				return err
			}
			typeIDs, err := CallTypeIDs(ctx, q)
			if err != nil {
				return err
			}
			for i, r := range rows {
				r = append(r, make([]string, 10)...)
				if _, err := SaveCaseCode(ctx, q, 0, CaseCodeInput{
					CallType: r[0], Key: r[1], Category: r[2], Code: r[3], Description: r[4], RiskText: r[5],
					Stations:    map[string]string{"منى": r[6], "مزدلفة": r[7], "عرفات": r[8]},
					DefaultText: strings.ReplaceAll(r[9], `\n`, "\n"), Active: true, Sort: int64(i),
				}, typeIDs, locIDs); err != nil {
					return fmt.Errorf("code %q: %w", r[3], err)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		log.Info("seeded codes", "count", len(rows))
	}

	if n, err := q.CountChannels(ctx); err != nil {
		return err
	} else if n == 0 {
		for i, c := range defaultChannels {
			if _, err := q.CreateChannel(ctx, gen.CreateChannelParams{Name: c, Sort: int64(i)}); err != nil {
				return err
			}
		}
	}

	if n, err := q.CountShifts(ctx); err != nil {
		return err
	} else if n == 0 {
		for _, s := range shift.Defaults {
			if err := q.CreateShift(ctx, gen.CreateShiftParams{NameAr: s.Name, StartMinute: int64(s.Start)}); err != nil {
				return err
			}
		}
	}
	return nil
}

// readTSV reads a tab-separated file with a header row (header skipped).
func readTSV(r io.Reader) ([][]string, error) {
	cr := csv.NewReader(r)
	cr.Comma = '\t'
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	all, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	return all[1:], nil
}
