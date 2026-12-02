package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/billgrant/cg-dev-auth/internal/fsutil"
)

const (
	// terminalNotifier is the helper that posts clickable notifications.
	// The Homebrew cask installs it as a dependency.
	terminalNotifier = "terminal-notifier"
	// notifyGroup groups cg-dev-auth's notifications: a new one replaces the
	// previous one, and logging in removes it.
	notifyGroup = "cg-dev-auth.login"
)

var notifyKinds = []string{"expiring", "expired"}

func (e *Env) notifyStamp(kind string) string {
	return filepath.Join(e.ConfigDir, "last-notify-"+kind)
}

// loginScript writes ~/.config/cg-dev-auth/login.command, which Terminal
// runs when the notification is clicked. Opening a .command file needs no
// extra macOS permission, unlike scripting Terminal with AppleScript.
func (e *Env) loginScript() (string, error) {
	prog, err := agentProgram(e)
	if err != nil {
		return "", err
	}
	path := filepath.Join(e.ConfigDir, "login.command")
	body := "#!/bin/sh\n" +
		"# Written by cg-dev-auth: run when its notification is clicked.\n" +
		"exec " + shellQuote(prog) + " login\n"
	if cur, err := os.ReadFile(path); err == nil && string(cur) == body {
		return path, nil
	}
	return path, fsutil.WriteFileAtomic(path, []byte(body), 0o755)
}

// exitCoder is satisfied by *exec.ExitError.
type exitCoder interface{ ExitCode() int }

func exitCode(err error) int {
	var ec exitCoder
	if errors.As(err, &ec) {
		return ec.ExitCode()
	}
	return -1
}

// notify posts a macOS notification, at most once per notifyInterval for
// each kind, and logs what happened so missing notifications can be traced.
//
// With terminal-notifier, clicking the notification opens Terminal and runs
// `cg-dev-auth login`. Without it, or if it fails, it falls back to an
// osascript banner, which can't start a login.
func (e *Env) notify(kind, message string) {
	if e.goos() != "darwin" {
		return
	}
	stamp := e.Now().Format(time.RFC3339)
	stampFile := e.notifyStamp(kind)
	if fi, err := os.Stat(stampFile); err == nil && e.Now().Sub(fi.ModTime()) < notifyInterval {
		e.printf("%s notification skipped (%s sent %s ago)\n", stamp, kind, human(e.Now().Sub(fi.ModTime())))
		return
	}

	sent := false
	if _, err := e.lookPath(terminalNotifier); err == nil {
		args := []string{"-title", "cg-dev-auth", "-message", message + ": click to log in", "-group", notifyGroup}
		script, serr := e.loginScript()
		if serr == nil {
			args = append(args, "-execute", "open -a Terminal "+shellQuote(script))
		}
		_, err := e.exec(context.Background(), Cmd{Name: terminalNotifier, Args: args})
		switch {
		case err == nil:
			sent = true
			e.printf("%s notification sent (terminal-notifier): %s\n", stamp, message)
		case exitCode(err) == 3:
			e.printf("%s notification blocked: terminal-notifier isn't allowed to notify; allow it in System Settings → Notifications (see `terminal-notifier -diagnose`)\n", stamp)
		default:
			e.printf("%s notification failed (terminal-notifier): %s\n", stamp, oneLine(firstLine(err.Error())))
		}
	}
	if !sent {
		script := fmt.Sprintf("display notification %q with title %q", message+": run cg-dev-auth login", "cg-dev-auth")
		if _, err := e.exec(context.Background(), Cmd{Name: "osascript", Args: []string{"-e", script}}); err != nil {
			e.printf("%s notification failed (osascript): %s\n", stamp, oneLine(err.Error()))
			return
		}
		e.printf("%s notification sent (osascript): %s\n", stamp, message)
	}
	_ = fsutil.WriteFileAtomic(stampFile, []byte(stamp+"\n"), 0o644)
}

// clearLoginNotifications runs once the login works again: it removes a
// notification still on screen and resets the throttle, so the next expiry
// is announced promptly.
func (e *Env) clearLoginNotifications(ctx context.Context) {
	had := false
	for _, k := range notifyKinds {
		if err := os.Remove(e.notifyStamp(k)); err == nil {
			had = true
		}
	}
	if !had || e.goos() != "darwin" {
		return
	}
	if _, err := e.lookPath(terminalNotifier); err == nil {
		_, _ = e.exec(ctx, Cmd{Name: terminalNotifier, Args: []string{"-remove", notifyGroup}})
	}
}

// notificationCheck reports how notifications will be delivered (macOS).
func notificationCheck(ctx context.Context, e *Env) Check {
	if _, err := e.lookPath(terminalNotifier); err != nil {
		return Check{Warn, "notify", "terminal-notifier not installed: notifications may not appear and can't start a login (brew install terminal-notifier)"}
	}
	out, err := e.exec(ctx, Cmd{Name: terminalNotifier, Args: []string{"-diagnose"}})
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = err.Error()
		}
		return Check{Warn, "notify", "terminal-notifier can't show notifications: " + oneLine(firstLine(detail)) + " (run `terminal-notifier -diagnose`)"}
	}
	return Check{OK, "notify", "terminal-notifier: notifications appear top right; click one to log in"}
}
