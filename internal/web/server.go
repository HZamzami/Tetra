// Package web wires routes, middleware and handlers.
package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/a-h/templ"

	"github.com/HZamzami/tetra/internal/ai"
	"github.com/HZamzami/tetra/internal/auth"
	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/excel"
	"github.com/HZamzami/tetra/internal/realtime"
	webassets "github.com/HZamzami/tetra/web"
	views "github.com/HZamzami/tetra/web/templates"
)

// FeedPath is where Power BI and Excel read the reporting data.
const FeedPath = "/odata"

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

	Feed http.Handler // read-only reporting feed, under FeedPath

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

	fileSrv := http.StripPrefix("/static/", http.FileServerFS(static))
	staticH := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		fileSrv.ServeHTTP(w, r)
	})

	user := func(h http.HandlerFunc) http.Handler { return auth.RequireUser(h) }
	admin := func(h http.HandlerFunc) http.Handler { return auth.RequireUser(auth.RequireAdmin(h)) }

	// Routes below share the session.
	app := http.NewServeMux()
	app.HandleFunc("GET /login", s.loginPage)
	app.HandleFunc("POST /login", s.loginSubmit)
	app.HandleFunc("POST /logout", s.logout)

	app.Handle("GET /account/password", user(s.passwordPage))
	app.Handle("POST /account/password", user(s.passwordSubmit))
	app.Handle("GET /{$}", user(s.console))
	app.Handle("POST /acting-for", user(s.actingFor))
	app.Handle("GET /calls", user(s.callList))
	app.Handle("GET /calls/new", user(s.callNew))
	app.Handle("GET /calls/similar", user(s.callSimilar))
	app.Handle("POST /calls", user(s.callSave))
	app.Handle("GET /calls/{id}/edit", user(s.callEdit))
	app.Handle("PUT /calls/{id}", user(s.callSave))
	app.Handle("DELETE /calls/{id}", user(s.callDelete))
	app.Handle("POST /calls/{id}/status", user(s.callStatus))
	app.Handle("POST /calls/{id}/duplicate", user(s.callDuplicate))
	app.Handle("GET /calls/{id}/card", user(s.callCard))
	app.Handle("GET /places", user(s.placeSearch))
	app.Handle("GET /map", user(s.mapPage))
	app.Handle("GET /map/calls", user(s.mapCalls))
	app.Handle("POST /calls/{id}/geo", user(s.callGeo))
	app.Handle("GET /events", user(s.events))
	app.Handle("GET /export.xlsx", user(s.exportXLSX))

	app.Handle("GET /admin", admin(http.RedirectHandler("/admin/users", http.StatusSeeOther).ServeHTTP))
	app.Handle("GET /admin/users", admin(s.adminUsers))
	app.Handle("POST /admin/users", admin(s.adminUserCreate))
	app.Handle("POST /admin/users/{id}", admin(s.adminUserUpdate))
	app.Handle("POST /admin/users/{id}/password", admin(s.adminUserPassword))
	app.Handle("GET /admin/contacts", admin(s.adminContacts))
	app.Handle("POST /admin/contacts", admin(s.adminContactCreate))
	app.Handle("POST /admin/contacts/{id}", admin(s.adminContactUpdate))
	app.Handle("POST /admin/contacts/{id}/delete", admin(s.adminContactDelete))
	app.Handle("GET /admin/codes", admin(s.adminCodes))
	app.Handle("POST /admin/codes", admin(s.adminCodeCreate))
	app.Handle("POST /admin/codes/{id}", admin(s.adminCodeUpdate))
	app.Handle("POST /admin/codes/{id}/delete", admin(s.adminCodeDelete))
	app.Handle("GET /admin/settings", admin(s.adminSettings))
	app.Handle("POST /admin/channels", admin(s.adminChannelCreate))
	app.Handle("POST /admin/channels/{id}/toggle", admin(s.adminChannelToggle))
	app.Handle("POST /admin/shifts", admin(s.adminShifts))
	app.Handle("GET /admin/audit", admin(s.adminAudit))
	app.Handle("GET /admin/import", admin(s.adminImport))
	app.Handle("POST /admin/import", admin(s.adminImportPreview))
	app.Handle("POST /admin/import/commit", admin(s.adminImportCommit))
	app.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "الصفحة غير موجودة", http.StatusNotFound)
	})

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	root.Handle("GET /static/", staticH)
	root.Handle("GET "+FeedPath, s.Feed)
	root.Handle("GET "+FeedPath+"/", s.Feed)
	root.Handle("/", s.Auth.SM.LoadAndSave(s.Auth.Load(app)))

	var h http.Handler = root
	h = stripSlash(h)
	h = s.recoverPanics(h)
	h = s.requestLogger(h)
	h = http.NewCrossOriginProtection().Handler(h)
	return h
}

// stripSlash serves /calls/ as /calls so links work with or without the slash.
func stripSlash(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Path; len(p) > 1 && strings.HasSuffix(p, "/") {
			r.URL.Path = strings.TrimRight(p, "/")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				s.Log.Error("panic", "value", v, "stack", string(debug.Stack()))
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// statusRecorder captures the status code for access logs.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// clientIP is the peer address, or the last X-Forwarded-For hop when the peer
// is a trusted proxy (Caddy on the host).
func (s *Server) clientIP(r *http.Request) string {
	ip := r.RemoteAddr
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		ip = ap.Addr().String()
		for _, p := range s.TrustedProxies {
			if p.Contains(ap.Addr()) {
				if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
					parts := strings.Split(xff, ",")
					return strings.TrimSpace(parts[len(parts)-1])
				}
			}
		}
	}
	return ip
}

// render writes a templ component (buffered, so status is still settable).
func render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Add("Vary", "HX-Request")
	templ.Handler(c, templ.WithStatus(status)).ServeHTTP(w, r)
}

// toast asks the browser to show a message after the htmx swap.
func toast(w http.ResponseWriter, level, msg string) { toastUndo(w, level, msg, nil) }

// toastUndo is a toast with «تراجع», which gives a call its status back.
func toastUndo(w http.ResponseWriter, level, msg string, undo *statusUndo) {
	t := map[string]any{"level": level, "msg": msg}
	if undo != nil {
		t["undo"] = undo
	}
	b, _ := json.Marshal(map[string]any{"toast": t})
	w.Header().Set("HX-Trigger", asciiJSON(b))
}

type statusUndo struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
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
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		t := time.Now()
		next.ServeHTTP(rec, r)
		s.Log.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"dur_ms", time.Since(t).Milliseconds(), "ip", s.clientIP(r))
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
