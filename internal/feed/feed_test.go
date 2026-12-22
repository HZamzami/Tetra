package feed

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/HZamzami/tetra/internal/db"
)

const secret = "a-long-enough-reporting-password"

func serve(t *testing.T) func(path string, auth bool) (int, string) {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, display_name, password_hash, created_at) VALUES (1, 'u', 'ضابط', 'x', '2026-05-01 00:00:00')`,
		`INSERT OR IGNORE INTO call_types (code, name_ar, default_status) VALUES ('incident', 'بلاغ', 'open')`,
		`INSERT INTO shifts (name_ar, start_minute) SELECT * FROM (VALUES ('صباحية', 600), ('مسائية', 1080), ('ليلية', 120)) WHERE NOT EXISTS (SELECT 1 FROM shifts)`,
		// left open past its shift; closed inside its shift; closed a day later, after midnight; still open; time unknown
		`INSERT INTO calls (id, call_type_id, officer_user_id, writer_user_id, called_at, created_at, updated_at, status, closed_at, source) VALUES
		 (1, (SELECT id FROM call_types WHERE code='incident'), 1, 1, '2026-05-24 17:50:00', '2026-05-24 17:51:30', '2026-05-24 17:51:30', 'closed', '2026-05-24 18:20:00', 'app'),
		 (2, (SELECT id FROM call_types WHERE code='incident'), 1, 1, '2026-05-24 18:00:00', '2026-05-24 18:00:00', '2026-05-24 18:00:00', 'closed', '2026-05-25 01:59:00', 'app'),
		 (3, (SELECT id FROM call_types WHERE code='incident'), 1, 1, '2026-05-25 01:00:00', '2026-06-20 09:00:00', '2026-06-20 09:00:00', 'closed', '2026-05-27 01:00:00', 'import'),
		 (4, (SELECT id FROM call_types WHERE code='incident'), 1, 1, '2026-05-25 09:59:59', '2026-05-25 10:00:00', '2026-05-25 10:00:00', 'open', NULL, 'app'),
		 (5, (SELECT id FROM call_types WHERE code='incident'), 1, 1, '2026-05-26 12:00:00', '2026-05-26 12:00:00', '2026-05-26 12:00:00', 'closed', NULL, 'app')`,
		// deleted, so in no list; it stretches the calendar over several pages
		`INSERT INTO calls (id, call_type_id, officer_user_id, writer_user_id, called_at, created_at, updated_at, deleted_at) VALUES
		 (6, (SELECT id FROM call_types WHERE code='incident'), 1, 1, '2023-02-09 12:00:00', '2023-02-09 12:00:00', '2023-02-09 12:00:00', '2023-02-09 13:00:00')`,
	} {
		if _, err := d.W.Exec(q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	h := Handler(d.R, "/odata", secret, true, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return func(path string, auth bool) (int, string) {
		r := httptest.NewRequest(http.MethodGet, "https://tetra.example"+path, nil)
		if auth {
			r.SetBasicAuth(user, secret)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
}

func filter(s string) string { return "/odata/calls?$select=call_id&$filter=" + url.QueryEscape(s) }

func ids(t *testing.T, body string) []int64 {
	t.Helper()
	var v struct {
		Value []struct {
			ID int64 `json:"call_id"`
		} `json:"value"`
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	out := []int64{}
	for _, r := range v.Value {
		out = append(out, r.ID)
	}
	return out
}

func TestAccess(t *testing.T) {
	get := serve(t)
	if c, b := get("/odata/calls", false); c != http.StatusUnauthorized || strings.Contains(b, "call_id") {
		t.Errorf("without the password: %d %s", c, b)
	}
	for _, p := range []string{"", "short"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/odata", nil)
		r.SetBasicAuth(user, p)
		Handler(nil, "/odata", p, true, slog.New(slog.NewTextHandler(io.Discard, nil))).ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("password %q: feed should be off, got %d", p, w.Code)
		}
	}
}

func TestEverySetReads(t *testing.T) {
	get := serve(t)
	for _, s := range sets {
		c, b := get("/odata/"+s.name, true)
		if c != http.StatusOK || !json.Valid([]byte(b)) {
			t.Errorf("%s: %d %.300s", s.name, c, b)
		}
		for _, k := range s.key {
			if _, ok := s.col(k); !ok {
				t.Errorf("%s: key %s is not a column", s.name, k)
			}
		}
		for _, c := range s.cols {
			if strings.Contains(c.name, "phone") || c.name == "caller_name" || c.name == "detail" {
				t.Errorf("%s publishes %s", s.name, c.name)
			}
		}
	}
	if c, _ := get("/odata/users", true); c != http.StatusNotFound {
		t.Errorf("unknown set: %d", c)
	}
}

func TestMeasures(t *testing.T) {
	get := serve(t)
	_, b := get("/odata/calls?$select=call_id,call_date,call_time,closed_date,minutes_to_close,minutes_to_entry,was_open_at_shift_end,was_closed_within_day", true)
	for _, want := range []string{
		`{"call_id":1,"call_date":"2026-05-24","call_time":"17:50:00","closed_date":"2026-05-24","minutes_to_close":30,"minutes_to_entry":1.5,"was_open_at_shift_end":true,"was_closed_within_day":true}`,
		`"call_id":2,"call_date":"2026-05-24","call_time":"18:00:00","closed_date":"2026-05-25","minutes_to_close":479,"minutes_to_entry":0,"was_open_at_shift_end":false,"was_closed_within_day":true}`,
		`"minutes_to_close":2880,"minutes_to_entry":null,"was_open_at_shift_end":true,"was_closed_within_day":false}`,
		`"closed_date":null,"minutes_to_close":null,"minutes_to_entry":0,"was_open_at_shift_end":true,"was_closed_within_day":false}`,
		`"closed_date":null,"minutes_to_close":null,"minutes_to_entry":0,"was_open_at_shift_end":null,"was_closed_within_day":null}`,
	} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %s\nin %s", want, b)
		}
	}
}

func TestFilters(t *testing.T) {
	get := serve(t)
	for f, want := range map[string][]int64{
		"call_id eq 2": {2},
		"call_date ge 2026-05-25 and call_date lt 2026-05-26":  {3, 4},
		"call_time eq 18:00:00":                                {2},
		"closed_date eq null":                                  {4, 5},
		"closed_date ne null and not (call_id eq 1)":           {2, 3},
		"was_open_at_shift_end eq true or call_id eq 5":        {1, 3, 4, 5},
		"was_open_at_shift_end ne true":                        {2, 5},
		"minutes_to_close gt 30.5":                             {2, 3},
		"contains(status, 'ope')":                              {4},
		"startswith(tolower(status), 'clo') and call_id gt 2":  {3, 5},
		"month(call_date) eq 5 and day(call_date) eq 24":       {1, 2},
		"hour(call_time) lt 2":                                 {3},
		"status eq 'o''pen'":                                   {},
		"status eq ''' OR 1=1 --'":                             {},
		"(call_id eq 1 or call_id eq 2) and call_hour eq 18":   {2},
		"call_id eq 1 or call_id eq 2 and call_hour eq 100000": {1},
	} {
		c, b := get(filter(f), true)
		if c != http.StatusOK {
			t.Errorf("%s: %d %s", f, c, b)
			continue
		}
		if got := ids(t, b); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", f, got, want)
		}
	}
}

func TestRefuses(t *testing.T) {
	get := serve(t)
	for p, want := range map[string]int{
		filter("password_hash eq 'x'"):                                      http.StatusBadRequest,
		filter("call_id eq 1; DROP TABLE calls"):                            http.StatusBadRequest,
		filter("call_id eq"):                                                http.StatusBadRequest,
		filter("(call_id eq 1"):                                             http.StatusBadRequest,
		filter("call_id eq 1 2"):                                            http.StatusBadRequest,
		filter(strings.Repeat("(", 5000)):                                   http.StatusBadRequest,
		filter(strings.Repeat("not ", 5000) + "true"):                       http.StatusBadRequest,
		filter(strings.Repeat("trim(", 5000)):                               http.StatusBadRequest,
		filter("load_extension('x')"):                                       http.StatusNotImplemented,
		"/odata/calls?$select=phone":                                        http.StatusBadRequest,
		"/odata/calls?$orderby=" + url.QueryEscape("call_id; --"):           http.StatusBadRequest,
		"/odata/calls?$orderby=" + url.QueryEscape("(SELECT 1) desc"):       http.StatusBadRequest,
		"/odata/calls?$top=-5":                                              http.StatusBadRequest,
		"/odata/calls?$top=x":                                               http.StatusBadRequest,
		"/odata/calls?$expand=parties":                                      http.StatusNotImplemented,
		"/odata/calls?$apply=" + url.QueryEscape("aggregate(call_id with)"): http.StatusNotImplemented,
	} {
		if c, b := get(p, true); c != want {
			t.Errorf("%.90s: got %d, want %d (%.120s)", p, c, want, b)
		}
	}
}

func TestPagesAndCounts(t *testing.T) {
	get := serve(t)
	_, b := get("/odata/calls?$count=true&$top=2&$skip=1&$orderby="+url.QueryEscape("call_id desc")+"&$select=call_id", true)
	if !strings.Contains(b, `"@odata.count":5`) || !slices.Equal(ids(t, b), []int64{4, 3}) {
		t.Error(b)
	}
	if _, b := get("/odata/calls?$top=0", true); !strings.HasSuffix(b, `"value":[]}`) {
		t.Error(b)
	}
	if _, b := get("/odata/calls/$count", true); b != "5" {
		t.Error(b)
	}
}

// A long list comes in pages that together hold every row once, in one order.
func TestNextLinks(t *testing.T) {
	get := serve(t)
	for path, want := range map[string]int{
		"/odata/dates": 1203, "/odata/dates?$top=700": 700, "/odata/dates?$top=500": 500, "/odata/dates?$skip=3&$orderby=" + url.QueryEscape("date desc"): 1200,
	} {
		seen, pages := map[string]bool{}, 0
		for next := path; next != ""; pages++ {
			_, b := get(strings.TrimPrefix(next, "https://tetra.example"), true)
			var v struct {
				Next  string `json:"@odata.nextLink"`
				Value []struct{ Date string }
			}
			if err := json.Unmarshal([]byte(b), &v); err != nil {
				t.Fatal(err)
			}
			for _, r := range v.Value {
				if seen[r.Date] {
					t.Fatalf("%s: %s came twice", path, r.Date)
				}
				seen[r.Date] = true
			}
			next = v.Next
		}
		if len(seen) != want || pages != (want+pageRows-1)/pageRows {
			t.Errorf("%s: %d rows on %d pages, want %d", path, len(seen), pages, want)
		}
	}
}
