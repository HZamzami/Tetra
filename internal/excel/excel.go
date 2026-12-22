// Package excel exports calls with the exact legacy column layout and imports
// rows from that same layout (header names are matched, order does not matter).
package excel

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/HZamzami/tetra/internal/calls"
)

// Headers is the legacy 25-column layout, spelled exactly as in the original
// sheet, followed by the structured columns added later (place, outcome).
var Headers = []string{
	"ID", "التاريخ", "الوقت", "التاريخ والوقت", "ضابط المحطة", "الكاتب", "القناة المستخدمة",
	"رمز طالب الخدمة", "رمز المطلوب", "رمز الحالة", "وصف الحالة", "المستوى", "المشعر",
	"وصف النداء", "ملاحظات", "حالة_البلاغ", "رقم بلاغ مالك", "ناريخ اغلاق البلاغ",
	"اسم طالب الخدمة", "قطاع الطالب", "اسم المطلوب", "قطاع المطلوب", "نوع الحالة",
	"مدة المكالمة (ثانية)", "وردية المحطة",
	"رقم المكان", "المكان", "المنطقة", "المربع", "الموقع (تفاصيل)", "نتيجة البلاغ",
}

const sheet = "النداءات"

// Row renders one call as the export values, in Headers order.
func Row(c calls.Call) []any {
	closed := ""
	if c.ClosedAt != nil {
		closed = *c.ClosedAt
	}
	var dur any = ""
	if c.DurationSec != nil {
		dur = *c.DurationSec
	}
	return []any{
		c.ID, c.CallDate, c.CallTime, c.CallDate + " " + c.CallTime, c.OfficerName, c.WriterName,
		c.Channel, c.CallerCode, c.RequestedCode, c.CaseCode, c.CaseDesc, c.Level, c.Location,
		c.Log, c.Notes, c.Status, c.MalikRef, closed, c.CallerName, c.CallerDept,
		c.RequestedName, c.RequestedDept, typeLabel(c), dur, c.Shift,
		c.PlaceCode, c.PlaceLabel, c.PlaceZone, c.PlaceBlock, c.Site, calls.OutcomeLabel(c.Outcome),
	}
}

func Export(w io.Writer, rows []calls.Call) error {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return err
	}
	_ = f.SetSheetView(sheet, 0, &excelize.ViewOptions{RightToLeft: boolPtr(true)})
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		return err
	}
	hdr := make([]any, len(Headers))
	for i, h := range Headers {
		hdr[i] = h
	}
	if err := sw.SetRow("A1", hdr); err != nil {
		return err
	}
	for i, c := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := sw.SetRow(cell, Row(c)); err != nil {
			return err
		}
	}
	if err := sw.Flush(); err != nil {
		return err
	}
	return f.Write(w)
}

// Record is one imported row with values keyed by header.
type Record struct {
	Line   int
	Values map[string]string
}

func (r Record) Get(names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(r.Values[n]); v != "" {
			return v
		}
	}
	return ""
}

// Read parses the first sheet. Numeric cells are read raw so dates come back as serials.
func Read(r io.Reader) ([]Record, error) {
	f, err := excelize.OpenReader(r, excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, fmt.Errorf("الملف ليس ملف Excel صالحاً: %w", err)
	}
	defer func() { _ = f.Close() }()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("الملف فارغ")
	}
	rows, err := f.GetRows(sheets[0], excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("لا توجد صفوف بعد العناوين")
	}
	header := rows[0]
	var out []Record
	for i, row := range rows[1:] {
		rec := Record{Line: i + 2, Values: map[string]string{}}
		empty := true
		for j, h := range header {
			if j < len(row) {
				rec.Values[strings.TrimSpace(h)] = row[j]
				if strings.TrimSpace(row[j]) != "" {
					empty = false
				}
			}
		}
		if !empty {
			out = append(out, rec)
		}
	}
	return out, nil
}

var excelEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

// ParseDate accepts an Excel serial, YYYY-MM-DD, DD/MM/YYYY or a "date time" string.
func ParseDate(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && f > 1000 {
		return excelEpoch.Add(time.Duration(math.Floor(f)) * 24 * time.Hour).Format("2006-01-02"), true
	}
	if i := strings.IndexByte(v, ' '); i > 0 {
		v = v[:i]
	}
	for _, layout := range []string{"2006-01-02", "02/01/2006", "2/1/2006", "2006/01/02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// ParseDateTime reads a moment as "YYYY-MM-DD HH:MM:SS". A date with no time of
// day comes back as "YYYY-MM-DD": the time is not known, it is not midnight.
func ParseDateTime(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if f, err := strconv.ParseFloat(v, 64); err == nil && f > 1000 && f != math.Floor(f) {
		secs := math.Round(f * 86400) // round first: 23:59:59.9 is the next day
		return excelEpoch.Add(time.Duration(secs) * time.Second).Format("2006-01-02 15:04:05"), true
	}
	date, ok := ParseDate(v)
	if !ok {
		return "", false
	}
	if i := strings.IndexByte(v, ' '); i > 0 {
		if tm, ok := ParseTime(v[i+1:]); ok {
			return date + " " + tm, true
		}
	}
	return date, true
}

// ParseTime accepts an Excel day fraction or HH:MM[:SS].
func ParseTime(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && f < 1 {
		secs := int(math.Round(f * 86400))
		return fmt.Sprintf("%02d:%02d:%02d", secs/3600%24, secs/60%60, secs%60), true
	}
	for _, layout := range []string{"15:04:05", "15:04", "3:04:05 PM", "3:04 PM"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.Format("15:04:05"), true
		}
	}
	return "", false
}

func boolPtr(b bool) *bool { return &b }

// typeLabel fills "نوع الحالة": call type, plus the category for incidents.
func typeLabel(c calls.Call) string {
	if c.Category != "" && c.Category != c.TypeName {
		return c.TypeName + " - " + c.Category
	}
	return c.TypeName
}
