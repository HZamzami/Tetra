package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"tetra/internal/calls"
	"tetra/internal/clock"
	"tetra/internal/db/gen"
	"tetra/internal/excel"
	"tetra/internal/realtime"
	views "tetra/web/templates"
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
		State: views.StateFromFull(f), Officers: officers, Channels: s.Dir.Channels(),
		Call: &f, Audit: audit, CanEdit: true, CanDel: canDel,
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
	in := calls.Input{
		Date: st.Date, Time: st.Time, OfficerID: st.OfficerID, Channel: st.Channel, CallerCode: st.CallerCode,
		Requested: st.Requested, CaseCode: st.CaseCode, Level: st.Level, Location: st.Location, Log: st.Log,
		Notes: st.Notes, Status: st.Status, MalikRef: st.MalikRef, StartedAt: st.StartedAt,
	}
	if idStr := r.PathValue("id"); idStr != "" {
		in.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	for _, x := range st.Stations {
		in.Stations = append(in.Stations, calls.Station{Name: x.Name, Prepared: x.Prepared, Arrived: x.Arrived, Source: x.Source})
	}

	id, err := s.Calls.Save(r.Context(), actor(r), in)
	var fe calls.FieldErrors
	switch {
	case errors.As(err, &fe):
		officers, _ := s.DB.RQ.ListActiveUsers(r.Context())
		vm := views.FormVM{State: views.StateFromInput(in), Errors: fe, Officers: officers, Channels: s.Dir.Channels(), CanEdit: true}
		if in.ID != 0 {
			if f, gerr := s.Calls.Get(r.Context(), in.ID); gerr == nil {
				if evm, eerr := s.editForm(r, f); eerr == nil {
					evm.State, evm.Errors = vm.State, fe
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
		toast(w, "ok", fmt.Sprintf("تم حفظ النداء رقم %d", id))
		render(w, r, http.StatusOK, views.CallForm(s.newForm(r, officers)))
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
	if !sess.IsAdmin() && !(f.WriterUserID == sess.User.ID && recent(f.CreatedAt, deleteWindow)) {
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
	vm.State.Channel, vm.State.CallerCode, vm.State.Requested = old.Channel, old.CallerCode, old.Requested
	vm.State.CaseCode, vm.State.Level, vm.State.Location = old.CaseCode, old.Level, old.Location
	for _, st := range old.Stations {
		vm.State.Stations = append(vm.State.Stations, views.StationState{Name: st.Name, Source: st.Source})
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
	counts, entries, err := s.counts(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if tab == "net" {
		render(w, r, http.StatusOK, views.NetworkBoard(entries, counts))
		return
	}
	status := calls.StatusOpen
	if tab == "closed" {
		status = calls.StatusClosed
	}
	officer, _ := strconv.ParseInt(r.URL.Query().Get("officer"), 10, 64)
	rows, err := s.Calls.List(ctx, calls.ListFilter{Status: status, OfficerID: officer, Q: r.URL.Query().Get("q"), Limit: 300})
	if err != nil {
		s.fail(w, err)
		return
	}
	render(w, r, http.StatusOK, views.CallList(rows, counts, clock.TS(s.Calls.Now().Add(-8*time.Second))))
}

// counts returns badge numbers and the network board entries (last 24h).
func (s *Server) counts(r *http.Request) (map[string]int64, []views.NetEntry, error) {
	ctx := r.Context()
	out := map[string]int64{}
	byStatus, err := s.DB.RQ.CountCallsByStatus(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, c := range byStatus {
		if c.Status == "open" {
			out["open"] = c.N
		} else {
			out["closed"] = c.N
		}
	}
	now := s.Calls.Now()
	evs, err := s.DB.RQ.ListNetworkEvents(ctx, gen.ListNetworkEventsParams{
		CodeIn: calls.CodeNetIn, CodeOut: calls.CodeNetOut, Since: clock.TS(now.Add(-24 * time.Hour)),
	})
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	var entries []views.NetEntry
	for _, e := range evs { // newest first: first event per caller wins
		if e.CallerCode == "" || seen[e.CallerCode] {
			continue
		}
		seen[e.CallerCode] = true
		in := e.CaseCode == calls.CodeNetIn
		if in {
			out["net"]++
		}
		ent := views.NetEntry{Code: e.CallerCode, Name: e.CallerName, Dept: e.CallerDept, In: in}
		if t, err := clock.Parse(e.CalledAt); err == nil {
			ent.Ago = ago(now.Sub(t))
			ent.Clock = e.CalledAt[11:16]
		}
		entries = append(entries, ent)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].In && !entries[j].In })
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
			fmt.Fprint(w, ": ping\n\n")
		case ev := <-ch:
			fmt.Fprintf(w, "event: %s\ndata: %d\n\n", ev, time.Now().Unix())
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
	rows, err := s.Calls.List(r.Context(), calls.ListFilter{Status: q.Get("status"), DateFrom: from, DateTo: to, Limit: 1_000_000})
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
