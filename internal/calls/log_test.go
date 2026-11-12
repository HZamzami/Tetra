package calls

import (
	"strings"
	"testing"
	"time"
)

var at = time.Date(2026, 6, 4, 14, 5, 9, 0, time.UTC)

func TestBuildLogNewOpenCall(t *testing.T) {
	got := BuildLog("المتصل أفاد بوجود دخان", LogChange{
		IsNew: true, CodeChanged: true, Code: "9.1", Status: StatusOpen, At: at,
		Stations: []Station{{Name: "أمن", Prepared: true}, {Name: "عين", Prepared: true, Arrived: true}},
	})
	t1, d1 := Isolate("14:05:09"), Isolate("2026-06-04")
	want := strings.Join([]string{
		"المتصل أفاد بوجود دخان",
		"تم استلام طلب رقم " + Isolate("9.1") + " بتمام الساعة " + t1 + " بتاريخ " + d1,
		"تم فتح النداء بتمام الساعة " + t1 + " بتاريخ " + d1,
		"تم تحضير أمن، عين",
		"تم وصول عين",
	}, "\n")
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestBuildLogRebuildsStationLinesAndDoesNotReopen(t *testing.T) {
	prev := "سطر\nتم فتح النداء بتمام الساعة 10:00:00 بتاريخ 2026-06-04\nتم تحضير أمن\nتم وصول أمن"
	got := BuildLog(prev, LogChange{Status: StatusOpen, At: at,
		Stations: []Station{{Name: "أمن", Prepared: true}}})
	if strings.Count(got, "تم فتح النداء") != 1 {
		t.Errorf("opened line duplicated:\n%s", got)
	}
	if strings.Contains(got, "تم وصول") {
		t.Errorf("arrived line should be gone:\n%s", got)
	}
	if !strings.HasSuffix(got, "تم تحضير أمن") {
		t.Errorf("prepared line missing:\n%s", got)
	}
}

func TestBuildLogCloseAndDefaultText(t *testing.T) {
	got := BuildLog("", LogChange{CodeChanged: true, Code: "تعميم 001", DefaultLog: "على جميع العاملين", NowClosed: true, Status: StatusClosed, At: at})
	lines := strings.Split(got, "\n")
	if lines[0] != "على جميع العاملين" {
		t.Errorf("default text should lead: %q", lines[0])
	}
	if !strings.HasPrefix(lines[len(lines)-1], "تم إغلاق النداء") {
		t.Errorf("closing line missing: %q", got)
	}
}
