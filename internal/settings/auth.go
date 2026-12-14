package settings

import (
	"context"
	"regexp"
	"strings"
	"time"
)

type Auth struct {
	SessionLifetimeHours int      `json:"session_lifetime_hours"`
	MaxFailedSignIns     int      `json:"max_failed_sign_ins"`
	SignInWaitMinutes    int      `json:"sign_in_wait_minutes"`
	RestrictEmailDomains bool     `json:"restrict_email_domains"`
	AllowedEmailDomains  []string `json:"allowed_email_domains"`
	PublicRead           bool     `json:"public_read"`
}

func DefaultAuth() Auth {
	return Auth{SessionLifetimeHours: 12, MaxFailedSignIns: 5, SignInWaitMinutes: 15}
}

func (a Auth) EmailAllowed(email string) bool {
	at := strings.LastIndexByte(email, '@')
	if at < 1 || at == len(email)-1 {
		return false
	}
	if !a.RestrictEmailDomains {
		return true
	}
	domain := strings.ToLower(email[at+1:])
	for _, d := range a.AllowedEmailDomains {
		if strings.EqualFold(strings.TrimSpace(d), domain) {
			return true
		}
	}
	return false
}

var domainName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// ValidDomain is a plain text check: labels of letters, digits and hyphens, at least one dot.
func ValidDomain(d string) bool { return len(d) <= 253 && domainName.MatchString(d) }

func ParseDomains(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' }) {
		if d := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(f), "@")); d != "" {
			out = append(out, d)
		}
	}
	return out
}

func (a Auth) SessionLifetime() time.Duration {
	return time.Duration(a.SessionLifetimeHours) * time.Hour
}

func (a Auth) SignInWait() time.Duration {
	return time.Duration(a.SignInWaitMinutes) * time.Minute
}

func (s *Store) Auth(ctx context.Context) (Auth, error) {
	stored := struct {
		Auth
		Restrict *bool `json:"restrict_email_domains"`
	}{Auth: DefaultAuth()}
	if err := s.get(ctx, "auth", &stored); err != nil {
		return DefaultAuth(), err
	}
	a := stored.Auth
	// Settings saved before the switch existed restricted sign-in whenever domains were listed.
	if stored.Restrict != nil {
		a.RestrictEmailDomains = *stored.Restrict
	} else {
		a.RestrictEmailDomains = len(a.AllowedEmailDomains) > 0
	}
	def := DefaultAuth()
	if a.SessionLifetimeHours < 1 || a.SessionLifetimeHours > 24*30 {
		a.SessionLifetimeHours = def.SessionLifetimeHours
	}
	if a.MaxFailedSignIns < 1 {
		a.MaxFailedSignIns = def.MaxFailedSignIns
	}
	if a.SignInWaitMinutes < 1 {
		a.SignInWaitMinutes = def.SignInWaitMinutes
	}
	return a, nil
}
