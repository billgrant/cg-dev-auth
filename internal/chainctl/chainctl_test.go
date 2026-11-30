package chainctl

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"
	"time"
)

// Messages copied from a real cg-dev-auth.log on macOS.
func TestClassify(t *testing.T) {
	cases := []struct {
		msg  string
		want error
	}{
		{"chainctl auth token --audience=libraries.cgr.dev: Error: [101] refresh token exchange failed (the token is still valid); retry the command: [101] failed to refresh token: context deadline exceeded", ErrUnreachable},
		{"chainctl auth token --audience=libraries.cgr.dev: Error: [101] no session for libraries.cgr.dev and no terminal to sign in at; run `chainctl auth login --audience libraries.cgr.dev`: no credentials available non-interactively for audience \"libraries.cgr.dev\"", ErrNotLoggedIn},
		{"Error: [101] unable to authenticate non-interactively; run `chainctl auth login --identity-token=<token> --identity <id>`", ErrNotLoggedIn},
		{"dial tcp: lookup issuer.enforce.dev: no such host", ErrUnreachable},
		{"something new and unexpected", nil},
	}
	for _, c := range cases {
		got := Classify(errors.New(c.msg))
		switch {
		case c.want == nil && (errors.Is(got, ErrUnreachable) || errors.Is(got, ErrNotLoggedIn)):
			t.Errorf("%q classified as %v, want unclassified", c.msg, got)
		case c.want != nil && !errors.Is(got, c.want):
			t.Errorf("%q: got %v, want %v", c.msg, got, c.want)
		}
	}
	if got := Classify(fmt.Errorf("x: %w", context.DeadlineExceeded)); !errors.Is(got, ErrUnreachable) {
		t.Errorf("deadline: %v", got)
	}
}

func TestParseClaims(t *testing.T) {
	enc := base64.RawURLEncoding.EncodeToString
	exp, auth := time.Unix(1764529000, 0), time.Unix(1764500000, 0)
	payload := enc([]byte(fmt.Sprintf(`{"exp":%d,"auth_time":%d}`, exp.Unix(), auth.Unix())))
	for _, tok := range []string{"h." + payload + ".sig", "opaque!." + payload} {
		c := ParseClaims(tok)
		if !c.Expiry.Equal(exp) || !c.AuthTime.Equal(auth) {
			t.Errorf("%q: %+v", tok, c)
		}
	}
	if c := ParseClaims("not-a-token"); !c.Expiry.IsZero() {
		t.Errorf("garbage: %+v", c)
	}
}
