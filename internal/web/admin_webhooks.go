package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/maclovin/thehackerdispatch/internal/jobs"
	"github.com/maclovin/thehackerdispatch/internal/webhooks"
)

const recentDeliveries = 50

func (s *Server) addAdminWebhookRoutes(mux *http.ServeMux) {
	admin := func(h http.HandlerFunc) http.Handler { return s.requireAdmin(h) }
	mux.Handle("GET /admin/webhooks", admin(s.handleWebhooks))
	mux.Handle("POST /admin/webhooks", admin(s.handleWebhookCreate))
	mux.Handle("GET /admin/webhooks/{id}", admin(s.handleWebhook))
	mux.Handle("POST /admin/webhooks/{id}", admin(s.handleWebhookUpdate))
	mux.Handle("POST /admin/webhooks/{id}/secret", admin(s.handleWebhookSecret))
	mux.Handle("POST /admin/webhooks/{id}/test", admin(s.handleWebhookTest))
	mux.Handle("POST /admin/webhooks/{id}/delete", admin(s.handleWebhookDelete))
	mux.Handle("POST /admin/webhooks/{id}/deliveries/{delivery}/resend", admin(s.handleDeliveryResend))
}

type webhookForm struct {
	Input        webhooks.Input
	Groups       []webhooks.Group
	Selected     map[string]bool
	AllowPrivate bool
	Errors       []string
}

func (s *Server) newWebhookForm(in webhooks.Input, err error) webhookForm {
	f := webhookForm{Input: in, Groups: webhooks.Groups, Selected: map[string]bool{}, AllowPrivate: s.Webhooks.AllowPrivate()}
	for _, e := range in.Events {
		f.Selected[e] = true
	}
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		for _, e := range joined.Unwrap() {
			f.Errors = append(f.Errors, e.Error())
		}
	}
	return f
}

type webhooksPage struct {
	Webhooks []webhooks.Webhook
	Form     webhookForm
}

func (s *Server) handleWebhooks(w http.ResponseWriter, r *http.Request) {
	s.renderWebhooks(w, r, http.StatusOK, s.newWebhookForm(webhooks.Input{Enabled: true}, nil))
}

func (s *Server) renderWebhooks(w http.ResponseWriter, r *http.Request, status int, form webhookForm) {
	list, err := s.Webhooks.List(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, status, "admin_webhooks", "Webhooks", webhooksPage{Webhooks: list, Form: form})
}

func (s *Server) handleWebhookCreate(w http.ResponseWriter, r *http.Request) {
	in := webhookInput(r)
	user, _ := currentUser(r)
	id, secret, err := s.Webhooks.Create(r.Context(), in, user.Actor())
	if form := s.newWebhookForm(in, err); form.Errors != nil {
		s.renderWebhooks(w, r, http.StatusUnprocessableEntity, form)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.renderSecret(w, r, id, "Webhook added", secret)
}

type webhookPage struct {
	Webhook    webhooks.Webhook
	Form       webhookForm
	Deliveries []webhooks.Delivery
}

func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	hook, ok := s.webhookFromPath(w, r)
	if !ok {
		return
	}
	in := webhooks.Input{Name: hook.Name, URL: hook.URL, Events: hook.Events, Enabled: hook.Enabled}
	s.renderWebhook(w, r, http.StatusOK, hook, s.newWebhookForm(in, nil))
}

func (s *Server) renderWebhook(w http.ResponseWriter, r *http.Request, status int, hook webhooks.Webhook, form webhookForm) {
	deliveries, err := s.Webhooks.Deliveries(r.Context(), hook.ID, recentDeliveries)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, status, "admin_webhook", hook.Name, webhookPage{Webhook: hook, Form: form, Deliveries: deliveries})
}

func (s *Server) handleWebhookUpdate(w http.ResponseWriter, r *http.Request) {
	hook, ok := s.webhookFromPath(w, r)
	if !ok {
		return
	}
	in := webhookInput(r)
	user, _ := currentUser(r)
	err := s.Webhooks.Update(r.Context(), hook.ID, in, user.Actor())
	if form := s.newWebhookForm(in, err); form.Errors != nil {
		s.renderWebhook(w, r, http.StatusUnprocessableEntity, hook, form)
		return
	}
	switch {
	case errors.Is(err, webhooks.ErrNotFound):
		s.renderError(w, r, http.StatusNotFound, "Webhook not found.")
	case err != nil:
		s.serverError(w, r, err)
	default:
		http.Redirect(w, r, "/admin/webhooks", http.StatusSeeOther)
	}
}

func (s *Server) handleWebhookSecret(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	user, _ := currentUser(r)
	secret, err := s.Webhooks.RotateSecret(r.Context(), id, user.Actor())
	switch {
	case errors.Is(err, webhooks.ErrNotFound):
		s.renderError(w, r, http.StatusNotFound, "Webhook not found.")
	case err != nil:
		s.serverError(w, r, err)
	default:
		s.renderSecret(w, r, id, "New webhook secret", secret)
	}
}

type shownSecret struct {
	Heading  string
	Secret   string
	Continue string
}

func (s *Server) renderSecret(w http.ResponseWriter, r *http.Request, id int64, heading, secret string) {
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, http.StatusOK, "webhook_secret", heading,
		shownSecret{Heading: heading, Secret: secret, Continue: fmt.Sprintf("/admin/webhooks/%d", id)})
}

func (s *Server) handleWebhookTest(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	status, err := s.Webhooks.Test(r.Context(), id)
	result := testResult{OK: true, Message: fmt.Sprintf("HTTP %d", status)}
	if err != nil {
		result = testResult{Message: err.Error()}
	}
	s.renderFragment(w, http.StatusOK, "test_result", result)
}

func (s *Server) handleWebhookDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	user, _ := currentUser(r)
	err := s.Webhooks.Delete(r.Context(), id, user.Actor())
	switch {
	case errors.Is(err, webhooks.ErrNotFound):
		s.renderError(w, r, http.StatusNotFound, "Webhook not found.")
	case err != nil:
		s.serverError(w, r, err)
	default:
		redirect(w, r, "/admin/webhooks")
	}
}

func (s *Server) handleDeliveryResend(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	delivery, _ := strconv.ParseInt(r.PathValue("delivery"), 10, 64)
	err := s.Webhooks.Resend(r.Context(), id, delivery)
	switch {
	case errors.Is(err, webhooks.ErrNotFound):
		s.renderError(w, r, http.StatusNotFound, "Delivery not found, or it hasn't failed.")
		return
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	if err := jobs.RunSoon(r.Context(), s.Pool, webhooks.JobName); err != nil {
		s.Logger.Warn("schedule webhook delivery", "err", err)
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/webhooks/%d", id), http.StatusSeeOther)
}

func (s *Server) webhookFromPath(w http.ResponseWriter, r *http.Request) (webhooks.Webhook, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	hook, err := s.Webhooks.Get(r.Context(), id)
	if errors.Is(err, webhooks.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "Webhook not found.")
		return hook, false
	}
	if err != nil {
		s.serverError(w, r, err)
		return hook, false
	}
	return hook, true
}

func webhookInput(r *http.Request) webhooks.Input {
	r.ParseForm()
	return webhooks.Input{
		Name:    r.PostFormValue("name"),
		URL:     r.PostFormValue("url"),
		Events:  r.PostForm["events"],
		Enabled: r.PostFormValue("enabled") != "",
	}
}
