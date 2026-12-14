package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/maclovin/thehackerdispatch/internal/audit"
)

func TestPublicBoard(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	ctx := context.Background()
	id := addPublished(t, srv, "A public story", "Summary.", "7 days")
	story := fmt.Sprintf("/s/%d", id)
	alice := signIn(t, h)
	if rec := do(t, h, request{method: http.MethodPost, path: story + "/comments", cookie: alice,
		form: url.Values{"body": {"First!"}}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("comment: status = %d", rec.Code)
	}

	if rec := get(t, h, story); rec.Code != http.StatusSeeOther {
		t.Fatalf("private story signed out: status = %d, want 303", rec.Code)
	}

	cfg, _ := srv.Settings.Auth(ctx)
	cfg.PublicRead = true
	if err := srv.Settings.SetAuth(ctx, cfg, audit.Actor{Label: "test"}); err != nil {
		t.Fatal(err)
	}

	rec := get(t, h, "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "A public story") || !strings.Contains(rec.Body.String(), ">sign in</a>") {
		t.Fatalf("public board: status = %d, body = %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	if rec := do(t, h, request{method: http.MethodPost, path: "/sections", form: url.Values{"sections": {"business"}}}); rec.Code != http.StatusSeeOther {
		t.Errorf("visitor section filter: status = %d", rec.Code)
	}

	rec = get(t, h, story)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "First!") {
		t.Fatalf("public story: status = %d", rec.Code)
	}
	for _, unwanted := range []string{`action="` + story + `/comments"`, `aria-label="upvote"`, "/reply"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("visitor sees %q", unwanted)
		}
	}
	if !strings.Contains(body, "to join the discussion") {
		t.Error("visitor isn't invited to sign in")
	}

	rec = do(t, h, request{method: http.MethodPost, path: story + "/comments", form: url.Values{"body": {"anon"}}})
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/sign-in") {
		t.Errorf("visitor comment: status = %d, location = %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, path := range []string{"/admin", "/account", "/submit"} {
		if rec := get(t, h, path); rec.Code != http.StatusSeeOther {
			t.Errorf("visitor %s: status = %d, want 303 to the sign-in page", path, rec.Code)
		}
	}
	if !strings.Contains(get(t, h, "/sign-in").Body.String(), "Back to the stories") {
		t.Error("sign-in page should link back to the public board")
	}
}

func TestSubmitStory(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	ctx := context.Background()
	alice := signIn(t, h)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := srv.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	if rec := do(t, h, request{path: "/submit", cookie: alice}); rec.Code != http.StatusForbidden {
		t.Fatalf("without permission: status = %d, want 403", rec.Code)
	}
	if strings.Contains(do(t, h, request{path: "/", cookie: alice}).Body.String(), `href="/submit"`) {
		t.Error("submit link shown without permission")
	}

	exec("UPDATE users SET can_post = true WHERE email = $1", testEmail)
	exec("INSERT INTO webhooks (name, url, secret, events) VALUES ('w', 'https://hooks.example', '', '{story.published,comment.created}')")
	exec("INSERT INTO notification_channels (name, slack_channel) VALUES ('News', '#news')")
	exec("UPDATE sections SET notification_channel_id = (SELECT id FROM notification_channels) WHERE id = 1")
	if rec := do(t, h, request{path: "/submit", cookie: alice}); rec.Code != http.StatusOK {
		t.Fatalf("submit page: status = %d", rec.Code)
	}

	post := func(link, title string) *http.Response {
		t.Helper()
		return do(t, h, request{method: http.MethodPost, path: "/submit", cookie: alice, form: url.Values{
			"url": {link}, "title": {title}, "section": {"1"}, "text": {"Why **this** matters."}}}).Result()
	}
	if res := post("javascript:alert(1)", "Bad"); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("javascript link: status = %d, want 422", res.StatusCode)
	}
	if res := post("https://news.example/1", "   "); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("blank title: status = %d, want 422", res.StatusCode)
	}

	res := post("https://news.example/1", "A  story   by alice")
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("submit: status = %d", res.StatusCode)
	}
	story := res.Header.Get("Location")
	body := do(t, h, request{path: story, cookie: alice}).Body.String()
	if !strings.Contains(body, "A story by alice") || !strings.Contains(body, "by alice") || !strings.Contains(body, "<strong>this</strong>") {
		t.Errorf("submitted story page:\n%s", body)
	}
	if strings.Contains(body, "automatic summary unavailable") {
		t.Error("a person's story shouldn't mention the automatic summary")
	}
	if !strings.Contains(do(t, h, request{path: "/", cookie: alice}).Body.String(), "· by alice") {
		t.Error("board doesn't show who submitted")
	}
	var queued int
	if err := srv.Pool.QueryRow(ctx, "SELECT count(*) FROM slack_outbox").Scan(&queued); err != nil || queued != 1 {
		t.Errorf("slack_outbox rows = %d, want 1 (err=%v)", queued, err)
	}
	do(t, h, request{method: http.MethodPost, path: story + "/comments", cookie: alice, form: url.Values{"body": {"First"}}})
	var hooked int
	if err := srv.Pool.QueryRow(ctx, "SELECT count(DISTINCT event) FROM webhook_deliveries").Scan(&hooked); err != nil || hooked != 2 {
		t.Errorf("webhook events queued = %d, want story.published and comment.created (err=%v)", hooked, err)
	}

	rec := do(t, h, request{method: http.MethodPost, path: "/submit", cookie: alice, form: url.Values{
		"url": {"https://news.example/1"}, "title": {"Again"}, "section": {"1"}}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `href="`+story+`"`) {
		t.Errorf("duplicate: status = %d, want 422 with a link to %s", rec.Code, story)
	}

	for i := 2; i <= 5; i++ {
		if res := post(fmt.Sprintf("https://news.example/%d", i), "More"); res.StatusCode != http.StatusSeeOther {
			t.Fatalf("submission %d: status = %d", i, res.StatusCode)
		}
	}
	if res := post("https://news.example/6", "One too many"); res.StatusCode != http.StatusTooManyRequests {
		t.Errorf("sixth submission: status = %d, want 429", res.StatusCode)
	}

	// Another account: adminCookie would promote alice herself.
	admin := addUser(t, srv, h, "boss@example.com", "boss")
	exec("UPDATE users SET role = 'admin' WHERE email = 'boss@example.com'")
	var aliceID int64
	if err := srv.Pool.QueryRow(ctx, "SELECT id FROM users WHERE email = $1", testEmail).Scan(&aliceID); err != nil {
		t.Fatal(err)
	}
	page := do(t, h, request{path: fmt.Sprintf("/admin/users/%d", aliceID), cookie: admin}).Body.String()
	if !strings.Contains(page, `name="allowed" value="true" checked`) {
		t.Error("the user's page should show the posting checkbox, ticked")
	}
	// An unticked checkbox sends nothing.
	if rec := do(t, h, request{method: http.MethodPost, path: fmt.Sprintf("/admin/users/%d/posting", aliceID), cookie: admin,
		form: url.Values{}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("revoke posting: status = %d", rec.Code)
	}
	if rec := do(t, h, request{path: "/submit", cookie: alice}); rec.Code != http.StatusForbidden {
		t.Errorf("after revoking: status = %d, want 403", rec.Code)
	}
}
