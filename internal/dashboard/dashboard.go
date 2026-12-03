// Package dashboard serves the local operational view; it never renders stored
// document bodies and never loads assets from a network CDN.
package dashboard

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"docsync/internal/chromesetup"
	"docsync/internal/core"
)

//go:embed templates/*.html static/*
var assets embed.FS

type server struct {
	engine               *core.Engine
	address, token, csrf string
	templates            *template.Template
	static               http.Handler
	setup                *chromesetup.Setup
}

// New requires the actual listener address (including its assigned port), not
// :0. The caller must bind that address before exposing this handler.
func New(engine *core.Engine, address, token string) (http.Handler, error) {
	return NewDesktop(engine, address, token, nil)
}

// NewDesktop optionally includes the authenticated Windows browser setup page.
func NewDesktop(engine *core.Engine, address, token string, setup *chromesetup.Setup) (http.Handler, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return nil, fmt.Errorf("dashboard must bind to 127.0.0.1")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return nil, fmt.Errorf("invalid dashboard port")
	}
	if len(token) < 32 || len(token) > 256 {
		return nil, fmt.Errorf("dashboard token must have at least 32 characters")
	}
	t, err := template.New("").Funcs(template.FuncMap{
		"browserSuffix": func(id string) string { return id[max(0, len(id)-8):] },
		"label": func(value string) string {
			value = strings.ReplaceAll(value, "_", " ")
			if value == "" {
				return "—"
			}
			return strings.ToUpper(value[:1]) + value[1:]
		},
	}).ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte("docsync-csrf-v1:" + token))
	if !chromesetup.Supported {
		setup = nil
	}
	return &server{engine: engine, address: address, token: token, csrf: hex.EncodeToString(hash[:]), templates: t, static: http.StripPrefix("/static/", http.FileServer(http.FS(static))), setup: setup}, nil
}

func LoginURL(address, token string) string {
	return "http://" + address + "/#token=" + url.QueryEscape(token)
}

func equal(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Preserve Origin for same-origin HTML form POSTs. no-referrer can produce
	// Origin: null for navigation requests, conflicting with our strict checks.
	// Cross-origin navigations still receive no referrer under this policy.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.Host != s.address {
		http.Error(w, "Invalid local host", http.StatusForbidden)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+s.address {
		http.Error(w, "Cross-origin request rejected", http.StatusForbidden)
		return
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "none" && site != "same-origin" {
		http.Error(w, "Cross-site request rejected", http.StatusForbidden)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/static/") {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", 405)
			return
		}
		s.static.ServeHTTP(w, r)
		return
	}
	if r.URL.Path == "/login" && r.Method == http.MethodPost {
		s.login(w, r)
		return
	}
	if !s.authorized(r) {
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_ = s.templates.ExecuteTemplate(w, "login.html", nil)
		} else {
			http.Error(w, "Local authentication required", http.StatusUnauthorized)
		}
		return
	}
	switch r.URL.Path {
	case "/":
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", 405)
			return
		}
		s.dashboard(w, r)
	case "/setup":
		if s.setup == nil {
			http.NotFound(w, r)
			return
		}
		var notice string
		switch r.Method {
		case http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if err := r.ParseForm(); err != nil || !equal(r.PostForm.Get("csrf"), s.csrf) {
				http.Error(w, "Invalid request token", http.StatusForbidden)
				return
			}
			if err := s.setup.Connect(r.PostForm.Get("extension_id")); err != nil {
				notice = err.Error()
			} else {
				http.Redirect(w, r, "/setup?paired=1", http.StatusSeeOther)
				return
			}
		case http.MethodGet:
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = s.templates.ExecuteTemplate(w, "setup.html", struct {
			Folder, CSRF, Error string
			Paired              bool
		}{s.setup.Folder, s.csrf, notice, r.URL.Query().Get("paired") == "1" && r.Method == http.MethodGet})
	case "/api/status":
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", 405)
			return
		}
		snapshot, err := s.engine.Snapshot(r.Context())
		if err != nil {
			http.Error(w, "Database unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(snapshot)
	case "/action":
		s.action(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *server) authorized(r *http.Request) bool {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") && equal(strings.TrimPrefix(auth, "Bearer "), s.token) {
		return true
	}
	cookie, err := r.Cookie("docsync_session")
	return err == nil && equal(cookie.Value, s.token)
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !equal(r.PostForm.Get("token"), s.token) {
		http.Error(w, "Invalid local token", http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "docsync_session", Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 8 * 3600})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) action(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !equal(r.PostForm.Get("csrf"), s.csrf) {
		http.Error(w, "Invalid request token", http.StatusForbidden)
		return
	}
	var err error
	notice := "Operation completed"
	target := ""
	view := "sources"
	switch r.PostForm.Get("action") {
	case "preview-section":
		label, root := r.PostForm.Get("label"), strings.TrimSpace(r.PostForm.Get("url"))
		if browser := r.PostForm.Get("browser"); browser != "" {
			_, err = s.engine.PreviewSectionForBrowser(r.Context(), label, root, browser)
		} else {
			_, err = s.engine.PreviewSection(r.Context(), label, root)
		}
		if err != nil {
			notice = err.Error()
			break
		}
		notice = "Preview queued. Its status will update below."
		target = "#section-list"
	case "approve-section":
		err = s.engine.ApproveSection(r.Context(), r.PostForm.Get("section"))
		notice = "Section approved for synchronization."
		target = "#section-list"
	case "refresh-section":
		err = s.engine.RefreshSection(r.Context(), r.PostForm.Get("section"))
		notice = "Section refresh queued."
		target = "#section-list"
	case "restart-section":
		err = s.engine.RestartSection(r.Context(), r.PostForm.Get("section"))
		notice = "Section restarted. Work is queued under the existing collection."
		target = "#section-list"
	case "retry-section-pages":
		var count int
		count, err = s.engine.RetryFailedSectionPages(r.Context(), r.PostForm.Get("section"))
		notice = "There are no failed pages to retry."
		if count == 1 {
			notice = "Queued 1 failed page to retry."
		} else if count > 1 {
			notice = fmt.Sprintf("Queued %d failed pages to retry.", count)
		}
		target = "#section-list"
	case "stop-section":
		err = s.engine.StopSection(r.Context(), r.PostForm.Get("section"))
		notice = "Section synchronization stopped. Saved documents remain in your library."
		target = "#section-list"
	case "resume-source":
		err = s.engine.PauseSource(r.Context(), r.PostForm.Get("origin"), false)
		notice = "Source resumed."
	case "add-document":
		view = "library"
		err = s.engine.AddDocument(r.Context(), r.PostForm.Get("collection"), strings.TrimSpace(r.PostForm.Get("url")))
		notice = "Document added. Open the DocSync extension in Chrome to allow the site."
		target = "#library"
	case "stop-document":
		view = "library"
		err = s.engine.StopDocument(r.Context(), r.PostForm.Get("document"))
		notice = "Synchronization stopped for this document. Its revisions and Markdown are saved."
	case "sync":
		view = "controls"
		err = s.engine.Sync(r.Context(), r.PostForm.Get("collection"))
	case "pause":
		view = "controls"
		err = s.engine.Pause(r.Context(), true)
		notice = "Scheduler paused."
	case "resume":
		view = "controls"
		err = s.engine.Pause(r.Context(), false)
		notice = "Scheduler resumed."
	case "cancel":
		view = "controls"
		err = s.engine.Cancel(r.Context())
	case "reconcile":
		view = "controls"
		err = s.engine.Reconcile(r.Context())
	case "clear-collection-activity":
		view = "collections"
		if r.PostForm.Get("confirm") != "yes" {
			err = fmt.Errorf("confirm deletion before clearing sync history")
			break
		}
		var count int64
		count, err = s.engine.ClearCompletedActivity(r.Context(), r.PostForm.Get("collection"))
		switch count {
		case 0:
			notice = "This collection has no completed sync runs to delete."
		case 1:
			notice = "Deleted 1 completed sync run and its job logs."
		default:
			notice = fmt.Sprintf("Deleted %d completed sync runs and their job logs.", count)
		}
	case "delete-collection":
		view = "collections"
		var pending bool
		pending, err = s.engine.DeleteCollection(r.Context(), r.PostForm.Get("collection"), r.PostForm.Get("confirm_name"))
		notice = "Collection deleted."
		if pending {
			notice = "Collection deleted. The Markdown repository still needs attention. See the export details."
		}
	default:
		http.Error(w, "Unknown action", http.StatusBadRequest)
		return
	}
	if err != nil && r.PostForm.Get("action") != "preview-section" {
		notice = "Operation failed: " + err.Error()
		target = ""
	}
	query := url.Values{"view": {view}, "notice": {notice}}
	if view == "collections" && err != nil {
		query.Set("collection", r.PostForm.Get("collection"))
		if r.PostForm.Get("action") == "delete-collection" {
			query.Set("operation", "delete")
		}
	}
	if view == "library" && r.PostForm.Get("action") == "stop-document" {
		for _, key := range []string{"collection", "status", "page"} {
			if value := r.PostForm.Get(key); value != "" {
				query.Set(key, value)
			}
		}
	}
	http.Redirect(w, r, "/?"+query.Encode()+target, http.StatusSeeOther)
}
