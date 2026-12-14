package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/maclovin/thehackerdispatch/internal/auth"
)

const sessionCookie = "hd_session"

type userKey struct{}

func currentUser(r *http.Request) (auth.User, bool) {
	u, ok := r.Context().Value(userKey{}).(auth.User)
	return u, ok
}

func (s *Server) requireUser(next http.Handler) http.Handler {
	return s.withUser(next, false)
}

// readable lets visitors without a session in when the board is public.
func (s *Server) readable(next http.Handler) http.Handler {
	return s.withUser(next, true)
}

func (s *Server) withUser(next http.Handler, public bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			user, err := s.Auth.Authenticate(r.Context(), c.Value)
			if err == nil {
				switch {
				case user.MustRotate && !onAccountPages(r):
					redirect(w, r, "/account/password")
				case user.Nickname == "" && !onAccountPages(r):
					redirect(w, r, "/account")
				default:
					next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
				}
				return
			}
			if !errors.Is(err, auth.ErrNoSession) {
				s.Logger.Error("authenticate session", "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
		}
		if public && s.publicRead(r) {
			next.ServeHTTP(w, r)
			return
		}
		s.redirectToSignIn(w, r)
	})
}

func (s *Server) publicRead(r *http.Request) bool {
	cfg, err := s.Settings.Auth(r.Context())
	if err != nil {
		s.Logger.Error("load auth settings", "err", err)
	}
	return cfg.PublicRead
}

func onAccountPages(r *http.Request) bool {
	return r.URL.Path == "/sign-out" || r.URL.Path == "/account" || strings.HasPrefix(r.URL.Path, "/account/")
}

func sessionToken(r *http.Request) string {
	if c, err := r.Cookie(sessionCookie); err == nil {
		return c.Value
	}
	return ""
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return s.requireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, _ := currentUser(r); !u.IsAdmin() {
			s.renderError(w, r, http.StatusForbidden, "This page is for admins.")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func (s *Server) redirectToSignIn(w http.ResponseWriter, r *http.Request) {
	target := "/sign-in"
	if r.Method == http.MethodGet && r.URL.Path != "/" {
		target += "?next=" + url.QueryEscape(r.URL.RequestURI())
	}
	// htmx would swap the sign-in page into a fragment; ask it to load the whole page instead.
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// safeNext keeps redirects on this site. Browsers drop tabs and newlines
// from URLs, so "/\t/evil.com" would become "//evil.com".
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, `/\`) {
		return "/"
	}
	for _, c := range next {
		if c < 0x20 || c == 0x7f {
			return "/"
		}
	}
	if u, err := url.Parse(next); err != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return next
}

func (s *Server) setSessionCookie(w http.ResponseWriter, value string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.BaseURL != nil && s.BaseURL.Scheme == "https",
		SameSite: http.SameSiteLaxMode,
	})
}

type signInPage struct {
	Email  string
	Next   string
	Error  string
	SSO    bool
	Public bool
}

func (s *Server) handleSignInPage(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if _, err := s.Auth.Authenticate(r.Context(), c.Value); err == nil {
			http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
			return
		}
	}
	// Only known codes: a free-text message in the URL could be used for phishing.
	page := signInPage{Next: safeNext(r.URL.Query().Get("next")), SSO: s.SSO != nil, Error: ssoErrors[r.URL.Query().Get("error")],
		Public: s.publicRead(r)}
	s.render(w, r, http.StatusOK, "sign_in", "Sign in", page)
}

func (s *Server) handleSignIn(w http.ResponseWriter, r *http.Request) {
	email := r.PostFormValue("email")
	next := safeNext(r.PostFormValue("next"))
	session, err := s.Auth.SignIn(r.Context(), email, r.PostFormValue("password"), clientIP(r), r.UserAgent())
	if err != nil {
		page := signInPage{Email: email, Next: next, SSO: s.SSO != nil, Public: s.publicRead(r)}
		status := http.StatusUnauthorized
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			page.Error = "Invalid email or password."
		case errors.Is(err, auth.ErrDomainNotAllowed):
			status = http.StatusForbidden
			page.Error = "Only company email addresses can sign in."
		case errors.Is(err, auth.ErrTempPasswordExpired):
			page.Error = "Your temporary password has expired. Ask an admin for a new one."
		case errors.Is(err, auth.ErrTooManyAttempts):
			status = http.StatusTooManyRequests
			page.Error = "Too many failed attempts. Wait a few minutes and try again."
		case errors.Is(err, auth.ErrBusy):
			status = http.StatusServiceUnavailable
			page.Error = "Too many sign-ins right now. Try again in a moment."
		default:
			s.Logger.Error("sign in", "err", err)
			status = http.StatusInternalServerError
			page.Error = "Something went wrong. Try again."
		}
		s.render(w, r, status, "sign_in", "Sign in", page)
		return
	}
	s.setSessionCookie(w, session.Token, session.ExpiresAt)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) handleSignOut(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.Auth.SignOut(r.Context(), c.Value); err != nil {
			s.Logger.Error("sign out", "err", err)
		}
	}
	s.setSessionCookie(w, "", time.Unix(0, 0))
	http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
}

// clientIP is informational only (session list), so trusting X-Forwarded-For is fine.
// clientIP trusts X-Forwarded-For only from a proxy on a private network, and
// takes the nearest public address in it: the ones before it can be forged.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(host)
	if peer == nil || !internalIP(peer) {
		return host
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	client := host
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(hops[i]))
		if ip == nil {
			break
		}
		client = ip.String()
		if !internalIP(ip) {
			break
		}
	}
	return client
}

func internalIP(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}
