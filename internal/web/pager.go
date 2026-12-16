package web

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Page sizes follow each list's row height.
const (
	boardLimit     = 100
	storiesLimit   = 50 // admin rows also carry a button
	usersLimit     = 20 // the add form sits below the table
	sourcesLimit   = 50
	decisionsLimit = 25 // reasons run up to 300 characters
)

// pager is one page of a list. Dated lists link to newer and older pages.
type pager struct {
	Page  int
	Size  int
	Total int
	Dated bool
	Prev  string
	Next  string
}

func newPager(r *http.Request, size, total int, dated bool) pager {
	p := pager{Page: pageNumber(r), Size: size, Total: total, Dated: dated}
	if p.Page > 1 {
		p.Prev = pageURL(r, p.Page-1)
	}
	if p.Page*size < total {
		p.Next = pageURL(r, p.Page+1)
	}
	return p
}

// Skip is the number of rows before the page.
func (p pager) Skip() int { return (p.Page - 1) * p.Size }

// Offset is the rank of the page's first row, starting at 1.
func (p pager) Offset() int { return p.Skip() + 1 }

func (p pager) Pages() int { return max(1, (p.Total+p.Size-1)/p.Size) }

func pageNumber(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || n < 1 {
		return 1
	}
	return n
}

func pageURL(r *http.Request, n int) string {
	q := r.URL.Query()
	q.Del("page")
	if n > 1 {
		q.Set("page", strconv.Itoa(n))
	}
	if len(q) == 0 {
		return r.URL.Path
	}
	return r.URL.Path + "?" + q.Encode()
}

// liveStories lists one page of the board, newest first. No sections means all of them.
func (s *Server) liveStories(ctx context.Context, r *http.Request, size int, sections []string) ([]boardStory, pager, error) {
	if sections == nil {
		sections = []string{}
	}
	var total int
	err := s.Pool.QueryRow(ctx, `
		SELECT count(*) FROM stories s JOIN sections sec ON sec.id = s.section_id
		WHERE s.status = 'published' AND (s.expires_at IS NULL OR s.expires_at > now())
		  AND (cardinality($1::text[]) = 0 OR sec.slug = ANY($1))`, sections).Scan(&total)
	p := newPager(r, size, total, true)
	if err != nil {
		return nil, p, err
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT s.id, s.title, sec.name, coalesce(l.url, ''), s.published_at, s.expires_at, s.priority = 'critical',
		       (SELECT count(*) FROM story_links WHERE story_id = s.id), s.comment_count,
		       CASE WHEN s.submitted_by IS NULL THEN '' ELSE coalesce(u.nickname, '[deleted]') END
		FROM stories s
		JOIN sections sec ON sec.id = s.section_id
		LEFT JOIN story_links l ON l.story_id = s.id AND l.is_primary
		LEFT JOIN users u ON u.id = s.submitted_by
		WHERE s.status = 'published' AND (s.expires_at IS NULL OR s.expires_at > now())
		  AND (cardinality($3::text[]) = 0 OR sec.slug = ANY($3))
		ORDER BY s.published_at DESC, s.id DESC
		LIMIT $1 OFFSET $2`, p.Size, p.Skip(), sections)
	if err != nil {
		return nil, p, err
	}
	stories, err := pgx.CollectRows(rows, pgx.RowToStructByPos[boardStory])
	return stories, p, err
}
