package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func jwtAuth(exp, auth time.Time) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(fmt.Sprintf(`{"exp":%d,"auth_time":%d}`, exp.Unix(), auth.Unix()))) + ".sig"
}

// Real chainctl messages from a macOS cg-dev-auth.log.
const (
	msgOffline = "chainctl auth token --audience=libraries.cgr.dev: Error: [101] refresh token exchange failed (the token is still valid); retry the command: [101] failed to refresh token: context deadline exceeded"
	msgExpired = "chainctl auth token --audience=libraries.cgr.dev: Error: [101] no session for libraries.cgr.dev and no terminal to sign in at; run `chainctl auth login --audience libraries.cgr.dev`: no credentials available non-interactively for audience \"libraries.cgr.dev\""
)

// scriptedRunner fails with the given errors in turn, then hands out tok.
type scriptedRunner struct {
	errs  []error
	tok   string
	calls int
}

func (s *scriptedRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	if len(args) < 2 || args[1] != "token" {
		return nil, nil
	}
	s.calls++
	if len(s.errs) > 0 {
		err := s.errs[0]
		s.errs = s.errs[1:]
		return nil, err
	}
	return []byte(s.tok), nil
}

func agentEnv(t *testing.T, r *scriptedRunner) (*Env, *strings.Builder, *[]Cmd) {
	t.Helper()
	e, _ := newTestEnv(t, &fakeRunner{token: jwt(time.Now().Add(time.Hour))})
	if err := Install(context.Background(), e, InstallOptions{NoAgent: true}); err != nil {
		t.Fatal(err)
	}
	e.Chainctl.Runner = r
	e.OS = "darwin"
	var slept []time.Duration
	e.Sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	var cmds []Cmd
	e.Exec = func(_ context.Context, c Cmd) ([]byte, error) { cmds = append(cmds, c); return nil, nil }
	e.LookPath = func(name string) (string, error) { return "", errors.New("not found") }
	log := &strings.Builder{}
	e.Out = log
	return e, log, &cmds
}

func prompt(t *testing.T, e *Env) string {
	t.Helper()
	b, err := os.ReadFile(e.PromptPath())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func countNotify(cmds []Cmd) int {
	n := 0
	for _, c := range cmds {
		if c.Name == "osascript" {
			n++
		}
	}
	return n
}

func TestAgentOfflineRetriesQuietly(t *testing.T) {
	off := errors.New(msgOffline)
	r := &scriptedRunner{errs: []error{off, off, off, off, off}}
	e, log, cmds := agentEnv(t, r)
	before := read(t, filepath.Join(e.Home, ".npmrc"))

	if err := Agent(context.Background(), e); err != nil {
		t.Fatalf("offline should not be an error: %v", err)
	}
	if r.calls != 4 {
		t.Fatalf("%d attempts, want 4", r.calls)
	}
	if !strings.Contains(log.String(), "offline: could not reach Chainguard after 4 attempts") || strings.Count(log.String(), "\n") != 1 {
		t.Fatalf("log = %q", log)
	}
	if countNotify(*cmds) != 0 || prompt(t, e) != "" {
		t.Fatalf("offline must not alarm: notify=%d prompt=%q", countNotify(*cmds), prompt(t, e))
	}
	if read(t, filepath.Join(e.Home, ".npmrc")) != before {
		t.Fatal(".npmrc changed")
	}
}

func TestAgentRecoversAfterWake(t *testing.T) {
	r := &scriptedRunner{errs: []error{errors.New(msgOffline)}, tok: jwt(time.Now().Add(time.Hour))}
	e, log, _ := agentEnv(t, r)
	if err := Agent(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if r.calls != 2 || !strings.Contains(log.String(), "npm token refreshed") {
		t.Fatalf("calls=%d log=%q", r.calls, log)
	}
}

func TestAgentExpiredNotifiesOnceAndLogsIt(t *testing.T) {
	r := &scriptedRunner{errs: []error{errors.New(msgExpired), errors.New(msgExpired)}}
	e, log, cmds := agentEnv(t, r)
	for i := 0; i < 2; i++ {
		if err := Agent(context.Background(), e); !errors.Is(err, ErrReported) {
			t.Fatalf("run %d: err = %v", i, err)
		}
	}
	if r.calls != 2 {
		t.Fatalf("expired must not be retried: %d calls", r.calls)
	}
	if countNotify(*cmds) != 1 {
		t.Fatalf("%d notifications", countNotify(*cmds))
	}
	l := log.String()
	if !strings.Contains(l, "notification sent (osascript): Chainguard login expired") || !strings.Contains(l, "notification skipped (expired sent") {
		t.Fatalf("log:\n%s", l)
	}
	if strings.Count(l, "error: login expired") != 2 {
		t.Fatalf("each run should log exactly one error line:\n%s", l)
	}
	if p := prompt(t, e); p != "⚠ Chainguard login expired: run cg-dev-auth login" {
		t.Fatalf("prompt = %q", p)
	}

	// Logging in (refresh succeeds) clears the prompt message.
	e.Chainctl.Runner = &scriptedRunner{tok: jwtAuth(time.Now().Add(time.Hour), time.Now())}
	if err := Refresh(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if p := prompt(t, e); p != "" {
		t.Fatalf("prompt after login = %q", p)
	}
}

func TestAgentWarnsBeforeExpiry(t *testing.T) {
	// Signed in 19h ago: with the default 20h lifetime and 2h warning, warn.
	auth := time.Now().Add(-19 * time.Hour)
	r := &scriptedRunner{tok: jwtAuth(time.Now().Add(time.Hour), auth)}
	e, log, cmds := agentEnv(t, r)
	if err := Agent(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if countNotify(*cmds) != 1 || !strings.Contains(log.String(), "notification sent (osascript): Chainguard login expires at") {
		t.Fatalf("log:\n%s", log)
	}
	if p := prompt(t, e); !strings.HasPrefix(p, "⚠ Chainguard login expires at ") {
		t.Fatalf("prompt = %q", p)
	}
	if !strings.Contains(log.String(), "npm token refreshed") {
		t.Fatal("tokens must still be refreshed while expiring")
	}

	// The expiring warning must not suppress the later "expired" alert.
	e.Chainctl.Runner = &scriptedRunner{errs: []error{errors.New(msgExpired)}}
	_ = Agent(context.Background(), e)
	if countNotify(*cmds) != 2 {
		t.Fatalf("expired alert suppressed by the expiring warning:\n%s", log)
	}
}

func TestAgentFreshLoginIsQuiet(t *testing.T) {
	r := &scriptedRunner{tok: jwtAuth(time.Now().Add(time.Hour), time.Now().Add(-time.Hour))}
	e, log, cmds := agentEnv(t, r)
	if err := Agent(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if countNotify(*cmds) != 0 || prompt(t, e) != "" || !strings.Contains(log.String(), "login expires") {
		t.Fatalf("notify=%d prompt=%q log=%q", countNotify(*cmds), prompt(t, e), log)
	}
}

func TestStatusShowsLoginExpiry(t *testing.T) {
	e, out := newTestEnv(t, &fakeRunner{token: jwtAuth(time.Now().Add(time.Hour), time.Now().Add(-2*time.Hour))})
	if err := Install(context.Background(), e, InstallOptions{NoAgent: true}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := Status(context.Background(), e, false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out.String(), "login expires at") || !strings.Contains(out.String(), "(in 18h)") {
		t.Fatalf("status:\n%s", out)
	}
	// The test config is built in memory, so both values are defaults.
	if !strings.Contains(out.String(), "· settings     login_lifetime 20h (default), warn_before 2h (default)") {
		t.Fatalf("status settings line:\n%s", out)
	}

	// Offline: a warning that says so, not "expired".
	e.Chainctl.Runner = &scriptedRunner{errs: []error{errors.New(msgOffline)}}
	out.Reset()
	_ = Status(context.Background(), e, false)
	if !strings.Contains(out.String(), "! login        could not reach Chainguard") {
		t.Fatalf("status offline:\n%s", out)
	}
}

// The hook snippets run in the real shells when they are installed.
func TestShellHooksInRealShells(t *testing.T) {
	e, _ := newTestEnv(t, &fakeRunner{})
	for _, shell := range Shells {
		if _, err := exec.LookPath(shell); err != nil {
			t.Logf("%s not installed, skipping", shell)
			continue
		}
		snippet, err := ShellInit(e, shell)
		if err != nil {
			t.Fatal(err)
		}
		hook := filepath.Join(t.TempDir(), "hook")
		os.WriteFile(hook, []byte(snippet), 0o644)
		// Simulate prompts: no message; a message (shown); same message (not
		// repeated); a new message (shown); cleared.
		script := fmt.Sprintf(`. %[1]s
_cg_dev_auth_prompt; echo "[1]"
printf 'first warning' > %[2]s
_cg_dev_auth_prompt; echo "[2]"
_cg_dev_auth_prompt; echo "[3]"
printf 'second warning' > %[2]s
_cg_dev_auth_prompt; echo "[4]"
: > %[2]s
_cg_dev_auth_prompt; echo "[5]"
`, shellQuote(hook), shellQuote(e.PromptPath()))
		os.MkdirAll(filepath.Dir(e.PromptPath()), 0o755)
		os.Remove(e.PromptPath())
		out, err := exec.Command(shell, "-c", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", shell, err, out)
		}
		got := strings.NewReplacer("\x1b[33m", "", "\x1b[0m", "").Replace(string(out))
		want := "[1]\nfirst warning\n[2]\n[3]\nsecond warning\n[4]\n[5]\n"
		if got != want {
			t.Errorf("%s output:\n%q\nwant:\n%q", shell, got, want)
		}
	}
	if _, err := ShellInit(e, "fish"); err == nil {
		t.Fatal("fish should be unsupported for now")
	}
}

func TestBashHookKeepsExistingPromptCommand(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not installed")
	}
	e, _ := newTestEnv(t, &fakeRunner{})
	snippet, _ := ShellInit(e, "bash")
	hook := filepath.Join(t.TempDir(), "hook")
	os.WriteFile(hook, []byte(snippet), 0o644)
	out, err := exec.Command("bash", "-c", `PROMPT_COMMAND='echo mine'; . `+shellQuote(hook)+`; . `+shellQuote(hook)+`; echo "$PROMPT_COMMAND"`).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "_cg_dev_auth_prompt;echo mine" {
		t.Fatalf("PROMPT_COMMAND = %q (%v)", out, err)
	}
}

func TestShellHookInstallAndUninstall(t *testing.T) {
	for _, c := range []struct{ shell, goos, rc string }{
		{"zsh", "darwin", ".zshrc"},
		{"bash", "darwin", ".bash_profile"},
		{"bash", "linux", ".bashrc"},
	} {
		e, _ := newTestEnv(t, &fakeRunner{token: jwt(time.Now().Add(time.Hour))})
		e.OS = c.goos
		t.Setenv("ZDOTDIR", "")
		rc := filepath.Join(e.Home, c.rc)
		orig := "export EDITOR=vim\n"
		os.WriteFile(rc, []byte(orig), 0o600)

		ctx := context.Background()
		for i := 0; i < 2; i++ { // twice: must stay one block
			if err := Install(ctx, e, InstallOptions{NoAgent: true, ShellHook: c.shell}); err != nil {
				t.Fatal(err)
			}
		}
		got := read(t, rc)
		if strings.Count(got, rcBegin) != 1 || !strings.Contains(got, `eval "$(cg-dev-auth shell-init `+c.shell+`)"`) || !strings.HasPrefix(got, orig) {
			t.Fatalf("%s %s:\n%s", c.shell, c.goos, got)
		}
		if err := Uninstall(ctx, e); err != nil {
			t.Fatal(err)
		}
		if got := read(t, rc); got != orig {
			t.Fatalf("%s not restored: %q", rc, got)
		}
		if fi, _ := os.Stat(rc); fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", rc, fi.Mode().Perm())
		}
	}
}

// fakeSession imitates chainctl's login: "auth login" keeps the sign-in time
// while a session exists, and signs in afresh only without one.
type fakeSession struct {
	auth     time.Time // zero: logged out
	next     time.Time // sign-in time of the next real login
	loginErr map[int]error
	logins   int
	cmds     []string
}

func (f *fakeSession) Run(context.Context, ...string) ([]byte, error) {
	if f.auth.IsZero() {
		return nil, errors.New(msgExpired)
	}
	return []byte(jwtAuth(time.Now().Add(time.Hour), f.auth)), nil
}

func (f *fakeSession) interactive(_ context.Context, args ...string) error {
	f.cmds = append(f.cmds, args[1])
	if args[1] == "logout" {
		f.auth = time.Time{}
		return nil
	}
	f.logins++
	if err := f.loginErr[f.logins]; err != nil {
		return err
	}
	if f.auth.IsZero() {
		f.auth = f.next
	}
	return nil
}

func TestSignIn(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	old := now.Add(-19 * time.Hour)
	boom := errors.New("chainctl auth login exited with status 1")
	for _, tc := range []struct {
		name     string
		auth     time.Time
		next     time.Time
		loginErr map[int]error
		cmds     string
		wantAuth time.Time
		wantErr  string
		wantOut  string
	}{
		{name: "still valid: logs out to sign in again", auth: old, next: now, cmds: "login logout login", wantAuth: now, wantOut: "only renewed"},
		{name: "expired: one login", next: now, cmds: "login", wantAuth: now},
		{name: "first login fails: stays logged in", auth: old, next: now, loginErr: map[int]error{1: boom}, cmds: "login", wantAuth: old, wantErr: "status 1"},
		{name: "second login cancelled: says logged out", auth: old, next: now, loginErr: map[int]error{2: boom}, cmds: "login logout login", wantErr: "now logged out"},
		{name: "sign-in time never moves: no loop", auth: old, next: old, cmds: "login logout login", wantAuth: old, wantOut: "did not change"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, out, _ := agentEnv(t, &scriptedRunner{})
			f := &fakeSession{auth: tc.auth, next: tc.next, loginErr: tc.loginErr}
			e.Chainctl.Runner = f
			err := e.SignIn(context.Background(), f.interactive)
			if (err != nil) != (tc.wantErr != "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if got := strings.Join(f.cmds, " "); got != tc.cmds {
				t.Fatalf("ran %q, want %q", got, tc.cmds)
			}
			if !f.auth.Equal(tc.wantAuth) {
				t.Fatalf("auth_time = %v, want %v", f.auth, tc.wantAuth)
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Fatalf("output = %q, want %q", out, tc.wantOut)
			}
		})
	}
}

func TestSignInClearsExpiryWarning(t *testing.T) {
	now := time.Now()
	e, _, _ := agentEnv(t, &scriptedRunner{})
	f := &fakeSession{auth: now.Add(-19 * time.Hour), next: now}
	e.Chainctl.Runner = f
	if err := Refresh(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt(t, e), "login expires at") {
		t.Fatalf("no warning to clear: %q", prompt(t, e))
	}
	if err := e.SignIn(context.Background(), f.interactive); err != nil {
		t.Fatal(err)
	}
	if err := Refresh(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if p := prompt(t, e); p != "" {
		t.Fatalf("warning not cleared: %q", p)
	}
}
