package webhooks

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Each insert adds one delivery per enabled webhook subscribed to the event. The sender adds story.url.

const storyObject = `jsonb_build_object(
	'id', s.id, 'title', s.title, 'tldr', s.tldr, 'section', sec.name, 'link', l.url,
	'critical', s.priority = 'critical', 'submitted_by', u.nickname, 'published_at', s.published_at)`

const storyFrom = `
	FROM stories s JOIN sections sec ON sec.id = s.section_id
	LEFT JOIN story_links l ON l.story_id = s.id AND l.is_primary
	LEFT JOIN users u ON u.id = s.submitted_by`

func StoryPublished(ctx context.Context, tx pgx.Tx, storyID int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO webhook_deliveries (webhook_id, event, payload)
		SELECT w.id, 'story.published', jsonb_build_object('story', `+storyObject+`)`+storyFrom+`
		JOIN webhooks w ON w.enabled AND 'story.published' = ANY (w.events)
		WHERE s.id = $1`, storyID)
	return err
}

func StoryUpdated(ctx context.Context, tx pgx.Tx, updateID int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO webhook_deliveries (webhook_id, event, payload)
		SELECT w.id, 'story.updated', jsonb_build_object('story', `+storyObject+`,
			'update', jsonb_build_object('note', up.note, 'url', up.url))`+storyFrom+`
		JOIN story_updates up ON up.story_id = s.id
		JOIN webhooks w ON w.enabled AND 'story.updated' = ANY (w.events)
		WHERE up.id = $1`, updateID)
	return err
}

func CommentCreated(ctx context.Context, tx pgx.Tx, commentID int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO webhook_deliveries (webhook_id, event, payload)
		SELECT w.id, 'comment.created', jsonb_build_object(
			'story', jsonb_build_object('id', s.id, 'title', s.title),
			'comment', jsonb_build_object('id', c.id, 'parent_id', c.parent_id, 'author', cu.nickname, 'body', c.body_md))
		FROM comments c JOIN stories s ON s.id = c.story_id
		LEFT JOIN users cu ON cu.id = c.user_id
		JOIN webhooks w ON w.enabled AND 'comment.created' = ANY (w.events)
		WHERE c.id = $1`, commentID)
	return err
}
