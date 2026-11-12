package directory

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"tetra/internal/clock"
	"tetra/internal/db"
	"tetra/internal/db/gen"
	"tetra/internal/shift"
)

var defaultChannels = []string{
	"قناة 1 كدانة عام", "قناة 2 المقاولين و الاستشاريين", "قناة 3",
	"قناة 4 الجهات الخارجية", "قناة 5 اسناد كدانة عام",
}

// SeedContact is a cleaned contact row ready for insert.
type SeedContact struct {
	Code, Name, Department, Phone, NeedsFix string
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

// CaseCodeInput is the editable shape of a case code (seed file and admin form).
type CaseCodeInput struct {
	Type, Code, Description, RiskText, DefaultLog string
	Stations                                      map[string]string // location name → "a/b/c"
	Active                                        bool
	Sort                                          int64
}

// SaveCaseCode creates (id == 0) or updates a case code and rewrites its
// normalized risk levels and per-location stations. Returns the id.
func SaveCaseCode(ctx context.Context, q *gen.Queries, id int64, in CaseCodeInput, locIDs map[string]int64) (int64, error) {
	var typeID *int64
	if t := CleanText(in.Type); t != "" {
		tid, err := q.UpsertCaseType(ctx, gen.UpsertCaseTypeParams{NameAr: t, Sort: in.Sort})
		if err != nil {
			return 0, err
		}
		typeID = &tid
	}
	active := int64(0)
	if in.Active {
		active = 1
	}
	code := strings.TrimSpace(in.Code)
	if id == 0 {
		nid, err := q.CreateCaseCode(ctx, gen.CreateCaseCodeParams{
			Code: code, Description: CleanText(in.Description), CaseTypeID: typeID, DefaultLog: in.DefaultLog, IsActive: active, Sort: in.Sort,
		})
		if err != nil {
			return 0, err
		}
		id = nid
	} else if err := q.UpdateCaseCode(ctx, gen.UpdateCaseCodeParams{
		Code: code, Description: CleanText(in.Description), CaseTypeID: typeID, DefaultLog: in.DefaultLog, IsActive: active, ID: id,
	}); err != nil {
		return 0, err
	}
	if err := q.DeleteCaseCodeRiskLevels(ctx, id); err != nil {
		return 0, err
	}
	for i, label := range SplitList(in.RiskText, ",") {
		rid, err := q.UpsertRiskLevel(ctx, gen.UpsertRiskLevelParams{LabelAr: label, Severity: Severity(label), Sort: int64(i)})
		if err != nil {
			return 0, err
		}
		if err := q.AddCaseCodeRiskLevel(ctx, gen.AddCaseCodeRiskLevelParams{CaseCodeID: id, RiskLevelID: rid, Sort: int64(i)}); err != nil {
			return 0, err
		}
	}
	if err := q.DeleteCaseCodeStations(ctx, id); err != nil {
		return 0, err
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
			if err := q.AddCaseCodeStation(ctx, gen.AddCaseCodeStationParams{CaseCodeID: id, LocationID: lid, StationID: sid, Sort: int64(i)}); err != nil {
				return 0, fmt.Errorf("station %q for %q: %w", name, code, err)
			}
		}
	}
	return id, nil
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

	if n, err := q.CountLocations(ctx); err != nil {
		return err
	} else if n == 0 {
		for i, name := range Locations {
			if err := q.CreateLocation(ctx, gen.CreateLocationParams{Code: LocationCodes[name], NameAr: name, Sort: int64(i)}); err != nil {
				return err
			}
		}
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
		defer f.Close()
		cs, notes, err := ParseContacts(f)
		if err != nil {
			return err
		}
		if err := d.Tx(ctx, func(q *gen.Queries) error {
			for i, c := range cs {
				var dep *int64
				if c.Department != "" {
					id, err := q.UpsertDepartment(ctx, c.Department)
					if err != nil {
						return err
					}
					dep = &id
				}
				if _, err := q.CreateContact(ctx, gen.CreateContactParams{
					Code: c.Code, Name: c.Name, DepartmentID: dep, Phone: c.Phone, PhoneIssue: c.NeedsFix,
					IsActive: 1, Sort: int64(i), CreatedAt: now, UpdatedAt: now,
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

	if n, err := q.CountCaseCodes(ctx); err != nil {
		return err
	} else if n == 0 {
		f, err := db.SeedFS.Open("seed/case_codes.tsv")
		if err != nil {
			return err
		}
		defer f.Close()
		rows, err := readTSV(f)
		if err != nil {
			return err
		}
		if err := d.Tx(ctx, func(q *gen.Queries) error {
			locIDs, err := LocationIDs(ctx, q)
			if err != nil {
				return err
			}
			for i, r := range rows {
				r = append(r, make([]string, 8)...)
				if _, err := SaveCaseCode(ctx, q, 0, CaseCodeInput{
					Type: r[0], Code: r[1], Description: r[2], RiskText: r[3],
					Stations:   map[string]string{"منى": r[4], "مزدلفة": r[5], "عرفات": r[6]},
					DefaultLog: strings.ReplaceAll(r[7], `\n`, "\n"), Active: true, Sort: int64(i),
				}, locIDs); err != nil {
					return fmt.Errorf("case code %q: %w", r[1], err)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		log.Info("seeded case codes", "count", len(rows))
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
