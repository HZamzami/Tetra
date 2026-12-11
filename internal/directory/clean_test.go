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
