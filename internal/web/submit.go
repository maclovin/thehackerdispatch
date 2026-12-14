package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/maclovin/thehackerdispatch/internal/publish"
	"github.com/maclovin/thehackerdispatch/internal/sources"
)

func (s *Server) addSubmitRoutes(mux *http.ServeMux) {
	poster := func(h http.HandlerFunc) http.Handler { return s.requireUser(s.requirePoster(h)) }
	mux.Handle("GET /submit", poster(s.handleSubmitPage))
	mux.Handle("POST /submit", poster(s.handleSubmit))
}

func (s *Server) requirePoster(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if me, _ := currentUser(r); !me.CanPostStories() {
			s.renderError(w, r, http.StatusForbidden, "Posting stories isn't enabled for your account. Ask an admin.")
			return
		}
		next(w, r)
	}
}

type submitPage struct {
	Form      publish.Submission
	Sections  []sources.Section
	Error     string
	Duplicate int64
	MaxTitle  int
	MaxText   int
	MaxPerDay int
}

func (s *Server) handleSubmitPage(w http.ResponseWriter, r *http.Request) {
	s.renderSubmit(w, r, http.StatusOK, publish.Submission{}, nil)
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sectionID, _ := strconv.ParseInt(r.PostFormValue("section"), 10, 64)
	in := publish.Submission{
		URL:       r.PostFormValue("url"),
		Title:     r.PostFormValue("title"),
		Text:      r.PostFormValue("text"),
		SectionID: sectionID,
	}
	content, err := s.Settings.Content(ctx)
	if err != nil {
		s.Logger.Error("load content settings, using defaults", "err", err)
	}
	me, _ := currentUser(r)
	id, err := publish.Submit(ctx, s.Pool, content, me.Actor(), in)
	if err != nil {
		s.renderSubmit(w, r, 0, in, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/s/%d", id), http.StatusSeeOther)
}

func (s *Server) renderSubmit(w http.ResponseWriter, r *http.Request, status int, form publish.Submission, err error) {
	page := submitPage{Form: form, MaxTitle: publish.MaxTitleChars, MaxText: publish.MaxTextChars, MaxPerDay: publish.SubmissionsPerDay}
	var dup publish.DuplicateError
	switch {
	case err == nil:
	case errors.As(err, &dup):
		status, page.Error, page.Duplicate = http.StatusUnprocessableEntity, dup.Error(), dup.StoryID
	case errors.Is(err, publish.ErrTooMany):
		status, page.Error = http.StatusTooManyRequests, err.Error()
	case errors.Is(err, publish.ErrBadURL), errors.Is(err, publish.ErrBadTitle),
		errors.Is(err, publish.ErrLongText), errors.Is(err, publish.ErrNoSection):
		status, page.Error = http.StatusUnprocessableEntity, err.Error()
	default:
		s.serverError(w, r, err)
		return
	}
	sections, err := s.Sources.Sections(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	page.Sections = sections
	s.render(w, r, status, "submit", "Submit a story", page)
}
