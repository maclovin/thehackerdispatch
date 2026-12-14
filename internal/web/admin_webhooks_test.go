package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestAdminWebhooks(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	admin := adminCookie(t, srv, h)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()

	body := do(t, h, request{path: "/admin/webhooks", cookie: admin}).Body.String()
	if !strings.Contains(body, "No webhooks yet") || !strings.Contains(body, `value="story.published"`) {
		t.Fatalf("empty webhooks page:\n%s", body)
	}
	rec := do(t, h, request{method: http.MethodPost, path: "/admin/webhooks", cookie: admin,
		form: url.Values{"name": {"Ops"}, "url": {"ftp://hooks.example"}, "events": {"webhook.test"}}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "unknown event") ||
		!strings.Contains(rec.Body.String(), "http:// or https://") {
		t.Fatalf("invalid webhook: status = %d\n%s", rec.Code, rec.Body)
	}

	rec = do(t, h, request{method: http.MethodPost, path: "/admin/webhooks", cookie: admin,
		form: url.Values{"name": {"Ops"}, "url": {receiver.URL}, "enabled": {"on"}, "events": {"story.published", "user.banned"}}})
	secret := regexp.MustCompile(`<code>([0-9a-f]{64})</code>`).FindStringSubmatch(rec.Body.String())
	if rec.Code != http.StatusOK || secret == nil || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create: status = %d, cache = %q\n%s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body)
	}
	list, _ := srv.Webhooks.List(t.Context())
	if len(list) != 1 || len(list[0].Events) != 2 || !list[0].Enabled {
		t.Fatalf("webhooks = %+v", list)
	}
	id := list[0].ID
	page := fmt.Sprintf("/admin/webhooks/%d", id)
	if body := do(t, h, request{path: page, cookie: admin}).Body.String(); strings.Contains(body, secret[1]) ||
		!strings.Contains(body, `value="user.banned" checked`) {
		t.Errorf("webhook page shows the secret or misses its events:\n%s", body)
	}

	rec = do(t, h, request{method: http.MethodPost, path: page + "/test", cookie: admin})
	if !strings.Contains(rec.Body.String(), "HTTP 204") {
		t.Errorf("send test: %s", rec.Body)
	}

	rec = do(t, h, request{method: http.MethodPost, path: page + "/secret", cookie: admin})
	if rotated := regexp.MustCompile(`<code>([0-9a-f]{64})</code>`).FindStringSubmatch(rec.Body.String()); rotated == nil || rotated[1] == secret[1] {
		t.Errorf("rotate secret: status = %d\n%s", rec.Code, rec.Body)
	}

	srv.Pool.Exec(t.Context(), `INSERT INTO webhook_deliveries (webhook_id, event, payload, status, attempts, last_status, last_error)
		VALUES ($1, 'user.banned', '{}', 'failed', 10, 500, 'HTTP 500')`, id)
	deliveries, _ := srv.Webhooks.Deliveries(t.Context(), id, 10)
	if body := do(t, h, request{path: page, cookie: admin}).Body.String(); !strings.Contains(body, "Resend") {
		t.Errorf("failed delivery without Resend:\n%s", body)
	}
	resend := fmt.Sprintf("%s/deliveries/%d/resend", page, deliveries[0].ID)
	if rec := do(t, h, request{method: http.MethodPost, path: resend, cookie: admin}); rec.Code != http.StatusSeeOther {
		t.Errorf("resend: status = %d", rec.Code)
	}
	if rec := do(t, h, request{method: http.MethodPost, path: resend, cookie: admin}); rec.Code != http.StatusNotFound {
		t.Errorf("resend of a pending delivery: status = %d", rec.Code)
	}

	rec = do(t, h, request{method: http.MethodPost, path: page, cookie: admin,
		form: url.Values{"name": {"Ops 2"}, "url": {receiver.URL}, "events": {"story.deleted"}}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("update: status = %d\n%s", rec.Code, rec.Body)
	}
	if hook, _ := srv.Webhooks.Get(t.Context(), id); hook.Name != "Ops 2" || hook.Enabled || len(hook.Events) != 1 {
		t.Errorf("after update: %+v", hook)
	}

	member := addUser(t, srv, h, "bob@example.com", "bob")
	for _, path := range []string{"/admin/webhooks", page} {
		if rec := do(t, h, request{path: path, cookie: member}); rec.Code != http.StatusForbidden {
			t.Errorf("member on %s: status = %d", path, rec.Code)
		}
	}
	if rec := do(t, h, request{method: http.MethodPost, path: page + "/secret", cookie: member}); rec.Code != http.StatusForbidden {
		t.Errorf("member rotating the secret: status = %d", rec.Code)
	}

	rec = do(t, h, request{method: http.MethodPost, path: page + "/delete", cookie: admin, header: map[string]string{"HX-Request": "true"}})
	if rec.Header().Get("HX-Redirect") != "/admin/webhooks" {
		t.Fatalf("delete: status = %d", rec.Code)
	}
}
