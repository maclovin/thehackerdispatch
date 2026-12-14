package publish

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maclovin/thehackerdispatch/internal/audit"
	"github.com/maclovin/thehackerdispatch/internal/notify"
	"github.com/maclovin/thehackerdispatch/internal/settings"
	"github.com/maclovin/thehackerdispatch/internal/webhooks"
)

const (
	MaxTitleChars     = 200
	MaxTextChars      = 5000
	MaxURLChars       = 2048
	SubmissionsPerDay = 5
)

var (
	ErrBadURL    = errors.New("the link must be a full http or https address")
	ErrBadTitle  = fmt.Errorf("the title needs 1 to %d characters", MaxTitleChars)
	ErrLongText  = fmt.Errorf("the text is limited to %d characters", MaxTextChars)
	ErrNoSection = errors.New("choose a section")
	ErrTooMany   = fmt.Errorf("you can post %d stories every 24 hours; try again later", SubmissionsPerDay)
)

// DuplicateError means the link is already on the board.
type DuplicateError struct{ StoryID int64 }

func (e DuplicateError) Error() string { return "this link is already on the board" }

type Submission struct {
	URL       string
	Title     string
	Text      string
	SectionID int64
}

// Clean normalizes a submission and checks it, without the database.
func (in Submission) Clean() (Submission, error) {
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return in, ErrBadURL
	}
	in.URL = u.String()
	if len(in.URL) > MaxURLChars {
		return in, ErrBadURL
	}
	in.Title = strings.Join(strings.Fields(in.Title), " ")
	if n := utf8.RuneCountInString(in.Title); n == 0 || n > MaxTitleChars {
		return in, ErrBadTitle
	}
	in.Text = strings.TrimSpace(strings.ReplaceAll(in.Text, "\r\n", "\n"))
	if utf8.RuneCountInString(in.Text) > MaxTextChars {
		return in, ErrLongText
	}
	if in.SectionID <= 0 {
		return in, ErrNoSection
	}
	return in, nil
}

// Submit publishes a story posted by a person, right away and without the LLM.
// It counts toward the daily cap like any published story, but isn't held by it.
func Submit(ctx context.Context, pool *pgxpool.Pool, content settings.Content, actor audit.Actor, in Submission) (int64, error) {
	in, err := in.Clean()
	if err != nil {
		return 0, err
	}
	var id int64
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Locks the author's row so parallel posts can't pass the daily limit.
		var recent int
		err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM stories WHERE submitted_by = u.id AND created_at > now() - interval '24 hours')
			FROM users u WHERE u.id = $1 FOR UPDATE`, actor.ID).Scan(&recent)
		if err != nil {
			return err
		}
		if recent >= SubmissionsPerDay {
			return ErrTooMany
		}
		var existing int64
		err = tx.QueryRow(ctx, `
			SELECT s.id FROM story_links l JOIN stories s ON s.id = l.story_id
			WHERE l.url = $1 AND s.status = 'published' AND (s.expires_at IS NULL OR s.expires_at > now())
			LIMIT 1`, in.URL).Scan(&existing)
		if err == nil {
			return DuplicateError{StoryID: existing}
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		now := time.Now()
		err = tx.QueryRow(ctx, `
			INSERT INTO stories (status, title, summary_md, section_id, published_at, expires_at, submitted_by)
			SELECT 'published', $1, $2, id, $4, $5, $6 FROM sections WHERE id = $3
			RETURNING id`, in.Title, in.Text, in.SectionID, now, content.ExpiresAt(now), actor.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSection
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO story_links (story_id, url, title, is_primary) VALUES ($1, $2, $3, true)",
			id, in.URL, in.Title); err != nil {
			return err
		}
		if err := notify.EnqueuePost(ctx, tx, id); err != nil {
			return err
		}
		if err := webhooks.StoryPublished(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, actor.Entry("story.submitted", fmt.Sprintf("story:%d", id), map[string]any{"url": in.URL}))
	})
	return id, err
}
