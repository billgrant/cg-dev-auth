package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/billgrant/cg-dev-auth/internal/chainctl"
	"github.com/billgrant/cg-dev-auth/internal/fsutil"
)

// LoginKind classifies the state of the chainctl login.
type LoginKind int

const (
	// LoginOK: tokens can be minted and the login is not near expiry (or its
	// expiry is unknown).
	LoginOK LoginKind = iota
	// LoginExpiring: the login expires within warn_before.
	LoginExpiring
	// LoginExpired: chainctl needs an interactive login.
	LoginExpired
	// LoginUnreachable: Chainguard could not be reached; the login itself is
	// probably fine.
	LoginUnreachable
	// LoginError: chainctl failed in an unrecognized way.
	LoginError
)

// Login is an assessment of the chainctl login.
type Login struct {
	Kind LoginKind
	// ExpiresAt is the estimated end of the login: auth_time + login_lifetime.
	// Zero when unknown.
	ExpiresAt time.Time
	Err       error
}

// assessLogin judges the login from the result of a token request.
func (e *Env) assessLogin(token string, err error) Login {
	switch {
	case errors.Is(err, chainctl.ErrNotLoggedIn):
		return Login{Kind: LoginExpired, Err: err}
	case errors.Is(err, chainctl.ErrUnreachable):
		return Login{Kind: LoginUnreachable, Err: err}
	case err != nil:
		return Login{Kind: LoginError, Err: err}
	}
	auth := chainctl.ParseClaims(token).AuthTime
	if auth.IsZero() {
		return Login{Kind: LoginOK}
	}
	exp := auth.Add(e.Config.LoginLifetime.D())
	if !e.Now().Before(exp.Add(-e.Config.WarnBefore.D())) {
		return Login{Kind: LoginExpiring, ExpiresAt: exp}
	}
	return Login{Kind: LoginOK, ExpiresAt: exp}
}

// SignIn runs `chainctl auth login` and makes sure it starts a new login.
//
// While the current login is still valid, `chainctl auth login` only renews
// its tokens: no browser opens, auth_time stays the same, and the login still
// ends when it was going to. SignIn detects that and logs out first, so the
// second attempt has to sign in. It tries the plain login first so that being
// offline fails before anything is logged out.
//
// run runs chainctl with the user's terminal attached.
func (e *Env) SignIn(ctx context.Context, run func(ctx context.Context, args ...string) error) error {
	before := e.signedInAt(ctx)
	if err := run(ctx, "auth", "login"); err != nil {
		return err
	}
	if before.IsZero() || !e.signedInAt(ctx).Equal(before) {
		return nil
	}
	e.printf("· chainctl only renewed the current login; logging out to start a new one\n")
	if err := run(ctx, "auth", "logout"); err != nil {
		return err
	}
	if err := run(ctx, "auth", "login"); err != nil {
		return fmt.Errorf("%w; you are now logged out: run `cg-dev-auth login` to try again", err)
	}
	if e.signedInAt(ctx).Equal(before) {
		e.printf("! signed in, but the sign-in time did not change, so the expiry estimate may be too early\n")
	}
	return nil
}

// signedInAt is when the current login began (auth_time), or zero when there
// is no login or its start is unknown.
func (e *Env) signedInAt(ctx context.Context) time.Time {
	tok, err := e.Chainctl.LibrariesToken(ctx)
	if err != nil {
		return time.Time{}
	}
	return chainctl.ParseClaims(tok).AuthTime
}

// clock formats t for messages: "15:04" today, "Mon 15:04" otherwise.
func (e *Env) clock(t time.Time) string {
	t = t.Local()
	now := e.Now().Local()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("Mon 15:04")
}

// Describe is a one-line description for status and logs.
func (l Login) Describe(e *Env) string {
	switch l.Kind {
	case LoginExpired:
		return "login expired: run `cg-dev-auth login`"
	case LoginUnreachable:
		return "could not reach Chainguard (offline?); the login itself is probably fine"
	case LoginError:
		return "token request failed: " + firstLine(l.Err.Error())
	}
	if l.ExpiresAt.IsZero() {
		return "logged in (login expiry unknown)"
	}
	left := l.ExpiresAt.Sub(e.Now())
	if left <= 0 {
		return fmt.Sprintf("logged in; login was expected to end at %s (estimate: auth_time + login_lifetime %s)", e.clock(l.ExpiresAt), human(e.Config.LoginLifetime.D()))
	}
	return fmt.Sprintf("logged in; login expires at %s (in %s)", e.clock(l.ExpiresAt), human(left))
}

// PromptMessage is the line the shell hook shows above the prompt, or ""
// when there is nothing to act on. It uses absolute times, so a message
// that is a few minutes old is still correct.
func (l Login) PromptMessage(e *Env) string {
	switch l.Kind {
	case LoginExpiring:
		if l.ExpiresAt.After(e.Now()) {
			return fmt.Sprintf("⚠ Chainguard login expires at %s: run cg-dev-auth login", e.clock(l.ExpiresAt))
		}
		return "⚠ Chainguard login is due to expire: run cg-dev-auth login"
	case LoginExpired:
		return "⚠ Chainguard login expired: run cg-dev-auth login"
	case LoginError:
		return "⚠ cg-dev-auth: token refresh is failing: run cg-dev-auth status"
	}
	return ""
}

// PromptPath is the file the shell hook reads.
func (e *Env) PromptPath() string { return filepath.Join(e.ConfigDir, "prompt-message") }

// writePrompt updates the prompt message file, only when it changes.
func (e *Env) writePrompt(msg string) error {
	path := e.PromptPath()
	if cur, err := os.ReadFile(path); err == nil && string(cur) == msg {
		return nil
	}
	return fsutil.WriteFileAtomic(path, []byte(msg), 0o644)
}

// sleep waits for d or until ctx is done.
func (e *Env) sleep(ctx context.Context, d time.Duration) error {
	if e.Sleep != nil {
		return e.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// retryDelays are the waits between token attempts when Chainguard is
// unreachable: on wake from sleep, Wi-Fi usually returns within a minute.
var retryDelays = []time.Duration{10 * time.Second, 20 * time.Second, 30 * time.Second}

// tokenWithRetry requests a token, retrying while Chainguard is unreachable.
// It returns the number of attempts made.
func (e *Env) tokenWithRetry(ctx context.Context) (string, int, error) {
	attempts := 0
	for i := 0; ; i++ {
		attempts++
		tok, err := e.Chainctl.LibrariesToken(ctx)
		if err == nil || !errors.Is(err, chainctl.ErrUnreachable) || i >= len(retryDelays) {
			return tok, attempts, err
		}
		if serr := e.sleep(ctx, retryDelays[i]); serr != nil {
			return "", attempts, err
		}
	}
}

// human formats a duration for people: "16h14m", "39m", "45s".
func human(d time.Duration) string {
	if d < time.Minute {
		return d.Round(time.Second).String()
	}
	d = d.Round(time.Minute)
	h, m := int(d.Hours()), int(d.Minutes())%60
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}
