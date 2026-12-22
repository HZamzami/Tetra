package calls

import (
	"strings"
	"testing"

	"github.com/HZamzami/tetra/internal/directory"
)

// Lines taken from the 2026 season log (Master Dashboard.xlsx).
func TestParseLegacy(t *testing.T) {
	known := map[string]directory.Contact{
		"سلامة 16": {Code: "سلامة 16", Station: "محطة سلامة"},
		"سلامة 6":  {Code: "سلامة 6", Station: "محطة سلامة"},
		"تسليم 36": {Code: "تسليم 36", Station: "محطة تسليم"},
	}
	contact := func(s string) (directory.Contact, bool) {
		c, ok := known[directory.CleanCode(s)]
		return c, ok
	}
	units := func(l Legacy) string {
		var s []string
		for _, u := range l.Units {
			s = append(s, u.Code+"@"+u.Clock)
		}
		return strings.Join(s, ",")
	}
	cases := []struct {
		text                     string
		place, prep, arr, units  string
		malik, outcome, agencies string
		severity                 int
	}{
		{text: "تم تمرير بلاغ من قبل محطة مالك برقم 61388 الحالة 9.1 شاخص 2 على 513 مشعر منى وتم التمرير إلى محطة سلامة",
			place: "2/513", malik: "61388"},
		{text: "محطة مالك (09:07:12): بلاغ طاري رقم الحالة 1-9 رقم الشاخص 1-408 وتم التمرير لمحطة اسكان",
			place: "1/408"},
		{text: "وأفاد محطة تنسيق بأقرب دورة مياه 1 0 6 0 8 9 في عرفات", place: "106089"},
		{text: "تم تحضير محطة اسكان، محطة سلامة\nتم وصول محطة اسكان، محطة سلامة",
			prep: "محطة إسكان|محطة سلامة", arr: "محطة إسكان|محطة سلامة"},
		{text: "00:16 سلامة 16 تم الوصول للموقع\n00:17 اسكان 22 تم الوصول للموقع مستوى الخطورة 1\n00:40 اسكان 22 تم معالجة الحالة بتواجد المقاول وتم الانتهاء من البلاغ",
			units: "سلامة 16@00:16,إسكان 22@00:17", severity: 1, outcome: "resolved"},
		{text: "إسكان 8 تم الوصول لموقع الحالة 08:09:36\nتسليم 18 تم الوصول لموقع الحالة 08:52:48\nسلامة 6 تم الوصول لموقع الحالة 08:50:24",
			units: "إسكان 8@08:09,تسليم 18@08:52,سلامة 6@08:50"},
		{text: "تم وصول  تسليم 36  وأفاد انه لا توجد الحالة", units: "تسليم 36@", outcome: "false_alarm"},
		{text: "محضر مشترك مع الدفاع المدني والهلال الأحمر", agencies: "مديرية الدفاع المدني|الهلال الأحمر السعودي"},
		{text: "طلب تشغيل 1 تسجيل وحصر على كل من لم يتم تحضيره على الشبكة"},
	}
	for _, c := range cases {
		l := ParseLegacy(c.text, contact)
		place := ""
		if len(l.PlaceCodes) > 0 {
			place = l.PlaceCodes[len(l.PlaceCodes)-1]
		}
		got := []string{place, strings.Join(l.Prepared, "|"), strings.Join(l.Arrived, "|"), units(l), l.MalikRef, l.Outcome, strings.Join(l.Agencies, "|")}
		want := []string{c.place, c.prep, c.arr, c.units, c.malik, c.outcome, c.agencies}
		if strings.Join(got, " ¦ ") != strings.Join(want, " ¦ ") || l.Severity != c.severity {
			t.Errorf("%s\n got  %q sev=%d\n want %q sev=%d", c.text, got, l.Severity, want, c.severity)
		}
	}
}

func TestUnitTimeNearestDay(t *testing.T) {
	for _, c := range []struct{ called, clk, want string }{
		{"2026-05-29 01:37:45", "00:16", "2026-05-29 00:16:00"}, // logged after the fact
		{"2026-05-28 23:50:00", "00:16", "2026-05-29 00:16:00"}, // past midnight
		{"2026-05-05 08:16:51", "08:52", "2026-05-05 08:52:00"},
		{"2026-05-05 08:16:51", "", ""}, // the log gave no time
	} {
		got := unitTime(c.called, c.clk)
		if (got == nil) != (c.want == "") || (got != nil && *got != c.want) {
			t.Errorf("unitTime(%s, %s) = %v, want %q", c.called, c.clk, got, c.want)
		}
	}
}
