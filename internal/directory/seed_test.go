package directory

import (
	"strings"
	"testing"

	"github.com/HZamzami/tetra/internal/db"
)

func TestParseContactsCleansAndDedupes(t *testing.T) {
	in := "code\tname\tdepartment\tphone\n" +
		"مالك2\tمحمد دبا\tتخطيط وعمليات الحج\t566661379\n" +
		"سلامة 7\tمحمد خالد مهرجي\tالصحة\t564745666\n" +
		"سلامة 7\tمحمد خالد مهرجي\tالصحة\t564745666\n" +
		"دعم4\tعبدالسلام \tالــــخـــدمــــات الـــبـــلـــديـــة\t549029666\n" +
		"تقنية 3\tمازن\tالخدمات المشتركة\t9.66569E+11\n"
	cs, notes, err := ParseContacts(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 4 {
		t.Fatalf("want 4 contacts after dedupe, got %d", len(cs))
	}
	if cs[0].Code != "مالك 2" {
		t.Errorf("code not normalized: %q", cs[0].Code)
	}
	if cs[2].Department != "الخدمات البلدية" || cs[2].Code != "دعم 4" {
		t.Errorf("row not cleaned: %+v", cs[2])
	}
	if cs[3].NeedsFix != PhoneExcelMangled {
		t.Errorf("mangled phone not flagged: %+v", cs[3])
	}
	if len(notes) == 0 {
		t.Error("expected cleanup notes")
	}
}

func TestEmbeddedSeedParses(t *testing.T) {
	f, err := db.SeedFS.Open("seed/contacts.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	cs, _, err := ParseContacts(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) < 350 {
		t.Fatalf("expected the full directory, got %d", len(cs))
	}
	seen := map[string]bool{}
	by := map[string]SeedContact{}
	for _, c := range cs {
		if seen[c.Code] {
			t.Errorf("duplicate code after cleaning: %q", c.Code)
		}
		seen[c.Code] = true
		by[c.Code] = c
	}
	if k := by["كدانة 1"]; k.Name != "سمير بن عبدالله المحمادي" || k.Phone != "556666506" || k.NeedsFix != "" {
		t.Errorf("كدانة 1 = %+v", k)
	}
	Classify(cs)
	for _, c := range cs {
		by[c.Code] = c
	}
	for _, a := range []string{"مديرية الدفاع المدني", "الهلال الأحمر السعودي", "الأمن العام", "أمانة العاصمة المقدسة"} {
		if by[a].OrgType != "external" {
			t.Errorf("%s should be an external agency, got %+v", a, by[a])
		}
	}
}

func TestCaseCodeHelpers(t *testing.T) {
	c := CaseCode{stations: map[string][]string{"منى": SplitList("محطة إسكان/عين", "/")}}
	if got := c.Stations("منى"); len(got) != 2 || got[1] != "عين" {
		t.Errorf("mina stations: %v", got)
	}
	if got := c.Stations("مزدلفة"); got != nil {
		t.Errorf("blank should be nil: %v", got)
	}
	if SplitList(NotApplicable, "/") != nil {
		t.Error("لا ينطبق should be nil")
	}
	for _, l := range SplitList("1 ضعيف, 5 متوسط, 10 مرتفع", ",") {
		c.Levels = append(c.Levels, Level{Label: l, Severity: Severity(l)})
	}
	if r := c.Risks(); len(r) != 3 || r[2] != "10 مرتفع" || !c.NumericRisk() {
		t.Errorf("risks: %v", r)
	}
	if c.RiskText() != "1 ضعيف, 5 متوسط, 10 مرتفع" {
		t.Errorf("risk text: %q", c.RiskText())
	}
	for label, want := range map[string]int64{"10 مرتفع": 10, "5 متوسط": 5, "كلي": 10, "جزئي": 5, "تعميم": 1, "1 طبيعية": 1} {
		if got := Severity(label); got == nil || *got != want {
			t.Errorf("Severity(%q) = %v, want %d", label, got, want)
		}
	}
	if Severity(LevelAssessing) != nil {
		t.Error("جاري التقييم has no severity")
	}
}

func TestClassify(t *testing.T) {
	cs := []SeedContact{
		{Code: "سلامة 3", Department: "الصحة والسلامة"},
		{Code: "عزام 1", Department: "ادارة المرافق"},
		{Code: "إسكان 11"},
		{Code: "إسكان 1", Department: "إدارة المرافق"},
		{Code: "وزارة الحج"},
		{Code: "محطة مياه"},
	}
	Classify(cs)
	if cs[0].Department != "الصحة والسلامة الأمن والبيئة" || cs[0].Station != "محطة سلامة" {
		t.Errorf("alias/station: %+v", cs[0])
	}
	if cs[1].OrgType != "contractor" || cs[1].Organization != "عزام" || cs[1].Department != "إدارة المرافق" {
		t.Errorf("contractor: %+v", cs[1])
	}
	if cs[2].Department != "إدارة المرافق" || cs[2].Station != "محطة إسكان" {
		t.Errorf("prefix-inferred department: %+v", cs[2])
	}
	if cs[4].OrgType != "external" || cs[5].OrgType != "station" || cs[5].Station != "محطة مياه" {
		t.Errorf("external/station: %+v %+v", cs[4], cs[5])
	}
}

func TestSortFor(t *testing.T) {
	codes := []CaseCode{
		{Type: "incident", Code: "4.8", Sort: 22}, {Type: "incident", Code: "5.1", Sort: 23},
		{Type: "incident", Code: "7.9", Sort: 40}, {Type: "incident", Code: "7.10", Sort: 41},
		{Type: "incident", Code: "11.4", Sort: 63}, {Type: "unit_status", Code: "4.8", Sort: 80},
		{Type: "unit_status", Code: "دخول", Sort: 81},
	}
	for code, want := range map[string]int64{"4.9": 22, "7.11": 41, "7.9": 40, "12.1": 63, "1.1": 100000, "خروج": 100000} {
		if got := SortFor(codes, "incident", code); got != want {
			t.Errorf("SortFor(%s) = %d, want %d", code, got, want)
		}
	}
}
