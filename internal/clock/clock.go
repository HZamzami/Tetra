// Package clock is the single source of time formatting: every timestamp in the
// database is 'YYYY-MM-DD HH:MM:SS' in Asia/Riyadh local time.
package clock

import "time"

const Layout = "2006-01-02 15:04:05"

// Loc falls back to a fixed UTC+3 zone if tzdata is missing (Riyadh has no DST).
var Loc = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Riyadh"); err == nil {
		return l
	}
	return time.FixedZone("AST", 3*3600)
}()

func Now() time.Time { return time.Now().In(Loc) }

func TS(t time.Time) string { return t.In(Loc).Format(Layout) }

func NowTS() string { return TS(Now()) }

// Parse reads a stored timestamp.
func Parse(s string) (time.Time, error) { return time.ParseInLocation(Layout, s, Loc) }

// Ptr returns a pointer to TS(t).
func Ptr(t time.Time) *string { s := TS(t); return &s }
