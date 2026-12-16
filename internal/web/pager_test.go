package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPageURL(t *testing.T) {
	tests := []struct {
		target string
		page   int
		want   string
	}{
		{"/", 1, "/"},
		{"/", 2, "/?page=2"},
		{"/?page=3", 2, "/?page=2"},
		{"/?page=2", 1, "/"},
		{"/?q=x&page=2", 3, "/?page=3&q=x"},
		{"/admin/stories?page=x", 2, "/admin/stories?page=2"},
	}
	for _, tt := range tests {
		r := httptest.NewRequest(http.MethodGet, tt.target, nil)
		if got := pageURL(r, tt.page); got != tt.want {
			t.Errorf("pageURL(%s, %d) = %q, want %q", tt.target, tt.page, got, tt.want)
		}
	}
	for target, want := range map[string]int{"/": 1, "/?page=0": 1, "/?page=-3": 1, "/?page=abc": 1, "/?page=4": 4} {
		if got := pageNumber(httptest.NewRequest(http.MethodGet, target, nil)); got != want {
			t.Errorf("pageNumber(%s) = %d, want %d", target, got, want)
		}
	}
}

func TestNewPager(t *testing.T) {
	tests := []struct {
		target      string
		size, total int
		skip, pages int
		prev, next  string
	}{
		{"/admin/decisions", 25, 0, 0, 1, "", ""},
		{"/admin/decisions", 25, 25, 0, 1, "", ""},
		{"/admin/decisions", 25, 26, 0, 2, "", "/admin/decisions?page=2"},
		{"/admin/decisions?page=2", 25, 26, 25, 2, "/admin/decisions", ""},
		{"/admin/users?page=2", 50, 150, 50, 3, "/admin/users", "/admin/users?page=3"},
	}
	for _, tt := range tests {
		p := newPager(httptest.NewRequest(http.MethodGet, tt.target, nil), tt.size, tt.total, false)
		if p.Skip() != tt.skip || p.Pages() != tt.pages || p.Prev != tt.prev || p.Next != tt.next {
			t.Errorf("newPager(%s, %d, %d) = skip %d, pages %d, prev %q, next %q", tt.target, tt.size, tt.total, p.Skip(), p.Pages(), p.Prev, p.Next)
		}
	}
}

func TestBoardPagination(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	cookie := signIn(t, h)
	admin := adminCookie(t, srv, h)
	if _, err := srv.Pool.Exec(context.Background(), `
		INSERT INTO stories (status, title, section_id, published_at, expires_at)
		SELECT 'published', 'Story ' || n, 1, now() - n * interval '1 minute', now() + interval '1 day'
		FROM generate_series(1, $1 + 1) n`, boardLimit); err != nil {
		t.Fatal(err)
	}

	body := do(t, h, request{path: "/", cookie: cookie}).Body.String()
	if !strings.Contains(body, "101 on the board") || !strings.Contains(body, `href="/?page=2"`) || strings.Contains(body, ">Story 101<") {
		t.Error("first page should hold 100 stories and link to the next one")
	}
	body = do(t, h, request{path: "/?page=2", cookie: cookie}).Body.String()
	if !strings.Contains(body, ">Story 101<") || !strings.Contains(body, `<span class="rank">101</span>`) || !strings.Contains(body, "Page 2 of 2") || !strings.Contains(body, `href="/" rel="prev"`) {
		t.Error("second page should continue the ranking and link back")
	}
	if rec := do(t, h, request{path: "/?page=3", cookie: cookie}); rec.Code != http.StatusNotFound {
		t.Errorf("page past the end: status = %d, want 404", rec.Code)
	}
	if body := do(t, h, request{path: "/admin/stories?page=3", cookie: admin}).Body.String(); !strings.Contains(body, ">Story 101<") {
		t.Error("admins must reach every story to delete it")
	}
}

func TestAdminPagination(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	admin := adminCookie(t, srv, h)
	ctx := context.Background()
	for q, size := range map[string]int{
		`INSERT INTO users (auth_mode, email, nickname) SELECT 'sso', 'u' || n || '@example.com', 'u' || n FROM generate_series(1, $1) n`:   usersLimit,
		`INSERT INTO sources (name, url, section_id) SELECT 'Feed ' || n, 'https://example.com/' || n, 1 FROM generate_series(1, $1 + 1) n`: sourcesLimit,
	} {
		if _, err := srv.Pool.Exec(ctx, q, size); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := srv.Pool.Exec(ctx, `INSERT INTO raw_items (source_id, guid_hash, url, title, snippet)
		SELECT (SELECT min(id) FROM sources), n::text, 'https://example.com/i' || n, 'Item ' || n, '' FROM generate_series(1, $1 + 1) n`, decisionsLimit); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/admin/users", "/admin/sources", "/admin/decisions"} {
		body := do(t, h, request{path: path, cookie: admin}).Body.String()
		if !strings.Contains(body, `href="`+path+`?page=2" rel="next"`) {
			t.Errorf("%s: first page should link to the next one", path)
		}
		body = do(t, h, request{path: path + "?page=2", cookie: admin}).Body.String()
		if !strings.Contains(body, "Page 2 of 2") || !strings.Contains(body, `href="`+path+`" rel="prev"`) {
			t.Errorf("%s: second page should link back", path)
		}
		if rec := do(t, h, request{path: path + "?page=3", cookie: admin}); rec.Code != http.StatusNotFound {
			t.Errorf("%s: page past the end: status = %d, want 404", path, rec.Code)
		}
	}
}
