package directory

import "testing"

func TestCleanCode(t *testing.T) {
	for in, want := range map[string]string{
		"مالك2":         "مالك 2",
		"دعم1":          "دعم 1",
		" محطة حراسات ": "محطة حراسات",
		"كدانة 1 مساند": "كدانة 1 مساند",
		"صحاري  100":    "صحاري 100",
	} {
		if got := CleanCode(in); got != want {
			t.Errorf("CleanCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanText(t *testing.T) {
	if got := CleanText("الــــخـــدمــــات الـــبـــلـــديـــة"); got != "الخدمات البلدية" {
		t.Errorf("tatweel not removed: %q", got)
	}
	if got := CleanText("المــشـاريـع"); got != "المشاريع" {
		t.Errorf("got %q", got)
	}
}

func TestCleanPhone(t *testing.T) {
	cases := []struct{ in, phone, problem string }{
		{"503980987", "503980987", ""},
		{"541006962\u200f", "541006962", ""},
		{"966 50 143 8153", "501438153", ""},
		{"0125535936", "0125535936", ""},
		{"920014234", "920014234", ""},
		{"9.66542E+11", "9.66542E+11", PhoneExcelMangled},
		{"59993208", "59993208", PhoneBadLength},
		{"5058558753", "5058558753", PhoneBadLength},
		{"0000000000", "", PhonePlaceholder},
		{"", "", ""},
	}
	for _, c := range cases {
		p, pr := CleanPhone(c.in)
		if p != c.phone || pr != c.problem {
			t.Errorf("CleanPhone(%q) = (%q,%q), want (%q,%q)", c.in, p, pr, c.phone, c.problem)
		}
	}
}

func TestFold(t *testing.T) {
	for in, want := range map[string]string{"أمن2": "امن 2", "إسكان ٢٠": "اسكان 20", "سلامة 1": "سلامه 1", "  شاخص  17/404 ": "شاخص 17/404"} {
		if got := Fold(in); got != want {
			t.Errorf("Fold(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnitCode(t *testing.T) {
	for _, c := range []struct{ prefix, code, station string }{
		{"اسكان", "إسكان 20", "محطة إسكان"},
		{"إسكان", "إسكان 20", "محطة إسكان"},
		{"سلامه", "سلامة 20", "محطة سلامة"},
		{"امن", "أمن 20", "أمن"},
	} {
		code, st, ok := UnitCode(c.prefix, "20")
		if !ok || code != c.code || st != c.station {
			t.Errorf("UnitCode(%q) = %q %q %v", c.prefix, code, st, ok)
		}
	}
	if _, _, ok := UnitCode("مالك", "2"); ok {
		t.Error("مالك is not a station prefix")
	}
}
