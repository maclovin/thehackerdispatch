package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	maxAttempts = 10
	maxBackoff  = time.Hour
	perRun      = 50
	maxErrorLen = 300
)

type due struct {
	ID        int64
	WebhookID int64
	Event     string
	URL       string
	Secret    []byte
	Payload   json.RawMessage
	CreatedAt time.Time
	Attempts  int
}

// RunOnce sends due deliveries in batches until none are left.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	total := 0
	for {
		sent, more, err := s.sendBatch(ctx)
		total += sent
		if err != nil || !more {
			return total, err
		}
	}
}

// sendBatch reports more when the batch was full.
func (s *Service) sendBatch(ctx context.Context) (int, bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.webhook_id, d.event, w.url, w.secret,
		       CASE WHEN d.payload ? 'story'
		            THEN jsonb_set(d.payload, '{story,url}', to_jsonb($2::text || '/s/' || (d.payload #>> '{story,id}')))
		            ELSE d.payload END,
		       d.created_at, d.attempts
		FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id
		WHERE d.status = 'pending' AND d.next_attempt_at <= now() AND w.enabled
		ORDER BY d.id
		LIMIT $1`, perRun, s.baseURL.String())
	if err != nil {
		return 0, false, fmt.Errorf("list due deliveries: %w", err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
	if err != nil {
		return 0, false, fmt.Errorf("list due deliveries: %w", err)
	}
	sent := 0
	for _, d := range list {
		status, err := s.send(ctx, d)
		if ctx.Err() != nil {
			return sent, false, ctx.Err()
		}
		if err != nil {
			s.logger.Warn("webhook delivery failed", "webhook", d.WebhookID, "delivery", d.ID, "attempt", d.Attempts+1, "err", err)
			if err := s.retry(ctx, d, status, err); err != nil {
				return sent, false, err
			}
			continue
		}
		if _, err := s.pool.Exec(ctx, `
			UPDATE webhook_deliveries SET status = 'sent', sent_at = now(), attempts = attempts + 1, last_status = $2, last_error = ''
			WHERE id = $1`, d.ID, status); err != nil {
			return sent, false, fmt.Errorf("record sent delivery: %w", err)
		}
		sent++
	}
	return sent, len(list) == perRun, nil
}

// Test sends a webhook.test event right away and returns the HTTP status.
func (s *Service) Test(ctx context.Context, id int64) (int, error) {
	d := due{WebhookID: id, Event: TestEvent, CreatedAt: time.Now()}
	var name string
	err := s.pool.QueryRow(ctx, "SELECT name, url, secret FROM webhooks WHERE id = $1", id).Scan(&name, &d.URL, &d.Secret)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	d.Payload, _ = json.Marshal(map[string]any{"webhook": map[string]any{"id": id, "name": name}})
	return s.send(ctx, d)
}

// send returns the HTTP status, or 0 when there was no response.
func (s *Service) send(ctx context.Context, d due) (int, error) {
	secret, err := s.box.Open(d.Secret)
	if err != nil {
		return 0, err
	}
	body, err := json.Marshal(struct {
		ID        int64           `json:"id"`
		Event     string          `json:"event"`
		CreatedAt time.Time       `json:"created_at"`
		Data      json.RawMessage `json:"data"`
	}{d.ID, d.Event, d.CreatedAt.UTC(), d.Payload})
	if err != nil {
		return 0, err
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("X-Dispatch-Event", d.Event)
	header.Set("X-Dispatch-Delivery", strconv.FormatInt(d.ID, 10))
	header.Set("X-Dispatch-Signature", Sign(secret, time.Now(), body))
	resp, err := s.client.Post(ctx, d.URL, header, body)
	if err != nil {
		// url.Error repeats the URL, which can hold a token.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return 0, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// Sign returns the X-Dispatch-Signature value: HMAC-SHA256 of "<unix time>.<body>".
func Sign(secret []byte, t time.Time, body []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) retry(ctx context.Context, d due, status int, cause error) error {
	var lastStatus *int
	if status != 0 {
		lastStatus = &status
	}
	if d.Attempts+1 >= maxAttempts {
		_, err := s.pool.Exec(ctx, `
			UPDATE webhook_deliveries SET status = 'failed', attempts = attempts + 1, last_status = $2, last_error = $3
			WHERE id = $1`, d.ID, lastStatus, truncate(cause.Error(), maxErrorLen))
		return err
	}
	wait := min(time.Minute<<d.Attempts, maxBackoff)
	_, err := s.pool.Exec(ctx, `
		UPDATE webhook_deliveries SET attempts = attempts + 1, last_status = $2, last_error = $3,
			next_attempt_at = now() + make_interval(secs => $4)
		WHERE id = $1`, d.ID, lastStatus, truncate(cause.Error(), maxErrorLen), wait.Seconds())
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 { // don't cut a UTF-8 character in half
		n--
	}
	return s[:n]
}
