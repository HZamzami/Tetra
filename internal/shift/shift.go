// Package shift maps a time of day to a station shift (وردية المحطة).
package shift

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type Shift struct {
	ID    int64
	Name  string
	Start int // minute of day, 0..1439
}

// Defaults are the station's three 8-hour shifts: 10–18, 18–02, 02–10.
var Defaults = []Shift{{Name: "صباحية", Start: 10 * 60}, {Name: "مسائية", Start: 18 * 60}, {Name: "ليلية", Start: 2 * 60}}

// For returns the shift containing minute m. Shifts wrap past midnight:
// a minute before the earliest start belongs to the latest-starting shift.
func For(shifts []Shift, m int) string { return Find(shifts, m).Name }

// Find returns the shift containing minute m (zero Shift when none).
func Find(shifts []Shift, m int) Shift {
	if len(shifts) == 0 {
		return Shift{}
	}
	s := append([]Shift(nil), shifts...)
	sort.Slice(s, func(i, j int) bool { return s[i].Start < s[j].Start })
	cur := s[len(s)-1]
	for _, sh := range s {
		if sh.Start <= m {
			cur = sh
		}
	}
	return cur
}

// ForClock parses "HH:MM" or "HH:MM:SS".
func ForClock(shifts []Shift, clock string) string { return FindClock(shifts, clock).Name }

func FindClock(shifts []Shift, clock string) Shift {
	m, err := ParseClock(clock)
	if err != nil {
		return Shift{}
	}
	return Find(shifts, m)
}

func ParseClock(clock string) (int, error) {
	parts := strings.Split(strings.TrimSpace(clock), ":")
	if len(parts) < 2 {
		return 0, fmt.Errorf("bad clock %q", clock)
	}
	h, err1 := strconv.Atoi(parts[0])
	mi, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || mi < 0 || mi > 59 {
		return 0, fmt.Errorf("bad clock %q", clock)
	}
	return h*60 + mi, nil
}

func FormatMinute(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }
