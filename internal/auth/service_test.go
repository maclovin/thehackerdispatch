package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maclovin/thehackerdispatch/internal/audit"
	"github.com/maclovin/thehackerdispatch/internal/settings"
	"github.com/maclovin/thehackerdispatch/internal/store/storetest"
)

const testPassword = "the-right-password"

func newTestService(t *testing.T) (*Service, *pgxpool.Pool, int64) {
	t.Helper()
	pool := storetest.New(t)
	st := settings.New(pool)
	if err := st.SetAuth(context.Background(), settings.Auth{RestrictEmailDomains: true, AllowedEmailDomains: []string{"example.com"}}, audit.Actor{Label: "test"}); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(pool, st, filepath.Join(t.TempDir(), "master-password"), discard)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	err = pool.QueryRow(context.Background(), `
		INSERT INTO users (auth_mode, email, nickname, password_hash) VALUES ('local', 'alice@example.com', 'alice', $1)
		RETURNING id`, hash).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return svc, pool, id
}

func TestSignInAndAuthenticate(t *testing.T) {
	svc, _, id := newTestService(t)
	ctx := context.Background()

	session, err := svc.SignIn(ctx, "  Alice@Example.com ", testPassword, "10.0.0.1", "test-agent")
	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if until := time.Until(session.ExpiresAt); until < 11*time.Hour || until > 13*time.Hour {
		t.Errorf("session expires in %v, want about 12h", until)
	}

	user, err := svc.Authenticate(ctx, session.Token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if user.ID != id || user.Email != "alice@example.com" || user.IsAdmin() {
		t.Errorf("user = %+v", user)
	}

	if err := svc.SignOut(ctx, session.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, session.Token); !errors.Is(err, ErrNoSession) {
		t.Errorf("Authenticate after sign-out: err = %v, want ErrNoSession", err)
	}
}

func TestSignInFailures(t *testing.T) {
	svc, pool, _ := newTestService(t)
	ctx := context.Background()

	if _, err := svc.SignIn(ctx, "nobody@example.com", testPassword, "", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("unknown account: err = %v", err)
	}

	for i := range 5 {
		if _, err := svc.SignIn(ctx, "alice@example.com", "wrong", "203.0.113.1", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("failure %d: err = %v", i+1, err)
		}
	}
	if _, err := svc.SignIn(ctx, "alice@example.com", testPassword, "203.0.113.1", ""); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("right password during the wait: err = %v, want ErrTooManyAttempts", err)
	}
	if _, err := svc.SignIn(ctx, "alice@example.com", testPassword, "203.0.113.2", ""); err != nil {
		t.Fatalf("another address must not wait: %v", err)
	}

	storetest.MustExec(t, pool, "UPDATE sign_in_attempts SET locked_until = now() - interval '1 second'")
	if _, err := svc.SignIn(ctx, "alice@example.com", testPassword, "203.0.113.1", ""); err != nil {
		t.Fatalf("sign-in after the wait: %v", err)
	}
	var rows int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM sign_in_attempts WHERE email = 'alice@example.com'").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Errorf("%d sign_in_attempts rows after a successful sign-in, want 0", rows)
	}

	// Unknown accounts wait too, so the wait doesn't reveal which accounts exist.
	for range 5 {
		_, _ = svc.SignIn(ctx, "ghost@example.com", "wrong", "203.0.113.1", "")
	}
	if _, err := svc.SignIn(ctx, "ghost@example.com", "wrong", "203.0.113.1", ""); !errors.Is(err, ErrTooManyAttempts) {
		t.Errorf("unknown account after failures: err = %v, want ErrTooManyAttempts", err)
	}
}

func TestSessionRejected(t *testing.T) {
	svc, pool, _ := newTestService(t)
	ctx := context.Background()

	session, err := svc.SignIn(ctx, "alice@example.com", testPassword, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, "not-a-real-token"); !errors.Is(err, ErrNoSession) {
		t.Errorf("unknown token: err = %v", err)
	}

	storetest.MustExec(t, pool, "UPDATE users SET banned_at = now()")
	if _, err := svc.Authenticate(ctx, session.Token); !errors.Is(err, ErrNoSession) {
		t.Errorf("banned user: err = %v", err)
	}
	if _, err := svc.SignIn(ctx, "alice@example.com", testPassword, "", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("banned user sign-in: err = %v", err)
	}

	storetest.MustExec(t, pool, "UPDATE users SET banned_at = NULL")
	storetest.MustExec(t, pool, "UPDATE sessions SET expires_at = now() - interval '1 second'")
	if _, err := svc.Authenticate(ctx, session.Token); !errors.Is(err, ErrNoSession) {
		t.Errorf("expired session: err = %v", err)
	}
}

func TestMasterSignInRemovesPasswordFile(t *testing.T) {
	pool := storetest.New(t)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "master-password")
	if err := EnsureMaster(ctx, pool, file, discard); err != nil {
		t.Fatal(err)
	}
	password, err := ReadMasterPassword(file)
	if err != nil {
		t.Fatal(err)
	}

	svc, err := NewService(pool, settings.New(pool), file, discard)
	if err != nil {
		t.Fatal(err)
	}
	session, err := svc.SignIn(ctx, "admin", password[:len(password)-1], "", "")
	if err != nil {
		t.Fatalf("master sign-in: %v", err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("password file still exists after the master's first sign-in (err=%v)", err)
	}
	user, err := svc.Authenticate(ctx, session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !user.IsMaster || !user.IsAdmin() || user.Label() != "admin" {
		t.Errorf("master user = %+v", user)
	}
}

func TestSignInAudited(t *testing.T) {
	svc, pool, _ := newTestService(t)
	ctx := context.Background()
	_, _ = svc.SignIn(ctx, "alice@example.com", "wrong", "", "")
	_, _ = svc.SignIn(ctx, "alice@example.com", testPassword, "", "")

	rows, err := pool.Query(ctx, "SELECT action FROM audit_log WHERE action LIKE 'sign_in.%' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
	}
	if len(actions) != 2 || actions[0] != "sign_in.failure" || actions[1] != "sign_in.success" {
		t.Errorf("audited actions = %v", actions)
	}
}
