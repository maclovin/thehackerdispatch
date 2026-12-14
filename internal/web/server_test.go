package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/maclovin/thehackerdispatch/internal/audit"
	"github.com/maclovin/thehackerdispatch/internal/auth"
	"github.com/maclovin/thehackerdispatch/internal/discuss"
	"github.com/maclovin/thehackerdispatch/internal/fetch"
	"github.com/maclovin/thehackerdispatch/internal/ingest"
	"github.com/maclovin/thehackerdispatch/internal/llm"
	"github.com/maclovin/thehackerdispatch/internal/notify"
	"github.com/maclovin/thehackerdispatch/internal/prompts"
	"github.com/maclovin/thehackerdispatch/internal/secretbox"
	"github.com/maclovin/thehackerdispatch/internal/settings"
	"github.com/maclovin/thehackerdispatch/internal/sources"
	"github.com/maclovin/thehackerdispatch/internal/store/storetest"
	"github.com/maclovin/thehackerdispatch/internal/webhooks"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

type okModel struct{}

func (okModel) Generate(context.Context, string, llm.Request) (llm.Response, error) {
	return llm.Response{Outcome: llm.OutcomeOK, JSON: []byte(`{"ok":true}`)}, nil
}

const (
	testEmail    = "alice@example.com"
	testPassword = "the-right-password"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	pool := storetest.New(t)
	st := settings.New(pool)
	if err := st.SetAuth(context.Background(), settings.Auth{RestrictEmailDomains: true, AllowedEmailDomains: []string{"example.com"}}, audit.Actor{Label: "test"}); err != nil {
		t.Fatal(err)
	}
	authService, err := auth.NewService(pool, st, t.TempDir()+"/master-password", discard)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	storetest.MustExec(t, pool, `INSERT INTO users (auth_mode, email, nickname, password_hash, role)
		VALUES ('local', $1, 'alice', $2, 'member')`, testEmail, hash)

	base, _ := url.Parse("http://news.test")
	box, _ := secretbox.New(bytes.Repeat([]byte{1}, 32))
	srv, err := NewServer(Deps{
		Logger:   discard,
		Pool:     pool,
		Settings: st,
		Auth:     authService,
		Sources:  sources.New(pool),
		Ingester: ingest.New(pool, fetch.New(fetch.Options{UserAgent: "test", AllowPrivate: true}), discard),
		LLM: llm.NewStore(pool, box, discard, func(context.Context, string, string, string) (llm.Provider, error) {
			return okModel{}, nil
		}),
		Prompts:  prompts.New(pool),
		Discuss:  discuss.New(pool),
		Notify:   notify.New(pool, st, nil, base, discard),
		Webhooks: webhooks.New(pool, box, fetch.New(fetch.Options{UserAgent: "test", AllowPrivate: true}), base, true, discard),
		Box:      box,
		BaseURL:  base,
		Build:    BuildInfo{Version: "v1.2.3", Commit: "abc123"},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return srv
}

type request struct {
	method, path string
	form         url.Values
	cookie       *http.Cookie
	cookies      []*http.Cookie
	header       map[string]string
}

func do(t *testing.T, h http.Handler, req request) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if req.form != nil {
		body = strings.NewReader(req.form.Encode())
	}
	method := req.method
	if method == "" {
		method = http.MethodGet
	}
	r := httptest.NewRequest(method, req.path, body)
	if req.form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if req.cookie != nil {
		r.AddCookie(req.cookie)
	}
	for _, c := range req.cookies {
		r.AddCookie(c)
	}
	for k, v := range req.header {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	return do(t, h, request{path: path})
}

func signIn(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	rec := do(t, h, request{method: http.MethodPost, path: "/sign-in",
		form: url.Values{"email": {testEmail}, "password": {testPassword}, "next": {"/"}}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("sign-in: status = %d, body = %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatal("sign-in: no session cookie")
	return nil
}

func TestHealthz(t *testing.T) {
	srv, err := NewServer(Deps{Logger: discard, Build: BuildInfo{Version: "v1.2.3", Commit: "abc123"}})
	if err != nil {
		t.Fatal(err)
	}
	rec := get(t, srv.HealthHandler(), "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["version"] != "v1.2.3" || body["commit"] != "abc123" {
		t.Errorf("body = %v", body)
	}
}

func TestReadyz(t *testing.T) {
	srv := newTestServer(t)
	if rec := get(t, srv.Handler(), "/readyz"); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
}

func TestHealthHandlerServesOnlyHealth(t *testing.T) {
	srv := newTestServer(t)
	if rec := get(t, srv.HealthHandler(), "/sign-in"); rec.Code != http.StatusNotFound {
		t.Errorf("GET /sign-in on the health-only handler: status = %d, want 404", rec.Code)
	}
}

func TestBoardRequiresSignIn(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()

	rec := get(t, h, "/")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/sign-in" {
		t.Fatalf("signed out: status = %d, location = %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = do(t, h, request{path: "/", header: map[string]string{"HX-Request": "true"}})
	if rec.Header().Get("HX-Redirect") != "/sign-in" {
		t.Errorf("htmx signed out: HX-Redirect = %q", rec.Header().Get("HX-Redirect"))
	}

	cookie := signIn(t, h)
	if cookie.HttpOnly != true || cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie flags: %+v", cookie)
	}
	rec = do(t, h, request{path: "/", cookie: cookie})
	if rec.Code != http.StatusOK {
		t.Fatalf("signed in: status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"<title>The Hacker Dispatch</title>", `href="/account">account</a>`, `action="/sign-out"`, `src="/static/htmx.min.js"`} {
		if !strings.Contains(body, want) {
			t.Errorf("board missing %q", want)
		}
	}
	if strings.Contains(body, `href="/admin"`) {
		t.Error("member sees the admin link")
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("CSP = %q", csp)
	}
}

func TestSignInErrors(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	rec := do(t, h, request{method: http.MethodPost, path: "/sign-in",
		form: url.Values{"email": {testEmail}, "password": {"wrong"}}})
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Invalid email or password.") {
		t.Errorf("wrong password: status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "wrong") {
		t.Error("the submitted password is echoed back")
	}
}

func TestSignOut(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	cookie := signIn(t, h)

	rec := do(t, h, request{method: http.MethodPost, path: "/sign-out", cookie: cookie})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("sign-out: status = %d", rec.Code)
	}
	if rec := do(t, h, request{path: "/", cookie: cookie}); rec.Code != http.StatusSeeOther {
		t.Errorf("old cookie still works after sign-out: status = %d", rec.Code)
	}
}

func TestCrossOriginPostRejected(t *testing.T) {
	srv := newTestServer(t)
	rec := do(t, srv.Handler(), request{method: http.MethodPost, path: "/sign-in",
		form:   url.Values{"email": {testEmail}, "password": {testPassword}},
		header: map[string]string{"Sec-Fetch-Site": "cross-site"}})
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site POST: status = %d, want 403", rec.Code)
	}
}

func TestSafeNext(t *testing.T) {
	tests := map[string]string{
		"":                     "/",
		"/":                    "/",
		"/s/42?x=1":            "/s/42?x=1",
		"https://evil.example": "/",
		"//evil.example":       "/",
		`/\evil.example`:       "/",
		"/\t/evil.example":     "/",
		"/\n/evil.example":     "/",
		"/\r/evil.example":     "/",
	}
	for in, want := range tests {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		remote, fwd, want string
	}{
		{"203.0.113.9:1234", "", "203.0.113.9"},
		{"203.0.113.9:1234", "198.51.100.1", "203.0.113.9"},
		{"10.0.0.2:1234", "", "10.0.0.2"},
		{"10.0.0.2:1234", "198.51.100.1", "198.51.100.1"},
		{"10.0.0.2:1234", "1.2.3.4, 198.51.100.1, 10.0.0.7", "198.51.100.1"},
		{"10.0.0.2:1234", "192.168.1.5", "192.168.1.5"},
		{"10.0.0.2:1234", "not-an-ip", "10.0.0.2"},
	}
	for _, tt := range tests {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tt.remote
		if tt.fwd != "" {
			r.Header.Set("X-Forwarded-For", tt.fwd)
		}
		if got := clientIP(r); got != tt.want {
			t.Errorf("clientIP(%s, %q) = %q, want %q", tt.remote, tt.fwd, got, tt.want)
		}
	}
}

func TestBrandingFromSettings(t *testing.T) {
	srv := newTestServer(t)
	storetest.MustExec(t, srv.Pool, `INSERT INTO settings (key, value) VALUES ('branding',
		'{"display_name": "MyInc News", "primary_color": "#000080", "link_color_light": "red;}"}')`)

	if body := get(t, srv.Handler(), "/sign-in").Body.String(); !strings.Contains(body, "<title>Sign in | MyInc News</title>") {
		t.Errorf("display name not applied:\n%s", body)
	}
	css := get(t, srv.Handler(), "/theme.css").Body.String()
	if !strings.Contains(css, "--primary: #000080; --on-primary: #ffffff;") {
		t.Errorf("primary color not applied:\n%s", css)
	}
	if strings.Contains(css, "red;}") || !strings.Contains(css, "--link: #0000ee;") {
		t.Errorf("invalid link color was not replaced by the default:\n%s", css)
	}
}

func TestUserTheme(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	cookie := signIn(t, h)
	if body := do(t, h, request{path: "/", cookie: cookie}).Body.String(); strings.Contains(body, "data-theme") {
		t.Error("theme 'system' should not set data-theme")
	}
	if _, err := srv.Pool.Exec(context.Background(), "UPDATE users SET theme = 'dark'"); err != nil {
		t.Fatal(err)
	}
	if body := do(t, h, request{path: "/", cookie: cookie}).Body.String(); !strings.Contains(body, `data-theme="dark"`) {
		t.Error("theme 'dark' not applied")
	}
}

func TestStaticFiles(t *testing.T) {
	srv := newTestServer(t)
	for _, path := range []string{"/static/style.css", "/static/htmx.min.js", "/theme.css"} {
		if rec := get(t, srv.Handler(), path); rec.Code != http.StatusOK {
			t.Errorf("GET %s: status = %d", path, rec.Code)
		}
	}
}

func TestTextColorOn(t *testing.T) {
	tests := []struct{ bg, want string }{
		{"#ff6600", "#000000"},
		{"#000080", "#ffffff"},
		{"#ffffff", "#000000"},
		{"#1a1a1a", "#ffffff"},
		{"not-a-color", "#000000"},
	}
	for _, tt := range tests {
		if got := textColorOn(tt.bg); got != tt.want {
			t.Errorf("textColorOn(%q) = %q, want %q", tt.bg, got, tt.want)
		}
	}
}

func TestKnownSections(t *testing.T) {
	all := []sources.Section{{Slug: "vulns"}, {Slug: "news"}, {Slug: "business"}}
	tests := []struct {
		in, want []string
	}{
		{nil, nil},
		{[]string{"news"}, []string{"news"}},
		{[]string{"news", "gone", "news"}, []string{"news"}},
		{[]string{"vulns", "news", "business"}, nil},
		{[]string{""}, nil},
	}
	for _, tt := range tests {
		if got := knownSections(all, tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("knownSections(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
