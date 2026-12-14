package webhooks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maclovin/thehackerdispatch/internal/audit"
	"github.com/maclovin/thehackerdispatch/internal/fetch"
	"github.com/maclovin/thehackerdispatch/internal/secretbox"
)

const JobName = "webhooks"

var ErrNotFound = errors.New("webhook not found")

type Service struct {
	pool         *pgxpool.Pool
	box          *secretbox.Box
	client       *fetch.Client
	baseURL      *url.URL
	allowPrivate bool
	logger       *slog.Logger
}

// New takes a client built with the same allowPrivate setting.
func New(pool *pgxpool.Pool, box *secretbox.Box, client *fetch.Client, baseURL *url.URL, allowPrivate bool, logger *slog.Logger) *Service {
	return &Service{pool: pool, box: box, client: client, baseURL: baseURL, allowPrivate: allowPrivate, logger: logger}
}

func (s *Service) AllowPrivate() bool { return s.allowPrivate }

type Webhook struct {
	ID         int64
	Name       string
	URL        string
	Events     []string
	Enabled    bool
	CreatedAt  time.Time
	LastStatus string
}

func (w Webhook) Host() string { return host(w.URL) }

type Delivery struct {
	ID         int64
	Event      string
	Status     string
	Attempts   int
	LastStatus *int
	LastError  string
	CreatedAt  time.Time
	SentAt     *time.Time
}

type Input struct {
	Name    string
	URL     string
	Events  []string
	Enabled bool
}

func (in *Input) Validate(allowPrivate bool) error {
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimSpace(in.URL)
	var errs []error
	if in.Name == "" || len([]rune(in.Name)) > 60 {
		errs = append(errs, errors.New("name must have 1 to 60 characters"))
	}
	u, err := url.Parse(in.URL)
	switch {
	case err != nil || u.Host == "" || u.User != nil || len(in.URL) > 2048:
		errs = append(errs, errors.New("URL must be a full address like https://hooks.example.com/dispatch"))
	case u.Scheme == "https":
	case u.Scheme == "http" && allowPrivate:
	case allowPrivate:
		errs = append(errs, errors.New("URL must start with http:// or https://"))
	default:
		errs = append(errs, errors.New("URL must start with https://"))
	}
	slices.Sort(in.Events)
	in.Events = slices.Compact(in.Events)
	if len(in.Events) == 0 {
		errs = append(errs, errors.New("choose at least one event"))
	}
	for _, e := range in.Events {
		if !Known(e) {
			errs = append(errs, fmt.Errorf("unknown event %q", e))
		}
	}
	return errors.Join(errs...)
}

const columns = `
	w.id, w.name, w.url, w.events, w.enabled, w.created_at,
	coalesce((SELECT status FROM webhook_deliveries WHERE webhook_id = w.id AND attempts > 0 ORDER BY id DESC LIMIT 1), '')
	FROM webhooks w`

func (s *Service) List(ctx context.Context) ([]Webhook, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+columns+" ORDER BY lower(w.name), w.id")
	if err != nil {
		return nil, fmt.Errorf("list webhooks: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Webhook])
}

func (s *Service) Get(ctx context.Context, id int64) (Webhook, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+columns+" WHERE w.id = $1", id)
	if err != nil {
		return Webhook{}, fmt.Errorf("get webhook: %w", err)
	}
	w, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Webhook])
	if errors.Is(err, pgx.ErrNoRows) {
		return Webhook{}, ErrNotFound
	}
	return w, err
}

// Create returns the new webhook's secret. It is only shown once.
func (s *Service) Create(ctx context.Context, in Input, actor audit.Actor) (int64, string, error) {
	if err := in.Validate(s.allowPrivate); err != nil {
		return 0, "", err
	}
	secret := newSecret()
	var id int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO webhooks (name, url, secret, events, enabled) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			in.Name, in.URL, s.box.Seal([]byte(secret)), in.Events, in.Enabled).Scan(&id)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, actor.Entry("webhook.created", target(id), details(in)))
	})
	return id, secret, err
}

func (s *Service) Update(ctx context.Context, id int64, in Input, actor audit.Actor) error {
	if err := in.Validate(s.allowPrivate); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE webhooks SET name = $2, url = $3, events = $4, enabled = $5 WHERE id = $1",
			id, in.Name, in.URL, in.Events, in.Enabled)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, actor.Entry("webhook.updated", target(id), details(in)))
	})
}

func (s *Service) RotateSecret(ctx context.Context, id int64, actor audit.Actor) (string, error) {
	secret := newSecret()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE webhooks SET secret = $2 WHERE id = $1", id, s.box.Seal([]byte(secret)))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, actor.Entry("webhook.secret_rotated", target(id), nil))
	})
	return secret, err
}

func (s *Service) Delete(ctx context.Context, id int64, actor audit.Actor) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, "DELETE FROM webhooks WHERE id = $1 RETURNING name", id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, actor.Entry("webhook.deleted", target(id), map[string]any{"name": name}))
	})
}

func (s *Service) Deliveries(ctx context.Context, webhookID int64, limit int) ([]Delivery, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, event, status, attempts, last_status, last_error, created_at, sent_at
		FROM webhook_deliveries WHERE webhook_id = $1 ORDER BY id DESC LIMIT $2`, webhookID, limit)
	if err != nil {
		return nil, fmt.Errorf("list deliveries: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Delivery])
}

// Resend queues a failed delivery again.
func (s *Service) Resend(ctx context.Context, webhookID, deliveryID int64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE webhook_deliveries SET status = 'pending', attempts = 0, next_attempt_at = now()
		WHERE id = $1 AND webhook_id = $2 AND status = 'failed'`, deliveryID, webhookID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func target(id int64) string { return fmt.Sprintf("webhook:%d", id) }

// details leaves out the URL's path and query, which often carry a token.
func details(in Input) map[string]any {
	return map[string]any{"name": in.Name, "host": host(in.URL), "events": in.Events, "enabled": in.Enabled}
}

func host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

func newSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
