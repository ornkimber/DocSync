package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"docsync/internal/core"
	"docsync/internal/protocol"
)

const testAddress = "127.0.0.1:39393"
const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func testServer(t *testing.T) (http.Handler, *core.Engine) {
	t.Helper()
	e, err := core.Open(t.TempDir(), core.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	h, err := New(e, testAddress, testToken)
	if err != nil {
		t.Fatal(err)
	}
	return h, e
}
func perform(h http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+testAddress+path, strings.NewReader(body))
	for key, value := range headers {
		r.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAuthenticationOriginAndCSRF(t *testing.T) {
	h, e := testServer(t)
	if w := perform(h, "GET", "/", "", nil); w.Code != 401 || !strings.Contains(w.Body.String(), "Local dashboard token") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := perform(h, "GET", "/api/status", "", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	auth := map[string]string{"Authorization": "Bearer " + testToken}
	if w := perform(h, "GET", "/api/status", "", auth); w.Code != 200 || !strings.Contains(w.Body.String(), "browser_connected") {
		t.Fatal(w.Code, w.Body.String())
	}
	r := httptest.NewRequest("GET", "http://evil.example/", nil)
	r.Header.Set("Authorization", "Bearer "+testToken)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("DNS rebinding accepted")
	}
	if w = perform(h, "POST", "/login", "token="+testToken, map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://evil.example"}); w.Code != 403 {
		t.Fatal("cross-origin login accepted")
	}
	if w = perform(h, "POST", "/action", "action=pause", map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Authorization": "Bearer " + testToken}); w.Code != 403 {
		t.Fatal("missing CSRF accepted")
	}
	w = perform(h, "POST", "/login", "token="+testToken, map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Origin": "http://" + testAddress})
	if w.Code != 303 || len(w.Result().Cookies()) != 1 || !w.Result().Cookies()[0].HttpOnly || w.Result().Cookies()[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe session cookie", w)
	}
	srv := h.(*server)
	body := url.Values{"action": {"pause"}, "csrf": {srv.csrf}}.Encode()
	w = perform(h, "POST", "/action", body, map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Authorization": "Bearer " + testToken, "Origin": "http://" + testAddress})
	if w.Code != 303 {
		t.Fatal(w.Code, w.Body.String())
	}
	s, err := e.Snapshot(context.Background())
	if err != nil || !s.Paused {
		t.Fatal("pause failed", err)
	}
	w = perform(h, "GET", "/", "", auth)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Paused") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("HTML form navigation must retain its same-origin Origin header")
	}
	if w = perform(h, "POST", "/action", body, map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Authorization": "Bearer " + testToken, "Origin": "null"}); w.Code != http.StatusForbidden {
		t.Fatal("opaque cross-origin form request accepted")
	}
}

func TestLoopbackOnlyAndTemplateEscaping(t *testing.T) {
	h, e := testServer(t)
	for _, address := range []string{"0.0.0.0:39393", "localhost:39393", "127.0.0.1:0", "[::]:39393"} {
		if _, err := New(e, address, testToken); err == nil {
			t.Fatal("accepted address", address)
		}
	}
	if _, err := New(e, testAddress, "weak"); err == nil {
		t.Fatal("accepted weak token")
	}
	w := perform(h, "GET", "/?notice="+url.QueryEscape("<script>alert(1)</script>"), "", map[string]string{"Authorization": "Bearer " + testToken})
	if w.Code != 200 || strings.Contains(w.Body.String(), "<script>alert(1)</script>") || !strings.Contains(w.Body.String(), "&lt;script&gt;") {
		t.Fatal("template injection", w.Body.String())
	}
	if w = perform(h, "GET", "/static/style.css", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "font") {
		t.Fatal("embedded asset unavailable")
	}
	if got := LoginURL(testAddress, testToken); !strings.Contains(got, "/#token=") || strings.Contains(got, "?token=") {
		t.Fatal(got)
	}
}

func TestReloadHintForConnectedLegacyWorker(t *testing.T) {
	h, e := testServer(t)
	auth := map[string]string{"Authorization": "Bearer " + testToken}
	for _, test := range []struct {
		grants []string
		old    bool
	}{{nil, true}, {[]string{}, false}} {
		req := protocol.Request{V: 1, ID: "poll", Type: "poll", ClientID: "browser", Origins: test.grants}
		if response := e.Handle(context.Background(), req); response.Type == "error" {
			t.Fatal(response.Error)
		}
		body := perform(h, "GET", "/", "", auth).Body.String()
		if strings.Contains(body, "An older DocSync extension is connected.") != test.old {
			t.Fatal("incorrect reload hint for client permissions", test.grants)
		}
	}
}

func TestSectionPreviewFromDashboard(t *testing.T) {
	h, engine := testServer(t)
	poll := protocol.Request{
		V: 1, ID: "section-poll", Type: "poll", ClientID: "worker",
		SupportsSections: true, BrowserID: "11111111-1111-4111-8111-111111111111", Origins: []string{},
	}
	if response := engine.Handle(context.Background(), poll); response.Type == "error" {
		t.Fatal(response.Error)
	}
	headers := map[string]string{
		"Authorization": "Bearer " + testToken, "Content-Type": "application/x-www-form-urlencoded",
		"Origin": "http://" + testAddress,
	}
	values := url.Values{"action": {"preview-section"}, "url": {"https://source.android.com/"}, "label": {"Android work"}}
	if response := perform(h, "POST", "/action", values.Encode(), headers); response.Code != http.StatusForbidden {
		t.Fatal("section preview accepted missing request token")
	}
	values.Set("csrf", h.(*server).csrf)
	response := perform(h, "POST", "/action", values.Encode(), headers)
	if response.Code != http.StatusSeeOther || strings.Contains(response.Header().Get("Location"), "failed") {
		t.Fatalf("preview failed: %d %s", response.Code, response.Header().Get("Location"))
	}
	body := perform(h, "GET", "/", "", headers).Body.String()
	if !strings.Contains(body, "Android work") || !strings.Contains(body, "https://source.android.com") || !strings.Contains(body, "</html>") {
		t.Fatal("section preview or remainder of dashboard missing")
	}
	state, err := engine.Snapshot(context.Background())
	if err != nil || len(state.Sections) != 1 || state.Sections[0].State != "previewing" {
		t.Fatalf("unexpected preview state: %v, %v", state.Sections, err)
	}
}

func TestSectionPreviewExplainsChromeReadiness(t *testing.T) {
	h, engine := testServer(t)
	auth := map[string]string{"Authorization": "Bearer " + testToken, "Content-Type": "application/x-www-form-urlencoded"}
	values := url.Values{"action": {"preview-section"}, "url": {"https://docs.example.org/"}, "label": {"Docs"}, "csrf": {h.(*server).csrf}}
	submit := func() string {
		response := perform(h, "POST", "/action", values.Encode(), auth)
		target, err := url.Parse(response.Header().Get("Location"))
		if err != nil || response.Code != http.StatusSeeOther {
			t.Fatalf("unexpected preview response: %d %v", response.Code, err)
		}
		return target.Query().Get("notice")
	}
	if notice := submit(); !strings.Contains(notice, "Enable rendered section capture") {
		t.Fatalf("missing setup action: %s", notice)
	}
	html := perform(h, "GET", "/", "", auth).Body.String()
	if !strings.Contains(html, `disabled aria-describedby="preview-readiness"`) {
		t.Fatal("preview should wait for an eligible Chrome profile")
	}
	for _, id := range []string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"} {
		req := protocol.Request{V: 1, ID: "poll", Type: "poll", ClientID: id, BrowserID: id, SupportsSections: true, Origins: []string{}}
		if response := engine.Handle(context.Background(), req); response.Type == "error" {
			t.Fatal(response.Error)
		}
	}
	if notice := submit(); !strings.Contains(notice, "more than one Chrome profile") && !strings.Contains(notice, "More than one Chrome profile") {
		t.Fatalf("missing profile selection action: %s", notice)
	}
	html = perform(h, "GET", "/", "", auth).Body.String()
	if !strings.Contains(html, "Browser ID …11111111") || !strings.Contains(html, "Browser ID …22222222") {
		t.Fatal("Chrome profiles should display the IDs seen in the popup")
	}
}
