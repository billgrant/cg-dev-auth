// Package chainctl wraps the chainctl commands cg-dev-auth needs.
package chainctl

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// LibrariesAudience is the token audience Chainguard Libraries accepts.
const LibrariesAudience = "libraries.cgr.dev"

// Runner runs chainctl with args and returns stdout. Tests substitute a fake.
type Runner interface {
	Run(ctx context.Context, args ...string) (stdout []byte, err error)
}

// ExecRunner runs the real chainctl binary.
type ExecRunner struct {
	// Path to chainctl; "chainctl" (looked up on PATH) when empty.
	Path string
}

// Run implements Runner. Stdin is not connected and stderr is captured, so
// chainctl never starts an interactive browser or device login: when the
// cached refresh token cannot be renewed, the command fails instead.
func (r ExecRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	path := r.Path
	if path == "" {
		path = "chainctl"
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("chainctl not found on PATH: install it from https://edu.chainguard.dev/chainguard/chainctl-usage/how-to-install-chainctl/")
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			// Killed by our own timeout: report that, so it counts as unreachable.
			return nil, fmt.Errorf("chainctl %s: %w", strings.Join(args, " "), ctxErr)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("chainctl %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.Bytes(), nil
}

// Client is a typed wrapper around a Runner.
type Client struct {
	Runner Runner
	// Timeout bounds each chainctl invocation; 60s when zero.
	Timeout time.Duration
}

func (c Client) run(ctx context.Context, args ...string) ([]byte, error) {
	t := c.Timeout
	if t == 0 {
		t = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()
	return c.Runner.Run(ctx, args...)
}

// The ways a chainctl token request can fail. Callers test with errors.Is.
var (
	// ErrNotLoggedIn: chainctl has no session it can renew without an
	// interactive login (the refresh token expired or is missing).
	ErrNotLoggedIn = errors.New("chainctl login expired or missing: run `cg-dev-auth login` (or `chainctl auth login`)")
	// ErrUnreachable: the session is fine but Chainguard could not be reached
	// (offline, Wi-Fi still connecting after wake, DNS, timeouts). Retry later.
	ErrUnreachable = errors.New("could not reach Chainguard (offline?); the chainctl login itself is fine")
)

// Patterns seen in chainctl's error output. Unreachable patterns are checked
// first: chainctl says "the token is still valid" when only the network
// call failed.
var (
	unreachablePatterns = []string{
		"the token is still valid",
		"context deadline exceeded",
		"i/o timeout",
		"tls handshake timeout",
		"connection refused",
		"connection reset",
		"no such host",
		"network is unreachable",
		"no route to host",
		"temporary failure in name resolution",
	}
	notLoggedInPatterns = []string{
		"no session for",
		"no terminal to sign in",
		"no credentials available non-interactively",
		"unable to authenticate non-interactively",
		"not logged in",
		"refresh token expired",
		"invalid_grant",
	}
)

// Classify wraps a chainctl failure in ErrUnreachable or ErrNotLoggedIn when
// its message matches a known pattern, keeping chainctl's own message.
// Unrecognized failures are returned unchanged.
func Classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrUnreachable) || errors.Is(err, ErrNotLoggedIn) {
		return err
	}
	msg := strings.ToLower(err.Error())
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w\n  (%v)", ErrUnreachable, err)
	}
	for _, p := range unreachablePatterns {
		if strings.Contains(msg, p) {
			return fmt.Errorf("%w\n  (%v)", ErrUnreachable, err)
		}
	}
	for _, p := range notLoggedInPatterns {
		if strings.Contains(msg, p) {
			return fmt.Errorf("%w\n  (%v)", ErrNotLoggedIn, err)
		}
	}
	return err
}

// LibrariesToken returns a short-lived token for libraries.cgr.dev. chainctl
// renews it from the cached refresh token when needed, without a browser.
// Failures are classified (see Classify).
func (c Client) LibrariesToken(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "auth", "token", "--audience="+LibrariesAudience)
	if err != nil {
		return "", Classify(err)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" || strings.ContainsAny(tok, " \t\r\n") {
		return "", errors.New("chainctl auth token returned an empty or malformed token")
	}
	return tok, nil
}

// Status reports whether chainctl has a valid session it can renew.
func (c Client) Status(ctx context.Context) error {
	if _, err := c.run(ctx, "auth", "status"); err != nil {
		return Classify(err)
	}
	return nil
}

// Claims are the token claims cg-dev-auth uses.
type Claims struct {
	// Expiry of this short-lived token.
	Expiry time.Time
	// AuthTime is when the user last signed in interactively. It stays the
	// same across refreshes, so AuthTime plus the refresh-token lifetime is
	// when the chainctl login expires.
	AuthTime time.Time
}

// ParseClaims reads claims from a token without verifying it. It looks at
// every dot-separated segment for a base64url JSON object with exp, which
// covers standard three-part JWTs and other dotted formats. Missing claims
// are zero.
func ParseClaims(tok string) Claims {
	for _, seg := range strings.Split(tok, ".") {
		payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(seg, "="))
		if err != nil {
			continue
		}
		var raw struct {
			Exp      float64 `json:"exp"`
			AuthTime float64 `json:"auth_time"`
		}
		if json.Unmarshal(payload, &raw) != nil || raw.Exp == 0 {
			continue
		}
		c := Claims{Expiry: time.Unix(int64(raw.Exp), 0)}
		if raw.AuthTime != 0 {
			c.AuthTime = time.Unix(int64(raw.AuthTime), 0)
		}
		return c
	}
	return Claims{}
}

// TokenExpiry returns the token's exp claim, or the zero time.
func TokenExpiry(tok string) time.Time { return ParseClaims(tok).Expiry }
