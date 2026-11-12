// Package web wires routes, middleware and handlers.
package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"tetra/internal/ai"
	"tetra/internal/auth"
	"tetra/internal/calls"
	"tetra/internal/db"
	"tetra/internal/db/gen"
	"tetra/internal/directory"
	"tetra/internal/excel"
	"tetra/internal/realtime"
	views "tetra/web/templates"
	webassets "tetra/web"
)

type Server struct {
	DB    *db.DB
	Dir   *directory.Directory
	Auth  *auth.Auth
	Calls *calls.Service
	Hub   *realtime.Hub
	AI    ai.Provider
	Log   *slog.Logger
	Loc   *time.Location

	TrustedProxies []netip.Prefix

	importMu sync.Mutex
	imports  map[string]pendingImport
}

type pendingImport struct {
	records []excel.Record
	expires time.Time
}

func (s *Server) Routes() http.Handler {
	static, _ := fs.Sub(webassets.Static, "static")
	views.AssetVersion = assetVersion(static)
	views.Officers = func(ctx context.Context) []gen.User {
		us, err := s.DB.RQ.ListActiveUsers(ctx)
		if err != nil {
			s.Log.Error("list officers", "err", err)
		}
		return us
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	if len(s.TrustedProxies) > 0 {
		cidrs := make([]string, len(s.TrustedProxies))
		for i, p := range s.TrustedProxies {
			cidrs[i] = p.String()
		}
		r.Use(middleware.ClientIPFromXFF(cidrs...))
	}
	r.Use(s.requestLogger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.CleanPath)
	r.Use(middleware.StripSlashes)
	r.Use(middleware.Heartbeat("/healthz"))
	r.Use(http.NewCrossOriginProtection().Handler)

	fileSrv := http.StripPrefix("/static/", http.FileServerFS(static))
	r.Handle("/static/*", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		fileSrv.ServeHTTP(w, r)
	}))

	r.Group(func(r chi.Router) {
		r.Use(s.Auth.SM.LoadAndSave)
		r.Use(s.Auth.Load)

		r.Get("/login", s.loginPage)
		r.Post("/login", s.loginSubmit)
		r.Post("/logout", s.logout)

		r.Group(func(r chi.Router) {
			r.Use(auth.RequireUser)
			r.Get("/account/password", s.passwordPage)
			r.Post("/account/password", s.passwordSubmit)

			r.Get("/", s.console)
			r.Post("/acting-for", s.actingFor)
			r.Get("/calls", s.callList)
			r.Get("/calls/new", s.callNew)
			r.Post("/calls", s.callSave)
			r.Get("/calls/{id}/edit", s.callEdit)
			r.Put("/calls/{id}", s.callSave)
			r.Delete("/calls/{id}", s.callDelete)
			r.Post("/calls/{id}/duplicate", s.callDuplicate)
			r.Get("/calls/{id}/card", s.callCard)
			r.Post("/calls/{id}/geo", s.callGeo)
			r.Get("/events", s.events)
			r.Get("/export.xlsx", s.exportXLSX)

			r.Route("/admin", func(r chi.Router) {
				r.Use(auth.RequireAdmin)
				r.Get("/", http.RedirectHandler("/admin/users", http.StatusSeeOther).ServeHTTP)
				r.Get("/users", s.adminUsers)
				r.Post("/users", s.adminUserCreate)
				r.Post("/users/{id}", s.adminUserUpdate)
				r.Post("/users/{id}/password", s.adminUserPassword)
				r.Get("/contacts", s.adminContacts)
				r.Post("/contacts", s.adminContactCreate)
				r.Post("/contacts/{id}", s.adminContactUpdate)
				r.Post("/contacts/{id}/delete", s.adminContactDelete)
				r.Get("/codes", s.adminCodes)
				r.Post("/codes", s.adminCodeCreate)
				r.Post("/codes/{id}", s.adminCodeUpdate)
				r.Post("/codes/{id}/delete", s.adminCodeDelete)
				r.Get("/settings", s.adminSettings)
				r.Post("/channels", s.adminChannelCreate)
				r.Post("/channels/{id}/toggle", s.adminChannelToggle)
				r.Post("/shifts", s.adminShifts)
				r.Get("/audit", s.adminAudit)
				r.Get("/import", s.adminImport)
				r.Post("/import", s.adminImportPreview)
				r.Post("/import/commit", s.adminImportCommit)
			})
		})
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "الصفحة غير موجودة", http.StatusNotFound) })
	return r
}

// render writes a templ component (buffered, so status is still settable).
func render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Add("Vary", "HX-Request")
	templ.Handler(c, templ.WithStatus(status)).ServeHTTP(w, r)
}

// toast asks the browser to show a message after the htmx swap.
func toast(w http.ResponseWriter, level, msg string) {
	b, _ := json.Marshal(map[string]any{"toast": map[string]string{"level": level, "msg": msg}})
	w.Header().Set("HX-Trigger", asciiJSON(b))
}

func session(r *http.Request) auth.Session {
	s, _ := auth.From(r.Context())
	return s
}

func actor(r *http.Request) calls.Actor {
	s := session(r)
	return calls.Actor{ID: s.User.ID, Name: s.User.DisplayName}
}

func (s *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") || r.URL.Path == "/healthz" || r.URL.Path == "/events" {
			next.ServeHTTP(w, r)
			return
		}
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		t := time.Now()
		defer func() {
			s.Log.Info("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
				"dur_ms", time.Since(t).Milliseconds(), "ip", middleware.GetClientIP(r.Context()),
				"req", middleware.GetReqID(r.Context()))
		}()
		next.ServeHTTP(ww, r)
	})
}

// asciiJSON escapes non-ASCII as \uXXXX so the header survives Latin-1 decoding.
func asciiJSON(b []byte) string {
	var sb strings.Builder
	for _, r := range string(b) {
		if r < 0x80 {
			sb.WriteRune(r)
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&sb, `\u%04x`, u)
		}
	}
	return sb.String()
}

func assetVersion(fsys fs.FS) string {
	h := sha256.New()
	for _, p := range []string{"css/app.css", "js/app.js"} {
		if b, err := fs.ReadFile(fsys, p); err == nil {
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:10]
}
