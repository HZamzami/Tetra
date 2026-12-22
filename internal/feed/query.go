package feed

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type badQuery struct {
	status int
	msg    string
}

func (e badQuery) Error() string { return e.msg }

func bad(format string, a ...any) error {
	return badQuery{http.StatusBadRequest, fmt.Sprintf(format, a...)}
}

func unsupported(what string) error {
	return badQuery{http.StatusNotImplemented, what + " is not supported"}
}

type query struct {
	cols            []column
	selected, count bool
	where, order    string
	args            []any
	limit, offset   int64 // of this page; one more row is read to see whether another follows
	sent, top       int64 // rows sent on earlier pages; $top, or -1
}

// parse turns the query options Power BI sends into SQL. Column names come only
// from the set's own list and values are always bound, never spliced.
func (s *set) parse(v url.Values) (query, error) {
	q := query{cols: s.cols}
	top, skip := int64(-1), int64(0)
	var sent int64
	for name, vals := range v {
		if !strings.HasPrefix(name, "$") {
			continue
		}
		val := strings.TrimSpace(vals[0])
		var err error
		switch name {
		case "$select":
			if val == "" || val == "*" {
				continue
			}
			q.cols, q.selected = nil, true
			for n := range strings.SplitSeq(val, ",") {
				c, ok := s.col(strings.TrimSpace(n))
				if !ok {
					return q, bad("no column %q in %s", n, s.name)
				}
				q.cols = append(q.cols, c)
			}
		case "$filter":
			p := parser{set: s, toks: lex(val)}
			var sql string
			if sql, err = p.parse(); err != nil {
				return q, err
			}
			q.where, q.args = " WHERE "+sql, p.args
		case "$orderby":
			var by []string
			for part := range strings.SplitSeq(val, ",") {
				f := strings.Fields(part)
				if len(f) == 0 || len(f) > 2 || (len(f) == 2 && f[1] != "asc" && f[1] != "desc") {
					return q, bad("bad $orderby %q", part)
				}
				if _, ok := s.col(f[0]); !ok {
					return q, bad("no column %q in %s", f[0], s.name)
				}
				by = append(by, strings.Join(f, " "))
			}
			q.order = " ORDER BY " + strings.Join(by, ", ")
		case "$top":
			top, err = strconv.ParseInt(val, 10, 64)
		case "$skip":
			skip, err = strconv.ParseInt(val, 10, 64)
		case "$skiptoken": // ours, from a nextLink
			sent, err = strconv.ParseInt(val, 10, 64)
		case "$count":
			q.count, err = strconv.ParseBool(val)
		case "$format":
			if val != "json" && !strings.HasPrefix(val, "application/json") {
				return q, unsupported("$format=" + val)
			}
		default:
			return q, unsupported(name)
		}
		if err != nil || top < -1 || skip < 0 || sent < 0 {
			return q, bad("bad %s %q", name, val)
		}
	}
	if q.order == "" { // a stable order, so $skip pages neither repeat nor miss rows
		q.order = " ORDER BY " + strings.Join(s.key, ", ")
	} else {
		q.order += ", " + strings.Join(s.key, ", ")
	}
	q.top, q.sent, q.offset, q.limit = top, sent, skip+sent, pageRows
	if top >= 0 {
		q.limit = min(q.limit, max(top-sent, 0))
	}
	return q, nil
}

var (
	token   = regexp.MustCompile(`^(?:'(?:[^']|'')*'|\d{4}-\d{2}-\d{2}|\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|[A-Za-z_][A-Za-z0-9_]*|[(),])`)
	compare = map[string]string{"eq": "IS", "ne": "IS NOT", "gt": ">", "ge": ">=", "lt": "<", "le": "<="}
	funcs   = map[string]struct {
		sql  string
		args int
	}{
		"contains":   {"(instr(%s, %s) > 0)", 2},
		"startswith": {"(instr(%s, %s) = 1)", 2},
		"tolower":    {"lower(%s)", 1},
		"toupper":    {"upper(%s)", 1},
		"trim":       {"trim(%s)", 1},
		"length":     {"length(%s)", 1},
		"year":       {"CAST(substr(%s, 1, 4) AS INTEGER)", 1},
		"month":      {"CAST(substr(%s, 6, 2) AS INTEGER)", 1},
		"day":        {"CAST(substr(%s, 9, 2) AS INTEGER)", 1},
		"hour":       {"CAST(substr(%s, 1, 2) AS INTEGER)", 1},
		"minute":     {"CAST(substr(%s, 4, 2) AS INTEGER)", 1},
	}
)

const maxDepth = 60

// pageRows keeps one answer under 1 MB, the default limit of Microsoft's OData
// reader. Longer lists continue at @odata.nextLink.
const pageRows = 500

// lex splits a $filter; an unreadable character becomes a token no rule accepts.
func lex(s string) []string {
	var out []string
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		t := token.FindString(s)
		if t == "" {
			return append(out, "\x00"+s)
		}
		out, s = append(out, t), s[len(t):]
	}
	return out
}

type parser struct {
	set   *set
	toks  []string
	args  []any
	depth int
}

func (p *parser) peek() string {
	if len(p.toks) == 0 {
		return ""
	}
	return p.toks[0]
}

func (p *parser) next() string {
	t := p.peek()
	if t != "" {
		p.toks = p.toks[1:]
	}
	return t
}

func (p *parser) want(t string) error {
	if got := p.next(); got != t {
		return bad("$filter: expected %q, found %q", t, got)
	}
	return nil
}

func (p *parser) parse() (string, error) {
	sql, err := p.or()
	if err == nil && p.peek() != "" {
		err = bad("$filter: did not expect %q", p.peek())
	}
	return sql, err
}

func (p *parser) or() (string, error)  { return p.chain("or", p.and) }
func (p *parser) and() (string, error) { return p.chain("and", p.not) }

func (p *parser) chain(word string, part func() (string, error)) (string, error) {
	sql, err := part()
	for err == nil && p.peek() == word {
		p.next()
		var more string
		more, err = part()
		sql = "(" + sql + " " + strings.ToUpper(word) + " " + more + ")"
	}
	return sql, err
}

func (p *parser) not() (string, error) {
	if p.peek() != "not" {
		return p.comparison()
	}
	if p.depth++; p.depth > maxDepth {
		return "", bad("$filter is nested too deeply")
	}
	defer func() { p.depth-- }()
	p.next()
	sql, err := p.not()
	return "(NOT " + sql + ")", err
}

func (p *parser) comparison() (string, error) {
	left, err := p.operand()
	if err != nil {
		return "", err
	}
	op, ok := compare[p.peek()]
	if !ok {
		return left, nil
	}
	p.next()
	right, err := p.operand()
	return "(" + left + " " + op + " " + right + ")", err
}

func (p *parser) bind(v any) string {
	p.args = append(p.args, v)
	return "?"
}

func (p *parser) operand() (string, error) {
	t := p.next()
	switch {
	case t == "":
		return "", bad("$filter ends too early")
	case t == "(":
		if p.depth++; p.depth > maxDepth {
			return "", bad("$filter is nested too deeply")
		}
		defer func() { p.depth-- }()
		sql, err := p.or()
		if err != nil {
			return "", err
		}
		return sql, p.want(")")
	case t == "null":
		return "NULL", nil
	case t == "true":
		return "1", nil
	case t == "false":
		return "0", nil
	case t[0] == '\'':
		return p.bind(strings.ReplaceAll(t[1:len(t)-1], "''", "'")), nil
	case len(t) == 10 && t[4] == '-':
		return p.bind(t), nil
	case len(t) >= 5 && t[2] == ':':
		if len(t) == 5 {
			t += ":00"
		}
		return p.bind(t[:8]), nil
	case t[0] == '-' || (t[0] >= '0' && t[0] <= '9'):
		if n, err := strconv.ParseInt(t, 10, 64); err == nil {
			return p.bind(n), nil
		}
		f, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return "", bad("$filter: bad number %q", t)
		}
		return p.bind(f), nil
	}
	if p.peek() == "(" {
		return p.call(t)
	}
	if c, ok := p.set.col(t); ok {
		return c.name, nil
	}
	return "", bad("$filter: did not expect %q", strings.TrimPrefix(t, "\x00"))
}

func (p *parser) call(name string) (string, error) {
	f, ok := funcs[name]
	if !ok {
		return "", unsupported("the function " + name)
	}
	if p.depth++; p.depth > maxDepth {
		return "", bad("$filter is nested too deeply")
	}
	defer func() { p.depth-- }()
	p.next()
	args := make([]any, f.args)
	for i := range args {
		if i > 0 {
			if err := p.want(","); err != nil {
				return "", err
			}
		}
		a, err := p.operand()
		if err != nil {
			return "", err
		}
		args[i] = a
	}
	return fmt.Sprintf(f.sql, args...), p.want(")")
}
