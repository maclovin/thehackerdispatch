package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/maclovin/thehackerdispatch/internal/audit"
)

func (s *Server) addAdminStoryRoutes(mux *http.ServeMux) {
	admin := func(h http.HandlerFunc) http.Handler { return s.requireAdmin(h) }
	mux.Handle("GET /admin/stories", admin(s.handleStories))
	mux.Handle("POST /admin/stories/{id}/delete", admin(s.handleStoryDelete))
}

type storiesPage struct {
	Stories []boardStory
	Pager   pager
}

func (s *Server) handleStories(w http.ResponseWriter, r *http.Request) {
	list, pages, err := s.liveStories(r.Context(), r, storiesLimit, nil)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(list) == 0 && pages.Page > 1 {
		s.renderError(w, r, http.StatusNotFound, "This page doesn't exist.")
		return
	}
	s.render(w, r, http.StatusOK, "admin_stories", "Stories", storiesPage{Stories: list, Pager: pages})
}

func (s *Server) handleStoryDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	user, _ := currentUser(r)
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var title string
		if err := tx.QueryRow(ctx, "DELETE FROM stories WHERE id = $1 RETURNING title", id).Scan(&title); err != nil {
			return err
		}
		return audit.Record(ctx, tx, user.Actor().Entry("story.deleted", fmt.Sprintf("story:%d", id), map[string]any{"title": title}))
	})
	if errors.Is(err, pgx.ErrNoRows) {
		s.renderError(w, r, http.StatusNotFound, "This story doesn't exist, or it has expired.")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	back := "/admin/stories"
	if n := pageNumber(r); n > 1 {
		back += "?page=" + strconv.Itoa(n)
	}
	redirect(w, r, back)
}
