package calls

import (
	"strings"
	"time"
)

const (
	StatusOpen   = "مفتوح"
	StatusClosed = "مغلق"

	CodeNetIn  = "دخول على الشبكة"
	CodeNetOut = "خروج من الشبكة"

	prefixPrepared = "تم تحضير "
	prefixArrived  = "تم وصول "
	prefixOpened   = "تم فتح النداء"
)

// Clock formats a moment the way the call log always has: HH:MM:SS and YYYY-MM-DD.
func Clock(t time.Time) (clock, date string) {
	return t.Format("15:04:05"), t.Format("2006-01-02")
}

// Isolate wraps a number run in LTR isolates so dates do not render reversed
// inside Arabic text (e.g. 2026-11-12 showing as 12-11-2026).
func Isolate(s string) string { return "\u2066" + s + "\u2069" }

func stamp(t time.Time) string {
	c, d := Clock(t)
	return " بتمام الساعة " + Isolate(c) + " بتاريخ " + Isolate(d)
}

func ReceiptLine(code string, t time.Time) string {
	return "تم استلام طلب رقم " + Isolate(code) + stamp(t)
}

func OpenedLine(t time.Time) string { return prefixOpened + stamp(t) }

func ClosedLine(t time.Time) string { return "تم إغلاق النداء" + stamp(t) }

// StationLines renders the prepared / arrived summary lines.
func StationLines(st []Station) []string {
	var prep, arr []string
	for _, s := range st {
		if s.Prepared {
			prep = append(prep, s.Name)
		}
		if s.Arrived {
			arr = append(arr, s.Name)
		}
	}
	var out []string
	if len(prep) > 0 {
		out = append(out, prefixPrepared+strings.Join(prep, "، "))
	}
	if len(arr) > 0 {
		out = append(out, prefixArrived+strings.Join(arr, "، "))
	}
	return out
}

// LogChange describes what happened in this save, for BuildLog.
type LogChange struct {
	IsNew       bool
	CodeChanged bool
	Code        string
	DefaultLog  string
	NowClosed   bool // status flipped to closed in this save
	Status      string
	Stations    []Station
	At          time.Time
}

// BuildLog takes the operator's text and appends the automatic lines.
// Station summary lines are always rebuilt from the toggles so they never duplicate.
func BuildLog(text string, ch LogChange) string {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		l = strings.TrimRight(l, " \t")
		if strings.HasPrefix(l, prefixPrepared) || strings.HasPrefix(l, prefixArrived) {
			continue
		}
		lines = append(lines, l)
	}
	body := strings.TrimSpace(strings.Join(lines, "\n"))
	add := func(l string) {
		if body == "" {
			body = l
		} else {
			body += "\n" + l
		}
	}
	if ch.CodeChanged && ch.DefaultLog != "" && !strings.Contains(body, ch.DefaultLog) {
		if body == "" {
			body = ch.DefaultLog
		} else {
			body = ch.DefaultLog + "\n" + body
		}
	}
	if ch.CodeChanged && ch.Code != "" {
		add(ReceiptLine(ch.Code, ch.At))
	}
	if ch.IsNew && ch.Status == StatusOpen && !strings.Contains(body, prefixOpened) {
		add(OpenedLine(ch.At))
	}
	if ch.NowClosed {
		add(ClosedLine(ch.At))
	}
	for _, l := range StationLines(ch.Stations) {
		add(l)
	}
	return body
}

// Quick is a one-tap log phrase. {c} caller, {r} requested, {time}, {date}.
type Quick struct {
	Label  string `json:"label"`
	Text   string `json:"text"`
	Code   string `json:"code,omitempty"`   // case code to set when empty
	Status string `json:"status,omitempty"` // status to set
}

var QuickPhrases = []Quick{
	{Label: "تجربة الجهاز", Text: "تجربة الجهاز من قبل {c} والتجربة:", Code: "تجربة جهاز"},
	{Label: "طلب رقم المجال الآخر", Text: "طلب {c} رقم المجال الآخر ل{r}", Code: "طلب"},
	{Label: "لم يستجب", Text: "لم يستجب {r} للنداء", Code: "لم يستجب"},
	{Label: "تأكيد الاستلام", Text: "أكد {r} استلام الطلب"},
	{Label: "طلب الحضور", Text: "طلب {c} حضور {r} في الموقع", Code: "طلب"},
	{Label: "يتم معالجة البلاغ", Text: "يتم معالجة البلاغ بتمام الساعة {time} بتاريخ {date}"},
	{Label: "تم معالجة البلاغ", Text: "تم معالجة البلاغ بتمام الساعة {time} بتاريخ {date}"},
	{Label: "توصيل", Text: "تم توصيل {c} مع {r} بتمام الساعة {time} بتاريخ {date}", Code: "توصيل"},
	{Label: "تعميم", Text: "تعميم بتمام الساعة {time} بتاريخ {date} والتفاصيل:"},
	{Label: "دخول الشبكة", Text: "دخل {c} الى الشبكة", Code: CodeNetIn, Status: StatusClosed},
	{Label: "خروج من الشبكة", Text: "خرج {c} من الشبكة", Code: CodeNetOut, Status: StatusClosed},
}
