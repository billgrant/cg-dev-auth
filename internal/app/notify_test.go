package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type exitErr struct{ code int }

func (e exitErr) Error() string { return "exit status " + string(rune('0'+e.code)) }
func (e exitErr) ExitCode() int { return e.code }

// tnEnv is a macOS Env where terminal-notifier is installed; tnResult decides
// what each terminal-notifier call returns.
func tnEnv(t *testing.T, r *scriptedRunner, tnResult func(args []string) error) (*Env, *strings.Builder, *[]Cmd) {
	t.Helper()
	e, log, cmds := agentEnv(t, r)
	e.LookPath = func(name string) (string, error) {
		if name == terminalNotifier || name == "cg-dev-auth" {
			return "/opt/homebrew/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	e.Exec = func(_ context.Context, c Cmd) ([]byte, error) {
		*cmds = append(*cmds, c)
		if c.Name == terminalNotifier && tnResult != nil {
			return nil, tnResult(c.Args)
		}
		return nil, nil
	}
	return e, log, cmds
}

func find(cmds []Cmd, name string) []Cmd {
	var out []Cmd
	for _, c := range cmds {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}

func argAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func TestNotifyWithTerminalNotifierClickRunsLogin(t *testing.T) {
	r := &scriptedRunner{errs: []error{errors.New(msgExpired)}}
	e, log, cmds := tnEnv(t, r, nil)
	_ = Agent(context.Background(), e)

	tn := find(*cmds, terminalNotifier)
	if len(tn) != 1 || len(find(*cmds, "osascript")) != 0 {
		t.Fatalf("calls: %+v", *cmds)
	}
	args := tn[0].Args
	if argAfter(args, "-group") != notifyGroup || argAfter(args, "-message") != "Chainguard login expired: click to log in" {
		t.Fatalf("args: %q", args)
	}
	script := filepath.Join(e.ConfigDir, "login.command")
	if got := argAfter(args, "-execute"); got != "open -a Terminal "+shellQuote(script) {
		t.Fatalf("-execute = %q", got)
	}
	body := read(t, script)
	if !strings.HasPrefix(body, "#!/bin/sh\n") || !strings.HasSuffix(body, " login\n") || !strings.Contains(body, "exec '") {
		t.Fatalf("login.command:\n%s", body)
	}
	if fi, _ := os.Stat(script); fi.Mode().Perm() != 0o755 {
		t.Fatalf("login.command mode %v", fi.Mode().Perm())
	}
	if !strings.Contains(log.String(), "notification sent (terminal-notifier): Chainguard login expired") {
		t.Fatalf("log:\n%s", log)
	}
}

func TestNotifyFallsBackWhenNotAuthorized(t *testing.T) {
	r := &scriptedRunner{errs: []error{errors.New(msgExpired)}}
	e, log, cmds := tnEnv(t, r, func([]string) error { return exitErr{3} })
	_ = Agent(context.Background(), e)
	if len(find(*cmds, "osascript")) != 1 {
		t.Fatalf("no osascript fallback: %+v", *cmds)
	}
	l := log.String()
	if !strings.Contains(l, "notification blocked: terminal-notifier isn't allowed to notify") || !strings.Contains(l, "notification sent (osascript)") {
		t.Fatalf("log:\n%s", l)
	}
}

func TestLoginClearsNotificationAndThrottle(t *testing.T) {
	r := &scriptedRunner{errs: []error{errors.New(msgExpired)}}
	e, _, cmds := tnEnv(t, r, nil)
	ctx := context.Background()
	_ = Agent(ctx, e) // expired: notifies

	// The user clicks the notification and logs in; login runs refresh.
	e.Chainctl.Runner = &scriptedRunner{tok: jwtAuth(time.Now().Add(time.Hour), time.Now())}
	if err := Refresh(ctx, e); err != nil {
		t.Fatal(err)
	}
	var removed bool
	for _, c := range find(*cmds, terminalNotifier) {
		if argAfter(c.Args, "-remove") == notifyGroup {
			removed = true
		}
	}
	if !removed {
		t.Fatalf("notification not removed after login: %+v", *cmds)
	}
	if _, err := os.Stat(e.notifyStamp("expired")); !os.IsNotExist(err) {
		t.Fatal("throttle stamp not cleared")
	}

	// A later expiry notifies straight away instead of being throttled.
	before := len(find(*cmds, terminalNotifier))
	e.Chainctl.Runner = &scriptedRunner{errs: []error{errors.New(msgExpired)}}
	_ = Agent(ctx, e)
	if len(find(*cmds, terminalNotifier)) != before+1 {
		t.Fatal("second expiry was throttled")
	}

	// A healthy run with nothing to clear doesn't call terminal-notifier.
	e.Chainctl.Runner = &scriptedRunner{tok: jwtAuth(time.Now().Add(time.Hour), time.Now())}
	_ = Agent(ctx, e)
	n := len(find(*cmds, terminalNotifier))
	_ = Agent(ctx, e)
	if len(find(*cmds, terminalNotifier)) != n {
		t.Fatal("terminal-notifier called on every healthy run")
	}
}

func TestStatusNotificationCheck(t *testing.T) {
	r := &scriptedRunner{tok: jwtAuth(time.Now().Add(time.Hour), time.Now())}
	e, _, _ := tnEnv(t, r, func(args []string) error {
		if len(args) > 0 && args[0] == "-diagnose" {
			return nil
		}
		return nil
	})
	if c := notificationCheck(context.Background(), e); c.Level != OK || !strings.Contains(c.Detail, "click one to log in") {
		t.Fatalf("check = %+v", c)
	}
	e.Exec = func(_ context.Context, c Cmd) ([]byte, error) {
		return []byte("Notifications are not authorized.\nAllow them in System Settings."), exitErr{3}
	}
	if c := notificationCheck(context.Background(), e); c.Level != Warn || !strings.Contains(c.Detail, "Notifications are not authorized.") {
		t.Fatalf("check = %+v", c)
	}
	e.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	if c := notificationCheck(context.Background(), e); c.Level != Warn || !strings.Contains(c.Detail, "brew install terminal-notifier") {
		t.Fatalf("check = %+v", c)
	}
}
