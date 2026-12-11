package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/HZamzami/tetra/internal/auth"
	"github.com/HZamzami/tetra/internal/db/gen"
	views "github.com/HZamzami/tetra/web/templates"
)

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := auth.From(r.Context()); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	render(w, r, http.StatusOK, views.Login("", ""))
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.FormValue("username"))
	_, err := s.Auth.Login(r.Context(), username, r.FormValue("password"))
	if errors.Is(err, auth.ErrBadLogin) {
		render(w, r, http.StatusUnauthorized, views.Login(username, "اسم المستخدم أو كلمة المرور غير صحيحة"))
		return
	} else if err != nil {
		s.Log.Error("login", "err", err)
		http.Error(w, "خطأ في الخادم", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	_ = s.Auth.Logout(r.Context())
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) passwordPage(w http.ResponseWriter, r *http.Request) {
	sess := session(r)
	render(w, r, http.StatusOK, views.ChangePassword(sess, "", sess.User.MustChangePassword == 1))
}

func (s *Server) passwordSubmit(w http.ResponseWriter, r *http.Request) {
	sess := session(r)
	forced := sess.User.MustChangePassword == 1
	if _, err := s.Auth.Login(r.Context(), sess.User.Username, r.FormValue("current")); err != nil {
		render(w, r, http.StatusUnprocessableEntity, views.ChangePassword(sess, "كلمة المرور الحالية غير صحيحة", forced))
		return
	}
	nw := r.FormValue("new")
	if len([]rune(nw)) < 8 || nw == r.FormValue("current") {
		render(w, r, http.StatusUnprocessableEntity, views.ChangePassword(sess, "اختر كلمة مرور جديدة من ٨ أحرف على الأقل ومختلفة عن الحالية", forced))
		return
	}
	h, err := auth.HashPassword(nw)
	if err == nil {
		err = s.DB.Q.SetUserPassword(r.Context(), gen.SetUserPasswordParams{PasswordHash: h, MustChangePassword: 0, ID: sess.User.ID})
	}
	if err != nil {
		s.Log.Error("set password", "err", err)
		http.Error(w, "خطأ في الخادم", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) actingFor(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.FormValue("officer_id"), 10, 64)
	u, err := s.DB.RQ.GetUser(r.Context(), id)
	if err != nil || u.IsActive != 1 {
		toast(w, "error", "هذا الضابط غير متاح")
		w.WriteHeader(http.StatusOK)
		return
	}
	s.Auth.SetActingFor(r.Context(), id)
	if id == session(r).User.ID {
		toast(w, "info", "تكتب الآن باسمك")
	} else {
		toast(w, "warn", "تكتب الآن باسم "+u.DisplayName+". سيُسجَّل اسمك ككاتب.")
	}
	w.WriteHeader(http.StatusNoContent)
}
