package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/HZamzami/tetra/internal/calls"
	views "github.com/HZamzami/tetra/web/templates"
)

// mapPage is the wall screen: the Mashaer at night, and a light for each open call.
func (s *Server) mapPage(w http.ResponseWriter, r *http.Request) {
	chart := s.Calls.Places().Chart()
	render(w, r, http.StatusOK, views.Map(views.MapVM{Session: session(r), Chart: chart, DirJSON: views.MapDirJSON(s.Dir, chart)}))
}

// mapCall is one open call as the wall screen draws it.
type mapCall struct {
	ID    int64    `json:"id"`
	Type  string   `json:"type"`
	Code  string   `json:"code"`
	What  string   `json:"what"`
	Place string   `json:"place"`
	Who   string   `json:"who"`
	At    string   `json:"at"`
	X     *float64 `json:"x"` // null when there is nowhere to put a light
	Y     *float64 `json:"y"`
	Near  bool     `json:"near"` // the block, not the place itself
}

type mapState struct {
	Calls []mapCall `json:"calls"`
	Ended []int64   `json:"ended"` // of those the screen had: closed, not deleted
}

const mapHadMost = 300 // calls a screen may ask about at once; more than it can show

// mapCalls lists the open calls, oldest first. "had" is the ones the screen is
// showing, so that it can tell a call that was closed from one that was deleted.
func (s *Server) mapCalls(w http.ResponseWriter, r *http.Request) {
	open, err := s.Calls.List(r.Context(), calls.ListFilter{Status: "active", Limit: 300})
	if err != nil {
		s.fail(w, err)
		return
	}
	chart, here := s.Calls.Places().Chart(), map[int64]bool{}
	st := mapState{Calls: make([]mapCall, 0, len(open)), Ended: []int64{}}
	for i := len(open) - 1; i >= 0; i-- {
		c := open[i]
		here[c.ID] = true
		m := mapCall{ID: c.ID, Type: c.Type, Code: c.CaseCode, What: c.CaseDesc, Place: views.CallWhere(c), Who: c.CallerCode, At: c.CalledAt}
		if m.What == "" {
			m.What = c.TypeName
		}
		var place int64
		if c.PlaceID != nil {
			place = *c.PlaceID
		}
		if p, ok := chart.Spot(c.Lat, c.Lng, place); ok {
			m.X, m.Y, m.Near = &p.X, &p.Y, p.Near
		}
		st.Calls = append(st.Calls, m)
	}
	had := strings.Split(r.URL.Query().Get("had"), ",")
	for _, v := range had[:min(len(had), mapHadMost)] {
		id, _ := strconv.ParseInt(v, 10, 64)
		if id == 0 || here[id] {
			continue
		}
		c, err := s.Calls.Get(r.Context(), id)
		if errors.Is(err, calls.ErrNotFound) {
			continue
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		if c.Status == calls.StatusClosed {
			st.Ended = append(st.Ended, id)
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(st)
}
