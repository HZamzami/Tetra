// Package auth handles accounts, sessions and the "acting for" officer.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"golang.org/x/crypto/bcrypt"

	"github.com/HZamzami/tetra/internal/clock"
	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/db/gen"
)

const (
	RoleOperator = "operator"
	RoleAdmin    = "admin"

	keyUser   = "uid"
	keyActing = "acting"
)

var ErrBadLogin = errors.New("bad username or password")

type Auth struct {
	SM *scs.SessionManager
	db *db.DB
}

func New(d *db.DB, store scs.Store, secure bool) *Auth {
	sm := scs.New()
	sm.Store = store
	sm.Lifetime = 14 * time.Hour // longer than one shift
	sm.IdleTimeout = 4 * time.Hour
	sm.Cookie.Name = "tetra_session"
	sm.Cookie.HttpOnly = true
	sm.Cookie.SameSite = http.SameSiteLaxMode
	sm.Cookie.Secure = secure
	sm.Cookie.Persist = true
	return &Auth{SM: sm, db: d}
}

func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

// dummyHash keeps timing similar when the username does not exist.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("tetra-dummy"), bcrypt.DefaultCost)

func (a *Auth) Login(ctx context.Context, username, pw string) (gen.User, error) {
	u, err := a.db.RQ.GetUserByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw)) // equalise timing
		return gen.User{}, ErrBadLogin
	} else if err != nil {
		return gen.User{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(pw)) != nil || u.IsActive != 1 {
		return gen.User{}, ErrBadLogin
	}
	if err := a.SM.RenewToken(ctx); err != nil {
		return gen.User{}, err
	}
	a.SM.Put(ctx, keyUser, u.ID)
	a.SM.Remove(ctx, keyActing)
	return u, nil
}

func (a *Auth) Logout(ctx context.Context) error { return a.SM.Destroy(ctx) }

func (a *Auth) SetActingFor(ctx context.Context, officerID int64) {
	a.SM.Put(ctx, keyActing, officerID)
}

type ctxKey struct{}

// Session is the request's authenticated user plus the officer they act for.
type Session struct {
	User      gen.User
	ActingFor gen.User // equals User unless switched
}

func (s Session) IsAdmin() bool { return s.User.Role == RoleAdmin }

func From(ctx context.Context) (Session, bool) {
	s, ok := ctx.Value(ctxKey{}).(Session)
	return s, ok
}

// Load resolves the session user into the request context (no redirect).
func (a *Auth) Load(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		uid := a.SM.GetInt64(ctx, keyUser)
		if uid == 0 {
			next.ServeHTTP(w, r)
			return
		}
		u, err := a.db.RQ.GetUser(ctx, uid)
		if err != nil || u.IsActive != 1 {
			_ = a.SM.Destroy(ctx)
			next.ServeHTTP(w, r)
			return
		}
		s := Session{User: u, ActingFor: u}
		if aid := a.SM.GetInt64(ctx, keyActing); aid != 0 && aid != u.ID {
			if o, err := a.db.RQ.GetUser(ctx, aid); err == nil && o.IsActive == 1 {
				s.ActingFor = o
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, ctxKey{}, s)))
	})
}

func redirectLogin(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, ok := From(r.Context())
		if !ok {
			redirectLogin(w, r)
			return
		}
		if s.User.MustChangePassword == 1 && r.URL.Path != "/account/password" && r.URL.Path != "/logout" {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/account/password")
				return
			}
			http.Redirect(w, r, "/account/password", http.StatusSeeOther)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s, ok := From(r.Context()); !ok || !s.IsAdmin() {
			http.Error(w, "هذه الصفحة للمشرف فقط", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// EnsureAdmin creates the first admin when there are no users at all.
func EnsureAdmin(ctx context.Context, d *db.DB, username, password string, log *slog.Logger) error {
	n, err := d.Q.CountUsers(ctx)
	if err != nil || n > 0 {
		return err
	}
	if password == "" {
		log.Warn("no users exist and ADMIN_PASSWORD is empty; set it to create the first admin")
		return nil
	}
	h, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = d.Q.CreateUser(ctx, gen.CreateUserParams{
		Username: username, DisplayName: "مشرف النظام", PasswordHash: h, Role: RoleAdmin, MustChangePassword: 1,
		CreatedAt: clock.NowTS(),
	})
	if err == nil {
		log.Info("created first admin", "username", username)
	}
	return err
}
