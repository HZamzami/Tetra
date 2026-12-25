package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/excel"
	"github.com/HZamzami/tetra/internal/places"
	"github.com/HZamzami/tetra/internal/realtime"
	"github.com/HZamzami/tetra/internal/shift"
	views "github.com/HZamzami/tetra/web/templates"
)

const deleteWindow = 15 * time.Minute

func (s *Server) console(w http.ResponseWriter, r *http.Request) {
	sess := session(r)
	officers, err := s.DB.RQ.ListActiveUsers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	render(w, r, http.StatusOK, views.Console(views.ConsoleVM{
		Session:  sess,
		Form:     s.newForm(r, officers),
		DirJSON:  views.DirJSON(s.Dir),
		Officers: officers,
		Shifts:   s.Dir.Shifts(),
	}))
}

func (s *Server) newForm(r *http.Request, officers []gen.User) views.FormVM {
	return views.FormVM{
		State:    views.NewState(s.Calls.Now(), session(r).ActingFor.ID),
		Officers: officers,
		Channels: s.Dir.Channels(),
		CanEdit:  true,
		UserID:   session(r).User.ID,
	}
}

func (s *Server) editForm(r *http.Request, f calls.Full) (views.FormVM, error) {
	officers, err := s.DB.RQ.ListActiveUsers(r.Context())
	if err != nil {
		return views.FormVM{}, err
	}
	officers = ensureOfficer(officers, f.OfficerUserID, f.OfficerName)
	audit, err := s.callAudit(r, f.ID)
	if err != nil {
		return views.FormVM{}, err
	}
	sess := session(r)
	canDel := sess.IsAdmin() || (f.WriterUserID == sess.User.ID && recent(f.CreatedAt, deleteWindow))
	return views.FormVM{
		State: s.withPlace(views.StateFromFull(f)), Officers: officers, Channels: s.Dir.Channels(),
		Call: &f, Audit: audit, CanEdit: true, CanDel: canDel, UserID: sess.User.ID,
	}, nil
}

// ensureOfficer keeps a deactivated officer selectable on their old calls.
func ensureOfficer(us []gen.User, id int64, name string) []gen.User {
	for _, u := range us {
		if u.ID == id {
			return us
		}
	}
	return append(us, gen.User{ID: id, DisplayName: name + " (غير نشط)"})
}

func (s *Server) callNew(w http.ResponseWriter, r *http.Request) {
	officers, err := s.DB.RQ.ListActiveUsers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	render(w, r, http.StatusOK, views.CallForm(s.newForm(r, officers)))
}

func (s *Server) callEdit(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	f, err := s.Calls.Get(r.Context(), id)
	if errors.Is(err, calls.ErrNotFound) {
		http.Error(w, "النداء غير موجود", http.StatusNotFound)
		return
	} else if err != nil {
		s.fail(w, err)
		return
	}
	vm, err := s.editForm(r, f)
	if err != nil {
		s.fail(w, err)
		return
	}
	render(w, r, http.StatusOK, views.CallForm(vm))
}

func (s *Server) callSave(w http.ResponseWriter, r *http.Request) {
	var st views.CallState
	if err := json.Unmarshal([]byte(r.FormValue("payload")), &st); err != nil {
		http.Error(w, "بيانات غير صالحة", http.StatusBadRequest)
		return
	}
	in := st.ToInput()
	in.ID = 0
	if idStr := r.PathValue("id"); idStr != "" {
		in.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}

	if in.ID != 0 && in.Status == st.Saved["status"] {
		// The status was not touched on this form: keep what a colleague may have
		// set since it was opened, so that saving a note does not reopen the call.
		if f, err := s.Calls.Get(r.Context(), in.ID); err == nil && f.Status != in.Status {
			in.Status, in.StatusAt = f.Status, ""
			if in.Outcome == "" {
				in.Outcome = f.Outcome
			}
		}
	}

	id, err := s.Calls.Save(r.Context(), actor(r), in)
	var fe calls.FieldErrors
	switch {
	case errors.As(err, &fe):
		officers, _ := s.DB.RQ.ListActiveUsers(r.Context())
		back := s.withPlace(views.StateFromInput(in))
		back.Manual, back.Live = st.Manual, st.Live
		vm := views.FormVM{State: back, Errors: fe, Officers: officers, Channels: s.Dir.Channels(), CanEdit: true, UserID: session(r).User.ID}
		if in.ID != 0 {
			if f, gerr := s.Calls.Get(r.Context(), in.ID); gerr == nil {
				if evm, eerr := s.editForm(r, f); eerr == nil {
					state := vm.State
					state.Events, state.Saved = evm.State.Events, evm.State.Saved
					evm.State, evm.Errors = state, fe
					vm = evm
				}
			}
		}
		toast(w, "error", "راجع الحقول المظللة باللون الأحمر")
		render(w, r, http.StatusUnprocessableEntity, views.CallForm(vm))
		return
	case errors.Is(err, calls.ErrNotFound):
		http.Error(w, "النداء غير موجود", http.StatusNotFound)
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	s.Hub.Publish(realtime.EventCalls)

	if in.ID == 0 {
		officers, _ := s.DB.RQ.ListActiveUsers(r.Context())
		vm := s.newForm(r, officers)
		vm.State.Type = in.Type
		toast(w, "ok", fmt.Sprintf("تم حفظ النداء رقم %d", id))
		render(w, r, http.StatusOK, views.CallForm(vm))
		return
	}
	f, err := s.Calls.Get(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	vm, err := s.editForm(r, f)
	if err != nil {
		s.fail(w, err)
		return
	}
	toast(w, "ok", fmt.Sprintf("تم حفظ التعديلات على النداء رقم %d", id))
	render(w, r, http.StatusOK, views.CallForm(vm))
}

// callStatus closes a call from the open list, or takes that back. It answers
// with a toast only: the lists refresh by themselves and the form is left alone.
func (s *Server) callStatus(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	dup, _ := strconv.ParseInt(r.FormValue("duplicate_of"), 10, 64)
	status, outcome := calls.StatusOpen, ""
	switch r.FormValue("status") {
	case calls.StatusClosed:
		status, outcome = calls.StatusClosed, r.FormValue("outcome")
	case calls.StatusInProgress:
		status = calls.StatusInProgress
	}
	was, err := s.Calls.SetStatus(r.Context(), actor(r), id, status, outcome, dup)
	var fe calls.FieldErrors
	switch {
	case errors.As(err, &fe):
		why := fe[slices.Min(slices.Collect(maps.Keys(fe)))]
		toast(w, "error", fmt.Sprintf("لم يُغلق النداء رقم %d: %s. افتحه وأكمله ثم أغلقه", id, why))
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	case errors.Is(err, calls.ErrNotFound):
		http.Error(w, "النداء غير موجود", http.StatusNotFound)
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	s.Hub.Publish(realtime.EventCalls)
	switch {
	case was == status:
		toast(w, "info", fmt.Sprintf("سبق أن تغيّر النداء رقم %d", id))
	case status != calls.StatusClosed:
		toast(w, "ok", fmt.Sprintf("أُعيد فتح النداء رقم %d", id))
	default:
		msg := fmt.Sprintf("أُغلق النداء رقم %d", id)
		if l := calls.OutcomeLabel(outcome); l != "" {
			msg += ": " + l
		}
		toastUndo(w, "ok", msg, &statusUndo{ID: id, Status: was})
	}
	w.WriteHeader(http.StatusNoContent)
}

// withPlace attaches the picked place's display data to the form state.
func (s *Server) withPlace(st views.CallState) views.CallState {
	if st.PlaceID != 0 {
		if p, ok := s.Calls.Places().Get(st.PlaceID); ok {
			st.Place = &p
		}
	}
	return st
}

// placeSearch answers the location picker: JSON, best matches first.
func (s *Server) placeSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	hits := s.Calls.Places().Search(q.Get("q"), q.Get("loc"), 12)
	if hits == nil {
		hits = []places.Entry{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(hits)
}

// callGeo stores coordinates entered on the print card.
func (s *Server) callGeo(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	lat, err1 := strconv.ParseFloat(r.FormValue("lat"), 64)
	lng, err2 := strconv.ParseFloat(r.FormValue("lng"), 64)
	if err1 != nil || err2 != nil {
		http.Error(w, "إحداثيات غير صحيحة", http.StatusUnprocessableEntity)
		return
	}
	if err := s.Calls.SetGeo(r.Context(), id, lat, lng); err != nil {
		http.Error(w, "إحداثيات غير صحيحة", http.StatusUnprocessableEntity)
		return
	}
	toast(w, "ok", "تم حفظ الإحداثيات")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) callDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	f, err := s.Calls.Get(r.Context(), id)
	if errors.Is(err, calls.ErrNotFound) {
		http.Error(w, "النداء غير موجود", http.StatusNotFound)
		return
	} else if err != nil {
		s.fail(w, err)
		return
	}
	sess := session(r)
	if !sess.IsAdmin() && (f.WriterUserID != sess.User.ID || !recent(f.CreatedAt, deleteWindow)) {
		http.Error(w, "الحذف متاح للمشرف أو لكاتب النداء خلال ١٥ دقيقة من إنشائه", http.StatusForbidden)
		return
	}
	if err := s.Calls.Delete(r.Context(), actor(r), id); err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(realtime.EventCalls)
	officers, _ := s.DB.RQ.ListActiveUsers(r.Context())
	toast(w, "ok", fmt.Sprintf("تم حذف النداء رقم %d", id))
	render(w, r, http.StatusOK, views.CallForm(s.newForm(r, officers)))
}

func (s *Server) callDuplicate(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	f, err := s.Calls.Get(r.Context(), id)
	if err != nil {
		http.Error(w, "النداء غير موجود", http.StatusNotFound)
		return
	}
	officers, _ := s.DB.RQ.ListActiveUsers(r.Context())
	vm := s.newForm(r, officers)
	old := views.StateFromFull(f)
	vm.State.Type, vm.State.Channel, vm.State.CallerCode, vm.State.Requested = old.Type, old.Channel, old.CallerCode, old.Requested
	vm.State.Responses = make([]string, len(old.Requested))
	for i := range vm.State.Responses {
		vm.State.Responses[i] = "pending"
	}
	vm.State.CaseCode, vm.State.Level, vm.State.Location, vm.State.Site = old.CaseCode, old.Level, old.Location, old.Site
	vm.State.PlaceID, vm.State.Place = old.PlaceID, s.withPlace(old).Place
	for _, st := range old.Stations {
		vm.State.Stations = append(vm.State.Stations, views.StationState{Name: st.Name, Source: st.Source, Units: []views.UnitState{}})
	}
	toast(w, "info", fmt.Sprintf("نداء جديد منسوخ من رقم %d — راجع البيانات ثم احفظ", id))
	render(w, r, http.StatusOK, views.CallForm(vm))
}

func (s *Server) callCard(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	f, err := s.Calls.Get(r.Context(), id)
	if err != nil {
		http.Error(w, "النداء غير موجود", http.StatusNotFound)
		return
	}
	audit, _ := s.callAudit(r, id)
	render(w, r, http.StatusOK, views.Card(f, audit))
}

func (s *Server) callList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tab := r.URL.Query().Get("tab")
	counts, units, err := s.counts(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if tab == "units" {
		render(w, r, http.StatusOK, views.UnitBoard(units, counts))
		return
	}
	status := "active"
	if tab == "closed" {
		status = calls.StatusClosed
	}
	officer, _ := strconv.ParseInt(r.URL.Query().Get("officer"), 10, 64)
	rows, err := s.Calls.List(ctx, calls.ListFilter{Status: status, Type: r.URL.Query().Get("type"), OfficerID: officer, Q: r.URL.Query().Get("q"), Limit: 300})
	if err != nil {
		s.fail(w, err)
		return
	}
	now := s.Calls.Now()
	render(w, r, http.StatusOK, views.CallList(rows, counts, clock.TS(now.Add(-8*time.Second)), clock.TS(shift.StartedAt(s.Dir.Shifts(), now.In(clock.Loc)))))
}

// callSimilar lists open calls that may be the same incident as the one on the form.
func (s *Server) callSimilar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, _ := strconv.ParseInt(q.Get("id"), 10, 64)
	place, _ := strconv.ParseInt(q.Get("place"), 10, 64)
	groups, err := s.Calls.Similar(r.Context(), id, place, q.Get("code"), q.Get("caller"))
	if err != nil {
		s.fail(w, err)
		return
	}
	render(w, r, http.StatusOK, views.SimilarCalls(groups))
}

// counts returns badge numbers and the unit board (latest status per call-sign, 24h).
func (s *Server) counts(r *http.Request) (map[string]int64, []views.UnitEntry, error) {
	ctx := r.Context()
	out := map[string]int64{}
	byStatus, err := s.DB.RQ.CountCallsByStatus(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, c := range byStatus {
		if c.Status == "closed" {
			out["closed"] += c.N
		} else {
			out["open"] += c.N
		}
	}
	board, err := s.Calls.UnitBoard(ctx, 24*time.Hour)
	if err != nil {
		return nil, nil, err
	}
	now := s.Calls.Now()
	var entries []views.UnitEntry
	for _, u := range board {
		e := views.UnitEntry{Code: u.Code, Name: u.Name, Dept: u.Dept, Key: u.Key, Status: u.Status}
		if t, err := clock.Parse(u.Since); err == nil {
			e.Ago = ago(now.Sub(t))
		}
		if u.Key == "available" {
			out["units"]++
		}
		entries = append(entries, e)
	}
	order := map[string]int{"available": 0, "prayer": 1, "rest": 2, "radio_down": 3, "off_net": 4}
	sort.SliceStable(entries, func(i, j int) bool { return order[entries[i].Key] < order[entries[j].Key] })
	return out, entries, nil
}

// callAudit returns a call's audit trail in the shared row shape.
func (s *Server) callAudit(r *http.Request, id int64) ([]gen.ListAuditRow, error) {
	rows, err := s.DB.RQ.ListCallAudit(r.Context(), &id)
	out := make([]gen.ListAuditRow, len(rows))
	for i, x := range rows {
		out[i] = gen.ListAuditRow(x)
	}
	return out, err
}

func recent(ts string, d time.Duration) bool {
	t, err := clock.Parse(ts)
	return err == nil && time.Since(t) < d
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "الآن"
	case d < time.Hour:
		return fmt.Sprintf("منذ %d د", int(d.Minutes()))
	default:
		return fmt.Sprintf("منذ %d س", int(d.Hours()))
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()

	ch := s.Hub.Subscribe()
	defer s.Hub.Unsubscribe(ch)
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
		case ev := <-ch:
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %d\n\n", ev, time.Now().Unix())
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}

func (s *Server) exportXLSX(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	today := s.Calls.Now().Format("2006-01-02")
	from, to := q.Get("from"), q.Get("to")
	if _, err := time.Parse("2006-01-02", from); err != nil {
		from = today
	}
	if _, err := time.Parse("2006-01-02", to); err != nil {
		to = today
	}
	rows, err := s.Calls.List(r.Context(), calls.ListFilter{Status: q.Get("status"), Type: q.Get("type"), DateFrom: from, DateTo: to, Limit: 1_000_000, WithLog: true})
	if err != nil {
		s.fail(w, err)
		return
	}
	// oldest first, like the legacy sheet
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="calls_%s_%s.xlsx"`, from, to))
	if err := excel.Export(w, rows); err != nil {
		s.Log.Error("export", "err", err)
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.Log.Error("handler", "err", err)
	http.Error(w, "حدث خطأ في الخادم", http.StatusInternalServerError)
}
