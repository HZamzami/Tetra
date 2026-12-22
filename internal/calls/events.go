package calls

import (
	"strings"
	"time"
)

const (
	StatusOpen       = "مفتوح"
	StatusInProgress = "قيد المعالجة"
	StatusClosed     = "مغلق"
)

// Statuses in display order.
var Statuses = []string{StatusOpen, StatusInProgress, StatusClosed}

// Outcome is how a closed incident ended (calls.outcome).
type Outcome struct{ Code, Label string }

// Outcomes in display order.
var Outcomes = []Outcome{
	{"resolved", "تمت المعالجة"},
	{"false_alarm", "بلاغ غير صحيح"},
	{"referred_external", "أحيل لجهة خارجية"},
	{"duplicate", "بلاغ مكرر"},
	{"no_action", "لا يتطلب إجراء"},
}

// OutcomeLabel returns the Arabic label of an outcome code ("" when unknown).
func OutcomeLabel(code string) string {
	for _, o := range Outcomes {
		if o.Code == code {
			return o.Label
		}
	}
	return ""
}

// Event is one structured log entry.
type Event struct {
	ID          int64  `json:"id"`
	At          string `json:"at"` // only its place in the log when TimeKnown is false
	TimeKnown   bool   `json:"known"`
	Kind        string `json:"kind"`
	UserID      int64  `json:"userId"`
	UserName    string `json:"user"`
	ContactCode string `json:"contact,omitempty"`
	Station     string `json:"station,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Text        string `json:"text"`
}

// EventText renders an event as the Arabic sentence ops is used to.
func EventText(kind, contact, station, detail string) string {
	switch kind {
	case "received":
		return "تم استلام النداء " + detail
	case "acknowledged":
		return "تم تأكيد الاستلام"
	case "in_progress":
		return "يتم معالجة البلاغ"
	case "closed":
		if detail != "" {
			return "تم إغلاق النداء — " + detail
		}
		return "تم إغلاق النداء"
	case "reopened":
		return "تمت إعادة فتح النداء"
	case "party_responded":
		return "أكد " + contact + " استلام النداء"
	case "party_no_response":
		return "لم يستجب " + contact + " للنداء"
	case "station_prepared":
		if contact != "" {
			return "تم تحضير " + contact + " (" + station + ")"
		}
		return "تم تحضير " + station
	case "station_arrived":
		if contact != "" {
			return "تم وصول " + contact + " (" + station + ")"
		}
		return "تم وصول " + station
	case "code_changed":
		return "تغيرت الحالة: " + detail
	case "risk_changed":
		return "تغير مستوى الخطورة: " + detail
	}
	return detail
}

// RenderLog turns events into the legacy one-line-per-entry text (Excel / print).
func RenderLog(evs []Event) string {
	var b strings.Builder
	for i, e := range evs {
		if i > 0 {
			b.WriteByte('\n')
		}
		if e.TimeKnown && len(e.At) >= 19 {
			b.WriteString(e.At[11:19])
			b.WriteString(" ")
		}
		b.WriteString(e.Text)
	}
	return b.String()
}

// Clock formats a moment as HH:MM:SS and YYYY-MM-DD.
func Clock(t time.Time) (clock, date string) { return t.Format("15:04:05"), t.Format("2006-01-02") }
