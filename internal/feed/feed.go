// Package feed serves the reporting views as a read-only OData v4 service, the
// protocol Power BI and Excel read natively: no driver, no copied files, and
// every column arrives with its type.
//
// Phone numbers, callers' names and free text are left out on purpose. Date and
// time are separate columns: a combined one carries a UTC offset, and Power BI's
// online refresh would shift it.
package feed

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

// MinPassword is the shortest password that switches the feed on. It is the
// only secret guarding the data, so it must be long enough not to be guessed.
const MinPassword = 24

const user = "powerbi"

type kind int

const (
	text kind = iota
	integer
	decimal
	boolean
	date
	clock
)

var edm = map[kind]string{text: "Edm.String", integer: "Edm.Int64", decimal: "Edm.Double", boolean: "Edm.Boolean", date: "Edm.Date", clock: "Edm.TimeOfDay"}

type column struct {
	name string
	kind kind
	expr string // SQL; empty means the column of the same name
}

type set struct {
	name string
	from string
	key  []string
	cols []column
}

func (s *set) col(name string) (column, bool) {
	for _, c := range s.cols {
		if c.name == name {
			return c, true
		}
	}
	return column{}, false
}

// onDate and onTime split a stored timestamp.
func onDate(name, expr string) column { return column{name, date, "substr(" + expr + ", 1, 10)"} }
func onTime(name, expr string) column { return column{name, clock, "substr(" + expr + ", 12, 8)"} }

func cols(k kind, names ...string) []column {
	out := make([]column, len(names))
	for i, n := range names {
		out[i] = column{name: n, kind: k}
	}
	return out
}

func join(parts ...[]column) []column {
	var out []column
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var sets = []*set{
	{
		name: "calls", from: "v_calls JOIN v_call_measures USING (call_id)", key: []string{"call_id"},
		cols: join(
			cols(integer, "call_id"),
			[]column{onDate("call_date", "called_at"), onTime("call_time", "called_at")},
			cols(integer, "call_hour"),
			cols(text, "shift", "call_type", "code", "code_description", "category", "initial_code"),
			cols(boolean, "was_escalated"),
			cols(text, "risk_level"),
			cols(integer, "risk_severity"),
			cols(text, "status", "status_ar", "outcome_ar", "location", "zone", "block", "place_kind_ar", "place"),
			cols(decimal, "latitude", "longitude"),
			cols(text, "caller_code", "caller_department", "main_party_code"),
			cols(integer, "parties_count", "no_response_count", "stations_count", "stations_prepared", "stations_arrived", "agencies_count"),
			[]column{onDate("closed_date", "closed_at"), onTime("closed_time", "closed_at")},
			cols(decimal, "minutes_to_first_arrival", "minutes_to_close", "minutes_to_entry"),
			cols(boolean, "was_closed_within_day", "was_open_at_shift_end"),
			cols(text, "channel", "officer", "malik_ref"),
			cols(integer, "duplicate_of", "place_id", "code_id"),
			cols(text, "source"),
		),
	},
	{
		name: "call_stations", from: "v_call_stations", key: []string{"call_id", "station_id"},
		cols: join(cols(integer, "call_id", "station_id"), cols(text, "station"), cols(boolean, "is_prepared", "is_arrived"),
			cols(decimal, "minutes_to_prepare", "minutes_to_arrive"), cols(integer, "units_count")),
	},
	{
		name: "call_parties", from: "v_call_parties", key: []string{"call_id", "pos"},
		cols: join(cols(integer, "call_id", "pos"), cols(boolean, "is_main"), cols(text, "contact_code", "department", "response", "response_ar"),
			cols(decimal, "minutes_to_respond")),
	},
	{
		name: "call_events", from: "v_call_events", key: []string{"event_id"},
		cols: join(cols(integer, "event_id", "call_id"), []column{{"event_date", date, ""}, onTime("event_time", "at")},
			cols(text, "kind", "station"), cols(decimal, "minutes_since_call"), cols(boolean, "is_time_known")),
	},
	{
		name: "places", from: "v_places", key: []string{"place_id"},
		cols: join(cols(integer, "place_id"), cols(text, "location", "zone", "block", "kind_ar", "label", "code"), cols(boolean, "is_developed"),
			cols(decimal, "latitude", "longitude"), cols(text, "coord_quality"), cols(boolean, "is_active")),
	},
	{
		name: "codes", from: "v_codes", key: []string{"code_id"},
		cols: join(cols(integer, "code_id"), cols(text, "code", "description", "call_type", "category"), cols(boolean, "is_active")),
	},
	{
		name: "dates", from: "v_dates", key: []string{"date"},
		cols: join(cols(date, "date"), cols(integer, "year", "month", "day_of_month", "weekday"), cols(text, "weekday_ar")),
	},
}

func find(name string) *set {
	for _, s := range sets {
		if s.name == name {
			return s
		}
	}
	return nil
}

// Handler serves the feed under prefix ("/odata"). An empty or short password
// leaves it off, and the address then answers 404 like any unknown page.
func Handler(db *sql.DB, prefix, password string, https bool, log *slog.Logger) http.Handler {
	if len(password) < MinPassword {
		if password != "" {
			log.Warn("reporting feed is off: BI_PASSWORD is too short", "min", MinPassword)
		}
		return http.NotFoundHandler()
	}
	want := sha256.Sum256([]byte(user + ":" + password))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		got := sha256.Sum256([]byte(u + ":" + p))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Tetra", charset="UTF-8"`)
			fail(w, http.StatusUnauthorized, "sign in with the reporting account")
			return
		}
		scheme := "http"
		if https {
			scheme = "https"
		}
		root := scheme + "://" + r.Host + prefix + "/"
		w.Header().Set("OData-Version", "4.0")
		w.Header().Set("Cache-Control", "no-store")
		switch path := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/"); path {
		case "":
			serviceDocument(w, root)
		case "$metadata":
			metadata(w)
		default:
			name, rest, _ := strings.Cut(path, "/")
			s := find(name)
			if s == nil || (rest != "" && rest != "$count") {
				fail(w, http.StatusNotFound, "no such resource: "+path)
				return
			}
			if err := s.serve(w, r, db, root, rest == "$count"); err != nil {
				var bad badQuery
				if errors.As(err, &bad) {
					fail(w, bad.status, bad.msg)
					return
				}
				log.Error("feed", "set", s.name, "err", err)
				fail(w, http.StatusInternalServerError, "could not read "+s.name)
			}
		}
	})
}

func fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json;odata.metadata=minimal")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": strconv.Itoa(status), "message": msg}})
}

func serviceDocument(w http.ResponseWriter, root string) {
	type entry struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
		URL  string `json:"url"`
	}
	list := make([]entry, len(sets))
	for i, s := range sets {
		list[i] = entry{s.name, "EntitySet", s.name}
	}
	w.Header().Set("Content-Type", "application/json;odata.metadata=minimal")
	_ = json.NewEncoder(w).Encode(struct {
		Context string  `json:"@odata.context"`
		Value   []entry `json:"value"`
	}{root + "$metadata", list})
}

func metadata(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/xml")
	var b strings.Builder
	b.WriteString(xml.Header + `<edmx:Edmx Version="4.0" xmlns:edmx="http://docs.oasis-open.org/odata/ns/edmx"><edmx:DataServices><Schema Namespace="Tetra" xmlns="http://docs.oasis-open.org/odata/ns/edm">`)
	for _, s := range sets {
		fmt.Fprintf(&b, `<EntityType Name="%s"><Key>`, s.name)
		for _, k := range s.key {
			fmt.Fprintf(&b, `<PropertyRef Name="%s"/>`, k)
		}
		b.WriteString(`</Key>`)
		for _, c := range s.cols {
			fmt.Fprintf(&b, `<Property Name="%s" Type="%s"`, c.name, edm[c.kind])
			if s.isKey(c.name) {
				b.WriteString(` Nullable="false"`)
			}
			b.WriteString(`/>`)
		}
		b.WriteString(`</EntityType>`)
	}
	b.WriteString(`<EntityContainer Name="Container">`)
	for _, s := range sets {
		fmt.Fprintf(&b, `<EntitySet Name="%[1]s" EntityType="Tetra.%[1]s"/>`, s.name)
	}
	b.WriteString(`</EntityContainer></Schema></edmx:DataServices></edmx:Edmx>`)
	_, _ = w.Write([]byte(b.String()))
}

func (s *set) isKey(name string) bool {
	for _, k := range s.key {
		if k == name {
			return true
		}
	}
	return false
}

func (s *set) serve(w http.ResponseWriter, r *http.Request, db *sql.DB, root string, countOnly bool) error {
	q, err := s.parse(r.URL.Query())
	if err != nil {
		return err
	}
	base := make([]string, len(s.cols))
	for i, c := range s.cols {
		base[i] = c.name
		if c.expr != "" {
			base[i] = c.expr + " AS " + c.name
		}
	}
	from := " FROM (SELECT " + strings.Join(base, ", ") + " FROM " + s.from + ")" + q.where
	var total int64
	if countOnly || q.count {
		if err := db.QueryRowContext(r.Context(), "SELECT count(*)"+from, q.args...).Scan(&total); err != nil {
			return err
		}
	}
	if countOnly {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = fmt.Fprint(w, total)
		return nil
	}
	names := make([]string, len(q.cols))
	for i, c := range q.cols {
		names[i] = c.name
	}
	//nolint:gosec // column names come from the set's own list; values are bound
	rows, err := db.QueryContext(r.Context(), "SELECT "+strings.Join(names, ", ")+from+q.order+fmt.Sprintf(" LIMIT %d OFFSET %d", q.limit+1, q.offset), q.args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	// A page is small, so it is built whole: if a row fails, the reader gets an
	// error and never part of the data.
	out := new(bytes.Buffer)
	ctx := root + "$metadata#" + s.name
	if q.selected {
		ctx += "(" + strings.Join(names, ",") + ")"
	}
	fmt.Fprintf(out, `{"@odata.context":%s`, quote(ctx))
	if q.count {
		fmt.Fprintf(out, `,"@odata.count":%d`, total)
	}
	out.WriteString(`,"value":[`)
	vals, ptrs := make([]any, len(q.cols)), make([]any, len(q.cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	n, more := int64(0), false
	for ; rows.Next(); n++ {
		if n == q.limit {
			more = q.top < 0 || q.sent+n < q.top
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if n > 0 {
			out.WriteByte(',')
		}
		out.WriteByte('{')
		for i, c := range q.cols {
			if i > 0 {
				out.WriteByte(',')
			}
			fmt.Fprintf(out, `"%s":%s`, c.name, value(c.kind, vals[i]))
		}
		out.WriteByte('}')
	}
	if err := rows.Err(); err != nil {
		return err
	}
	out.WriteByte(']')
	if more {
		next := r.URL.Query()
		next.Set("$skiptoken", strconv.FormatInt(q.sent+n, 10))
		fmt.Fprintf(out, `,"@odata.nextLink":%s`, quote(root+s.name+"?"+next.Encode()))
	}
	out.WriteByte('}')
	w.Header().Set("Content-Type", "application/json;odata.metadata=minimal")
	_, _ = out.WriteTo(w)
	return nil
}

func value(k kind, v any) string {
	if v == nil {
		return "null"
	}
	switch k {
	case boolean:
		if n, ok := v.(int64); ok {
			return strconv.FormatBool(n != 0)
		}
	case integer:
		if n, ok := v.(int64); ok {
			return strconv.FormatInt(n, 10)
		}
	case decimal:
		switch n := v.(type) {
		case float64:
			return strconv.FormatFloat(n, 'f', -1, 64)
		case int64:
			return strconv.FormatInt(n, 10)
		}
	case date, clock:
		if s, _ := v.(string); s == "" {
			return "null"
		}
	}
	return quote(fmt.Sprint(v))
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
