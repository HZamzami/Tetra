package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HZamzami/tetra/internal/auth"
	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db/gen"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/excel"
	"github.com/HZamzami/tetra/internal/realtime"
	"github.com/HZamzami/tetra/internal/shift"
	views "github.com/HZamzami/tetra/web/templates"
)

func (s *Server) page(r *http.Request, active string) views.AdminPage {
	ctx := r.Context()
	return views.AdminPage{
		Session: session(r), Active: active,
		Flash: s.Auth.SM.PopString(ctx, "flash"), Error: s.Auth.SM.PopString(ctx, "flash_err"),
	}
}

func (s *Server) back(w http.ResponseWriter, r *http.Request, to, flash string, err error) {
	if err != nil {
		msg := "تعذّر الحفظ"
		if strings.Contains(err.Error(), "UNIQUE") {
			msg = "هذه القيمة موجودة مسبقاً"
		}
		s.Log.Warn("admin action", "err", err, "path", r.URL.Path)
		s.Auth.SM.Put(r.Context(), "flash_err", msg)
	} else if flash != "" {
		s.Auth.SM.Put(r.Context(), "flash", flash)
	}
	http.Redirect(w, r, to, http.StatusSeeOther) //nolint:gosec // callers pass local /admin paths only
}

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func checked(r *http.Request, k string) int64 {
	if r.FormValue(k) != "" {
		return 1
	}
	return 0
}

func (s *Server) reloadDir(r *http.Request) {
	if err := s.Dir.Reload(r.Context()); err != nil {
		s.Log.Error("directory reload", "err", err)
	}
}

// ── Users ──
func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.DB.RQ.ListUsers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	render(w, r, http.StatusOK, views.AdminUsers(s.page(r, "users"), users))
}

func (s *Server) contactID(code string) *int64 {
	if c, ok := s.Dir.Contact(code); ok {
		return &c.ID
	}
	return nil
}

func (s *Server) adminUserCreate(w http.ResponseWriter, r *http.Request) {
	pw := r.FormValue("password")
	if len([]rune(pw)) < 8 {
		s.back(w, r, "/admin/users", "", fmt.Errorf("short password"))
		return
	}
	h, err := auth.HashPassword(pw)
	if err == nil {
		_, err = s.DB.Q.CreateUser(r.Context(), gen.CreateUserParams{
			Username: strings.TrimSpace(r.FormValue("username")), DisplayName: directory.CleanText(r.FormValue("display_name")),
			PasswordHash: h, Role: role(r.FormValue("role")), CreatedAt: clock.NowTS(),
		})
	}
	s.back(w, r, "/admin/users", "تمت إضافة المستخدم", err)
}

func (s *Server) adminUserUpdate(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	active := checked(r, "active")
	if id == session(r).User.ID && (active == 0 || role(r.FormValue("role")) != auth.RoleAdmin) {
		s.back(w, r, "/admin/users", "", fmt.Errorf("لا يمكنك إلغاء صلاحيتك أو تعطيل حسابك"))
		return
	}
	err := s.DB.Q.UpdateUser(r.Context(), gen.UpdateUserParams{
		DisplayName: directory.CleanText(r.FormValue("display_name")), Role: role(r.FormValue("role")),
		ContactID: s.contactID(r.FormValue("contact_code")), IsActive: active, ID: id,
	})
	s.back(w, r, "/admin/users", "تم حفظ المستخدم", err)
}

func (s *Server) adminUserPassword(w http.ResponseWriter, r *http.Request) {
	pw := r.FormValue("password")
	if len([]rune(pw)) < 8 {
		s.back(w, r, "/admin/users", "", fmt.Errorf("short password"))
		return
	}
	h, err := auth.HashPassword(pw)
	if err == nil {
		err = s.DB.Q.SetUserPassword(r.Context(), gen.SetUserPasswordParams{PasswordHash: h, ID: pathID(r)})
	}
	s.back(w, r, "/admin/users", "تم تعيين كلمة المرور", err)
}

func role(v string) string {
	if v == auth.RoleAdmin {
		return auth.RoleAdmin
	}
	return auth.RoleOperator
}

// ── Contacts ──
func (s *Server) adminContacts(w http.ResponseWriter, r *http.Request) {
	all := s.Dir.AllContacts()
	q := directory.CleanText(r.URL.Query().Get("q"))
	onlyFix := r.URL.Query().Get("fix") != ""
	var out []directory.Contact
	fix := 0
	for _, c := range all {
		if c.PhoneIssue != "" {
			fix++
		}
		if onlyFix && c.PhoneIssue == "" {
			continue
		}
		if q != "" && !strings.Contains(c.Code+" "+c.Name+" "+c.Department+" "+c.Phone, q) {
			continue
		}
		out = append(out, c)
	}
	render(w, r, http.StatusOK, views.AdminContacts(s.page(r, "contacts"), out, q, onlyFix, fix))
}

type contactForm struct {
	code, name, dept, phone, issue string
}

func readContact(r *http.Request) contactForm {
	phone, problem := directory.CleanPhone(r.FormValue("phone"))
	return contactForm{
		code: directory.CleanCode(r.FormValue("code")), name: directory.CleanText(r.FormValue("name")),
		dept: directory.CleanText(r.FormValue("department")), phone: phone, issue: problem,
	}
}

func deptID(ctx context.Context, q *gen.Queries, name string) (*int64, error) {
	if name == "" {
		return nil, nil
	}
	id, err := q.UpsertDepartment(ctx, name)
	return &id, err
}

func (s *Server) adminContactCreate(w http.ResponseWriter, r *http.Request) {
	f := readContact(r)
	now := clock.NowTS()
	err := s.DB.Tx(r.Context(), func(q *gen.Queries) error {
		dep, err := deptID(r.Context(), q, f.dept)
		if err != nil {
			return err
		}
		st := s.homeStation(r, q, f.code)
		_, err = q.CreateContact(r.Context(), gen.CreateContactParams{
			Code: f.code, Name: f.name, DepartmentID: dep, StationID: st, OrgType: "internal", Phone: f.phone, PhoneIssue: f.issue,
			IsActive: 1, Sort: 100000, CreatedAt: now, UpdatedAt: now,
		})
		return err
	})
	s.reloadDir(r)
	s.back(w, r, "/admin/contacts", "تمت إضافة "+f.code, err)
}

func (s *Server) adminContactUpdate(w http.ResponseWriter, r *http.Request) {
	f := readContact(r)
	err := s.DB.Tx(r.Context(), func(q *gen.Queries) error {
		dep, err := deptID(r.Context(), q, f.dept)
		if err != nil {
			return err
		}
		org, orgName, st := "internal", "", s.homeStation(r, q, f.code)
		for _, c := range s.Dir.AllContacts() {
			if c.ID == pathID(r) {
				org, orgName = c.OrgType, c.Organization
				if c.StationID != nil {
					st = c.StationID
				}
			}
		}
		return q.UpdateContact(r.Context(), gen.UpdateContactParams{
			Code: f.code, Name: f.name, DepartmentID: dep, StationID: st, OrgType: org, Organization: orgName,
			Phone: f.phone, PhoneIssue: f.issue, IsActive: checked(r, "active"), UpdatedAt: clock.NowTS(), ID: pathID(r),
		})
	})
	s.reloadDir(r)
	ret := "/admin/contacts"
	if ref := r.Referer(); strings.Contains(ref, "/admin/contacts?") {
		ret = ref[strings.Index(ref, "/admin/contacts?"):]
	}
	s.back(w, r, ret, "تم حفظ "+f.code, err)
}

// homeStation derives a call-sign's station from its prefix (سلامة 3 → محطة سلامة).
func (s *Server) homeStation(r *http.Request, q *gen.Queries, code string) *int64 {
	cs := []directory.SeedContact{{Code: code}}
	directory.Classify(cs)
	if cs[0].Station == "" {
		return nil
	}
	id, err := q.UpsertStation(r.Context(), cs[0].Station)
	if err != nil {
		return nil
	}
	return &id
}

// Contacts referenced by calls are deactivated instead of deleted (history stays intact).
func (s *Server) adminContactDelete(w http.ResponseWriter, r *http.Request) {
	msg := "تم حذف الرمز"
	err := s.DB.Q.DeleteContact(r.Context(), pathID(r))
	if err != nil && strings.Contains(err.Error(), "FOREIGN KEY") {
		err = s.DB.Q.DeactivateContact(r.Context(), gen.DeactivateContactParams{UpdatedAt: clock.NowTS(), ID: pathID(r)})
		msg = "الرمز مستخدم في نداءات سابقة، فتم إيقافه بدلاً من حذفه"
	}
	s.reloadDir(r)
	s.back(w, r, "/admin/contacts", msg, err)
}

// ── Case codes ──
func (s *Server) adminCodes(w http.ResponseWriter, r *http.Request) {
	render(w, r, http.StatusOK, views.AdminCodes(s.page(r, "codes"), s.Dir.AllCodes(), s.Dir.CallTypes()))
}

func readCode(r *http.Request) directory.CaseCodeInput {
	return directory.CaseCodeInput{
		CallType: r.FormValue("call_type"), Category: r.FormValue("category"), Key: r.FormValue("key"),
		Code: r.FormValue("code"), Description: r.FormValue("description"),
		RiskText: r.FormValue("risk_options"), DefaultText: strings.TrimSpace(r.FormValue("default_log")),
		Stations: map[string]string{"منى": r.FormValue("st_mina"), "مزدلفة": r.FormValue("st_muzdalifa"), "عرفات": r.FormValue("st_arafat")},
		Active:   r.FormValue("active") != "",
	}
}

func (s *Server) saveCode(w http.ResponseWriter, r *http.Request, id int64) {
	in := readCode(r)
	in.Sort = directory.SortFor(s.Dir.AllCodes(), in.CallType, in.Code)
	err := s.DB.Tx(r.Context(), func(q *gen.Queries) error {
		locs, err := directory.LocationIDs(r.Context(), q)
		if err != nil {
			return err
		}
		types, err := directory.CallTypeIDs(r.Context(), q)
		if err != nil {
			return err
		}
		_, err = directory.SaveCaseCode(r.Context(), q, id, in, types, locs)
		return err
	})
	s.reloadDir(r)
	s.back(w, r, "/admin/codes", "تم حفظ الرمز "+strings.TrimSpace(in.Code), err)
}

func (s *Server) adminCodeCreate(w http.ResponseWriter, r *http.Request) { s.saveCode(w, r, 0) }
func (s *Server) adminCodeUpdate(w http.ResponseWriter, r *http.Request) { s.saveCode(w, r, pathID(r)) }

func (s *Server) adminCodeDelete(w http.ResponseWriter, r *http.Request) {
	msg := "تم حذف الرمز"
	err := s.DB.Q.DeleteCode(r.Context(), pathID(r))
	if err != nil && strings.Contains(err.Error(), "FOREIGN KEY") {
		err = s.DB.Q.DeactivateCode(r.Context(), pathID(r))
		msg = "الرمز مستخدم في نداءات سابقة، فتم إيقافه بدلاً من حذفه"
	}
	s.reloadDir(r)
	s.back(w, r, "/admin/codes", msg, err)
}

// ── Channels & shifts ──
func (s *Server) adminSettings(w http.ResponseWriter, r *http.Request) {
	render(w, r, http.StatusOK, views.AdminSettings(s.page(r, "settings"), s.Dir.ChannelRows(), s.Dir.Shifts()))
}

func (s *Server) adminChannelCreate(w http.ResponseWriter, r *http.Request) {
	_, err := s.DB.Q.CreateChannel(r.Context(), gen.CreateChannelParams{Name: directory.CleanText(r.FormValue("name")), Sort: 1000})
	s.reloadDir(r)
	s.back(w, r, "/admin/settings", "تمت إضافة القناة", err)
}

func (s *Server) adminChannelToggle(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	active := int64(1)
	for _, c := range s.Dir.ChannelRows() {
		if c.ID == id && c.IsActive == 1 {
			active = 0
		}
	}
	err := s.DB.Q.SetChannelActive(r.Context(), gen.SetChannelActiveParams{IsActive: active, ID: id})
	s.reloadDir(r)
	s.back(w, r, "/admin/settings", "تم تحديث القناة", err)
}

// Shifts are edited in place (calls reference them).
func (s *Server) adminShifts(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.back(w, r, "/admin/settings", "", err)
		return
	}
	names, starts := r.PostForm["name"], r.PostForm["start"]
	cur := s.Dir.Shifts()
	err := s.DB.Tx(r.Context(), func(q *gen.Queries) error {
		// park starts out of the way first so the UNIQUE(start_minute) swap can't collide
		for i, sh := range cur {
			if err := q.UpdateShift(r.Context(), gen.UpdateShiftParams{NameAr: sh.Name, StartMinute: int64(1400 + i), ID: sh.ID}); err != nil {
				return err
			}
		}
		for i := range names {
			if i >= len(starts) {
				break
			}
			m, err := shift.ParseClock(starts[i])
			name := directory.CleanText(names[i])
			if err != nil || name == "" {
				return fmt.Errorf("وقت أو اسم غير صحيح")
			}
			if i < len(cur) {
				if err := q.UpdateShift(r.Context(), gen.UpdateShiftParams{NameAr: name, StartMinute: int64(m), ID: cur[i].ID}); err != nil {
					return err
				}
			} else if err := q.CreateShift(r.Context(), gen.CreateShiftParams{NameAr: name, StartMinute: int64(m)}); err != nil {
				return err
			}
		}
		return nil
	})
	s.reloadDir(r)
	s.back(w, r, "/admin/settings", "تم حفظ الورديات", err)
}

func (s *Server) adminAudit(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.RQ.ListAudit(r.Context(), 500)
	if err != nil {
		s.fail(w, err)
		return
	}
	render(w, r, http.StatusOK, views.AdminAudit(s.page(r, "audit"), rows))
}

// ── Excel import (preview → commit) ──
func (s *Server) adminImport(w http.ResponseWriter, r *http.Request) {
	render(w, r, http.StatusOK, views.AdminImport(s.page(r, "import"), nil))
}

func (s *Server) adminImportPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	f, _, err := r.FormFile("file")
	if err != nil {
		s.back(w, r, "/admin/import", "", fmt.Errorf("اختر ملف Excel"))
		return
	}
	defer func() { _ = f.Close() }()
	recs, err := excel.Read(f)
	if err != nil {
		p := s.page(r, "import")
		p.Error = err.Error()
		render(w, r, http.StatusUnprocessableEntity, views.AdminImport(p, nil))
		return
	}
	prev := &views.ImportPreview{Total: len(recs)}
	var valid []excel.Record
	for _, rec := range recs {
		if _, problem := importRow(rec); problem != "" {
			prev.Errors = append(prev.Errors, fmt.Sprintf("صف %d: %s", rec.Line, problem))
			continue
		}
		valid = append(valid, rec)
		if len(prev.Sample) < 8 {
			prev.Sample = append(prev.Sample, []string{rec.Get("التاريخ"), rec.Get("الوقت"), rec.Get("رمز طالب الخدمة"),
				rec.Get("رمز المطلوب"), rec.Get("رمز الحالة"), rec.Get("ضابط المحطة")})
		}
	}
	prev.Valid = len(valid)
	if len(prev.Errors) > 200 {
		prev.Errors = append(prev.Errors[:200], fmt.Sprintf("… و%d مشكلة أخرى", len(prev.Errors)-200))
	}
	b := make([]byte, 12)
	rand.Read(b)
	prev.Token = hex.EncodeToString(b)
	s.importMu.Lock()
	if s.imports == nil {
		s.imports = map[string]pendingImport{}
	}
	for k, v := range s.imports {
		if time.Now().After(v.expires) {
			delete(s.imports, k)
		}
	}
	s.imports[prev.Token] = pendingImport{records: valid, expires: time.Now().Add(15 * time.Minute)}
	s.importMu.Unlock()
	render(w, r, http.StatusOK, views.AdminImport(s.page(r, "import"), prev))
}

func (s *Server) adminImportCommit(w http.ResponseWriter, r *http.Request) {
	s.importMu.Lock()
	p, ok := s.imports[r.FormValue("token")]
	delete(s.imports, r.FormValue("token"))
	s.importMu.Unlock()
	if !ok || time.Now().After(p.expires) {
		s.back(w, r, "/admin/import", "", fmt.Errorf("انتهت صلاحية المعاينة، ارفع الملف مرة أخرى"))
		return
	}
	users := map[string]int64{}
	if us, err := s.DB.RQ.ListUsers(r.Context()); err == nil {
		for _, u := range us {
			users[u.DisplayName] = u.ID
		}
	}
	n := 0
	err := s.DB.Tx(r.Context(), func(q *gen.Queries) error {
		for _, rec := range p.records {
			row, problem := importRow(rec)
			if problem != "" {
				continue
			}
			if _, err := s.Calls.Import(r.Context(), q, actor(r), users, row); err != nil {
				return fmt.Errorf("صف %d: %w", rec.Line, err)
			}
			n++
		}
		return nil
	})
	msg := fmt.Sprintf("تم استيراد %d نداء", n)
	if err == nil {
		// Read place / responders / outcome out of the old log text (fills empty fields only).
		if rep, eerr := s.Calls.EnrichLegacy(r.Context(), true); eerr != nil {
			s.Log.Warn("enrich imported calls", "err", eerr)
		} else {
			msg += fmt.Sprintf(" — استُخرج الموقع لـ %d والمستجيبون لـ %d", rep.Filled["place"], rep.Filled["stations"])
		}
		s.Hub.Publish(realtime.EventCalls)
	}
	s.back(w, r, "/admin/import", msg, err)
}

// importRow maps one legacy spreadsheet row (header names as in the old sheet).
func importRow(rec excel.Record) (calls.ImportRow, string) {
	date, ok := excel.ParseDate(rec.Get("التاريخ", "Date", "date"))
	if !ok {
		date, ok = excel.ParseDate(rec.Get("التاريخ والوقت"))
	}
	if !ok {
		return calls.ImportRow{}, "التاريخ مفقود أو غير مفهوم"
	}
	tm, ok := excel.ParseTime(rec.Get("الوقت", "Time", "time"))
	if !ok {
		tm = "00:00:00"
	}
	row := calls.ImportRow{
		LegacyID: rec.Get("ID"), Date: date, Time: tm, Officer: rec.Get("ضابط المحطة", "officer"),
		Writer: rec.Get("الكاتب", "مدخل", "writer"), Channel: rec.Get("القناة المستخدمة", "channel"),
		CallerCode: rec.Get("رمز طالب الخدمة", "callerCode"), Requested: rec.Get("رمز المطلوب", "reqCode"),
		CaseCode: rec.Get("رمز الحالة", "caseCode"), Level: rec.Get("المستوى", "level"),
		Location: rec.Get("المشعر", "indicator"), Log: rec.Get("وصف النداء", "callDesc"), Notes: rec.Get("ملاحظات", "notes"),
		Status: rec.Get("حالة_البلاغ", "status"), MalikRef: rec.Get("رقم بلاغ مالك", "malikID"),
	}
	if at, ok := excel.ParseDateTime(rec.Get("ناريخ اغلاق البلاغ")); ok {
		row.ClosedAt = at
	}
	if d := rec.Get("مدة المكالمة (ثانية)"); d != "" {
		if n, err := strconv.ParseFloat(d, 64); err == nil && n >= 0 {
			v := int64(n)
			row.DurationSec = &v
		}
	}
	return row, ""
}
