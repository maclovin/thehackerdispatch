package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maclovin/thehackerdispatch/internal/audit"
	"github.com/maclovin/thehackerdispatch/internal/fetch"
	"github.com/maclovin/thehackerdispatch/internal/secretbox"
	"github.com/maclovin/thehackerdispatch/internal/store/storetest"
)

func TestSign(t *testing.T) {
	got := Sign([]byte("whsec-test"), time.Unix(1700000000, 0), []byte(`{"id":1}`))
	want := "t=1700000000,v1=5c7c76af77af443a710729c69dbfac6394ac5b78aa21a360d1cd2a71077fc9cf"
	if got != want {
		t.Errorf("Sign = %q, want %q", got, want)
	}
}

func TestInputValidate(t *testing.T) {
	ok := Input{Name: " Ops ", URL: "https://hooks.example.com/x", Events: []string{"story.published", "story.published"}}
	if err := ok.Validate(false); err != nil {
		t.Fatalf("valid input: %v", err)
	}
	if ok.Name != "Ops" || len(ok.Events) != 1 {
		t.Errorf("not cleaned: %+v", ok)
	}
	tests := []struct {
		name  string
		in    Input
		allow bool
		want  string
	}{
		{"no name", Input{URL: "https://h.example/x", Events: []string{"story.published"}}, false, "name"},
		{"http", Input{Name: "a", URL: "http://h.example/x", Events: []string{"story.published"}}, false, "https://"},
		{"userinfo", Input{Name: "a", URL: "https://u:p@h.example/x", Events: []string{"story.published"}}, true, "full address"},
		{"no events", Input{Name: "a", URL: "https://h.example/x"}, false, "at least one event"},
		{"unknown event", Input{Name: "a", URL: "https://h.example/x", Events: []string{"webhook.test"}}, false, "unknown event"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.in.Validate(tt.allow); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
	private := Input{Name: "a", URL: "http://10.0.0.5/x", Events: []string{"story.published"}}
	if err := private.Validate(true); err != nil {
		t.Errorf("http with private addresses allowed: %v", err)
	}
}

type receiver struct {
	mu       sync.Mutex
	status   []int
	requests []*http.Request
	bodies   [][]byte
}

func (rc *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	rc.requests = append(rc.requests, r)
	rc.bodies = append(rc.bodies, body)
	status := http.StatusNoContent
	if len(rc.status) > 0 {
		status, rc.status = rc.status[0], rc.status[1:]
	}
	if status == http.StatusFound {
		http.Redirect(w, r, "/elsewhere", status)
		return
	}
	w.WriteHeader(status)
}

func setup(t *testing.T) (*Service, *pgxpool.Pool, *receiver, string) {
	pool := storetest.New(t)
	box, _ := secretbox.New(bytes.Repeat([]byte{1}, 32))
	rc := &receiver{}
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	base, _ := url.Parse("https://news.example.com")
	client := fetch.New(fetch.Options{AllowPrivate: true})
	return New(pool, box, client, base, true, slog.New(slog.NewTextHandler(io.Discard, nil))), pool, rc, srv.URL
}

var admin = audit.Actor{Label: "admin"}

func deliveries(t *testing.T, pool *pgxpool.Pool) map[string]int {
	t.Helper()
	rows, err := pool.Query(context.Background(), "SELECT event, count(*)::int FROM webhook_deliveries GROUP BY event")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for rows.Next() {
		var e string
		var n int
		if err := rows.Scan(&e, &n); err != nil {
			t.Fatal(err)
		}
		got[e] = n
	}
	return got
}

func TestAuditedEventsQueueDeliveries(t *testing.T) {
	s, pool, _, url := setup(t)
	ctx := context.Background()
	if _, _, err := s.Create(ctx, Input{Name: "on", URL: url, Events: []string{"channel.created", "webhook.updated"}, Enabled: true}, admin); err != nil {
		t.Fatal(err)
	}
	off, _, err := s.Create(ctx, Input{Name: "off", URL: url, Events: []string{"channel.created"}}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if err := audit.Record(ctx, pool, admin.Entry("channel.created", "channel:1", map[string]any{"name": "sec"})); err != nil {
		t.Fatal(err)
	}
	if err := audit.Record(ctx, pool, admin.Entry("channel.deleted", "channel:1", nil)); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, off, Input{Name: "off", URL: url + "/path?token=abc", Events: []string{"channel.created"}}, admin); err != nil {
		t.Fatal(err)
	}
	got := deliveries(t, pool)
	if got["channel.created"] != 1 || got["channel.deleted"] != 0 || got["webhook.updated"] != 1 {
		t.Errorf("deliveries = %v, want one channel.created (enabled webhook only) and one webhook.updated", got)
	}

	var payload string
	if err := pool.QueryRow(ctx, "SELECT payload::text FROM webhook_deliveries WHERE event = 'webhook.updated'").Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload, "token") || strings.Contains(payload, "secret") {
		t.Errorf("payload leaks the URL path or secret: %s", payload)
	}
}

func TestRunOnce(t *testing.T) {
	s, pool, rc, url := setup(t)
	ctx := context.Background()
	id, secret, err := s.Create(ctx, Input{Name: "ops", URL: url, Events: []string{"settings.updated"}, Enabled: true}, admin)
	if err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := pool.QueryRow(ctx, "SELECT secret FROM webhooks WHERE id = $1", id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte(secret)) {
		t.Error("secret stored in clear")
	}

	if err := audit.Record(ctx, pool, admin.Entry("settings.updated", "settings:auth", nil)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("RunOnce = %d, %v", n, err)
	}
	r, body := rc.requests[0], rc.bodies[0]
	if r.Method != http.MethodPost || r.Header.Get("X-Dispatch-Event") != "settings.updated" || r.Header.Get("Content-Type") != "application/json" {
		t.Errorf("request: %s %v", r.Method, r.Header)
	}
	var sent struct {
		ID    int64  `json:"id"`
		Event string `json:"event"`
		Data  struct {
			Actor  string `json:"actor"`
			Target string `json:"target"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &sent); err != nil || sent.Event != "settings.updated" || sent.Data.Target != "settings:auth" || sent.Data.Actor != "admin" {
		t.Errorf("body = %s (%v)", body, err)
	}
	if r.Header.Get("X-Dispatch-Delivery") == "" || r.Header.Get("X-Dispatch-Delivery") != jsonID(sent.ID) {
		t.Errorf("X-Dispatch-Delivery = %q, body id %d", r.Header.Get("X-Dispatch-Delivery"), sent.ID)
	}
	ts, sig, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("X-Dispatch-Signature"), "t="), ",v1=")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	if want := hex.EncodeToString(mac.Sum(nil)); sig != want {
		t.Errorf("signature %q, want %q", sig, want)
	}

	// A 500 and a redirect are failures, retried later; the redirect isn't followed.
	rc.status = []int{http.StatusInternalServerError, http.StatusFound}
	for range 2 {
		if err := audit.Record(ctx, pool, admin.Entry("settings.updated", "settings:auth", nil)); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.RunOnce(ctx); err != nil || n != 0 {
		t.Fatalf("RunOnce with failures = %d, %v", n, err)
	}
	if len(rc.requests) != 3 {
		t.Errorf("%d requests, want 3 (redirect not followed)", len(rc.requests))
	}
	var pending int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM webhook_deliveries
		WHERE status = 'pending' AND attempts = 1 AND last_status IN (500, 302) AND next_attempt_at > now()`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 2 {
		t.Errorf("%d deliveries waiting to retry, want 2", pending)
	}

	// The last attempt marks it failed; Resend queues it again.
	storetest.MustExec(t, pool, "UPDATE webhook_deliveries SET attempts = $1, next_attempt_at = now() WHERE status = 'pending'", maxAttempts-1)
	rc.status = []int{http.StatusBadGateway, http.StatusBadGateway}
	if _, err := s.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := s.Deliveries(ctx, id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if list[0].Status != "failed" || list[0].LastError != "HTTP 502" {
		t.Fatalf("latest delivery = %+v, want failed with HTTP 502", list[0])
	}
	if err := s.Resend(ctx, id, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RunOnce(ctx); err != nil || n != 1 {
		t.Errorf("RunOnce after Resend = %d, %v", n, err)
	}
	if err := s.Resend(ctx, id, list[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resend of a sent delivery: err = %v, want ErrNotFound", err)
	}
}

func TestTest(t *testing.T) {
	s, _, rc, url := setup(t)
	ctx := context.Background()
	id, _, err := s.Create(ctx, Input{Name: "ops", URL: url, Events: []string{"story.published"}}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if status, err := s.Test(ctx, id); err != nil || status != http.StatusNoContent {
		t.Fatalf("Test = %d, %v", status, err)
	}
	if got := rc.requests[0].Header.Get("X-Dispatch-Event"); got != TestEvent {
		t.Errorf("event = %q, want %q", got, TestEvent)
	}
	rc.status = []int{http.StatusUnauthorized}
	if status, err := s.Test(ctx, id); err == nil || status != http.StatusUnauthorized {
		t.Errorf("Test against a 401 = %d, %v", status, err)
	}
}

func TestContentEvents(t *testing.T) {
	s, pool, rc, url := setup(t)
	ctx := context.Background()
	if _, _, err := s.Create(ctx, Input{Name: "all", URL: url, Enabled: true,
		Events: []string{"story.published", "story.updated", "comment.created"}}, admin); err != nil {
		t.Fatal(err)
	}
	var storyID, userID, updateID, commentID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (auth_mode, email, nickname, role) VALUES ('local', 'bob@example.com', 'bob', 'member') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO stories (title, section_id, status, priority, published_at, submitted_by)
		VALUES ('Big bug', 1, 'published', 'critical', now(), $1) RETURNING id`, userID).Scan(&storyID); err != nil {
		t.Fatal(err)
	}
	storetest.MustExec(t, pool, "INSERT INTO story_links (story_id, url, title, is_primary) VALUES ($1, 'https://vendor.example/a', 't', true)", storyID)
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := StoryPublished(ctx, tx, storyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "INSERT INTO story_updates (story_id, note, url) VALUES ($1, 'patched', 'https://vendor.example/b') RETURNING id", storyID).Scan(&updateID); err != nil {
			return err
		}
		if err := StoryUpdated(ctx, tx, updateID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "INSERT INTO comments (story_id, user_id, body_md) VALUES ($1, $2, 'nice') RETURNING id", storyID, userID).Scan(&commentID); err != nil {
			return err
		}
		return CommentCreated(ctx, tx, commentID)
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	rows, err := pool.Query(ctx, "SELECT event, payload::text FROM webhook_deliveries")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var e, p string
		if err := rows.Scan(&e, &p); err != nil {
			t.Fatal(err)
		}
		got[e] = p
	}
	for event, want := range map[string][]string{
		"story.published": {`"title": "Big bug"`, `"critical": true`, `"submitted_by": "bob"`, `"link": "https://vendor.example/a"`},
		"story.updated":   {`"note": "patched"`, `"url": "https://vendor.example/b"`},
		"comment.created": {`"author": "bob"`, `"body": "nice"`},
	} {
		for _, w := range want {
			if !strings.Contains(got[event], w) {
				t.Errorf("%s payload %s, want it to contain %s", event, got[event], w)
			}
		}
	}

	// The sender adds the story's address on the board.
	if n, err := s.RunOnce(ctx); err != nil || n != 3 {
		t.Fatalf("RunOnce = %d, %v", n, err)
	}
	for i, r := range rc.requests {
		if r.Header.Get("X-Dispatch-Event") == "story.published" && !bytes.Contains(rc.bodies[i], []byte(`"url":"https://news.example.com/s/`+jsonID(storyID)+`"`)) {
			t.Errorf("story.published body has no board URL: %s", rc.bodies[i])
		}
	}
}

func jsonID(id int64) string { b, _ := json.Marshal(id); return string(b) }
