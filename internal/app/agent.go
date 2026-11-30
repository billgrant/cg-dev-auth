package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/billgrant/cg-dev-auth/internal/fsutil"
	"github.com/billgrant/cg-dev-auth/internal/launchd"
)

const (
	maxLogBytes    = 1 << 20
	notifyInterval = 2 * time.Hour
)

func launchdDomain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

// agentProgram picks the binary path launchd should run. A Homebrew install
// runs from a versioned Cellar path, so prefer the stable symlink on PATH
// when it points at the same file.
func agentProgram(e *Env) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if p, err := e.lookPath("cg-dev-auth"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			a, errA := os.Stat(abs)
			b, errB := os.Stat(exe)
			if errA == nil && errB == nil && os.SameFile(a, b) {
				return abs, nil
			}
		}
	}
	return exe, nil
}

// agentPath builds the PATH for the job: chainctl's directory first, then the
// usual Homebrew and system directories.
func agentPath(e *Env) string {
	var dirs []string
	add := func(d string) {
		if d != "" && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	if p, err := e.lookPath("chainctl"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			add(filepath.Dir(abs))
		}
	}
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
		add(d)
	}
	return strings.Join(dirs, ":")
}

// InstallAgent installs and (re)loads the LaunchAgent that runs `cg-dev-auth
// agent` every refresh_interval. On other systems it prints how to schedule
// refresh instead.
func InstallAgent(ctx context.Context, e *Env) error {
	if e.goos() != "darwin" {
		e.printf("· background refresh uses launchd and is macOS-only for now; schedule `cg-dev-auth refresh` (e.g. cron */5) to keep npm/yarn tokens fresh\n")
		return nil
	}
	prog, err := agentProgram(e)
	if err != nil {
		return err
	}
	env := map[string]string{"PATH": agentPath(e)}
	// Keep the agent on the same config as this shell.
	for _, k := range []string{"CG_DEV_AUTH_HOME", "XDG_CONFIG_HOME"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	agent := launchd.Agent{
		Program:  prog,
		Args:     []string{"agent"},
		Interval: e.Config.RefreshInterval.D(),
		Env:      env,
		Log:      launchd.LogPath(e.Home),
	}
	if err := os.MkdirAll(filepath.Dir(agent.Log), 0o755); err != nil {
		return err
	}
	path := launchd.PlistPath(e.Home)
	if err := fsutil.WriteFileAtomic(path, []byte(agent.Plist()), 0o644); err != nil {
		return err
	}
	// bootout fails when the job is not loaded; that is fine.
	_, _ = e.exec(ctx, Cmd{Name: "launchctl", Args: []string{"bootout", launchdDomain() + "/" + launchd.Label}})
	if _, err := e.exec(ctx, Cmd{Name: "launchctl", Args: []string{"bootstrap", launchdDomain(), path}}); err != nil {
		return fmt.Errorf("load LaunchAgent: %w", err)
	}
	e.printf("✓ background refresh every %s (LaunchAgent %s, log %s)\n", agent.Interval, launchd.Label, agent.Log)
	return nil
}

// UninstallAgent unloads and deletes the LaunchAgent.
func UninstallAgent(ctx context.Context, e *Env) error {
	if e.goos() != "darwin" {
		return nil
	}
	path := launchd.PlistPath(e.Home)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	_, _ = e.exec(ctx, Cmd{Name: "launchctl", Args: []string{"bootout", launchdDomain() + "/" + launchd.Label}})
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	e.printf("✓ background refresh removed\n")
	return nil
}

// AgentStatus reports whether the LaunchAgent is installed and loaded.
func AgentStatus(ctx context.Context, e *Env) []Check {
	if e.goos() != "darwin" {
		return []Check{{Info, "", "background refresh is macOS-only for now (schedule `cg-dev-auth refresh` yourself)"}}
	}
	if _, err := os.Stat(launchd.PlistPath(e.Home)); err != nil {
		return []Check{{Warn, "launchd", "LaunchAgent not installed: npm/yarn tokens will expire (run: cg-dev-auth install)"}}
	}
	if _, err := e.exec(ctx, Cmd{Name: "launchctl", Args: []string{"print", launchdDomain() + "/" + launchd.Label}}); err != nil {
		return []Check{{Fail, "launchd", "LaunchAgent installed but not loaded (run: cg-dev-auth install)"}}
	}
	checks := []Check{{OK, "launchd", fmt.Sprintf("refreshing every %s", human(e.Config.RefreshInterval.D()))}}
	if last := lastLogLine(launchd.LogPath(e.Home)); last != "" {
		checks = append(checks, Check{Info, "", "last run: " + last})
	}
	return checks
}

func lastLogLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// trimLog empties the log once it passes maxLogBytes. launchd opens it in
// append mode, so truncating in place is safe.
func trimLog(path string) {
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxLogBytes {
		_ = os.Truncate(path, 0)
	}
}

// ErrReported means the failure was already written to the output (the
// agent's log); the CLI exits non-zero without printing it again.
var ErrReported = errors.New("already reported")

// Agent is what the LaunchAgent runs: one refresh, logged as a single
// timestamped line.
//
//   - Chainguard unreachable (offline, Wi-Fi still connecting after wake):
//     retry for about a minute, then log quietly and wait for the next run.
//   - Login expired: notify (at most every notifyInterval).
//   - Login expiring within warn_before: refresh as usual, and notify.
//
// Every run also updates the prompt message that the shell hook shows.
func Agent(ctx context.Context, e *Env) error {
	trimLog(launchd.LogPath(e.Home))
	stamp := func() string { return e.Now().Format(time.RFC3339) }

	token, attempts, err := e.tokenWithRetry(ctx)
	login := e.assessLogin(token, err)
	if werr := e.writePrompt(login.PromptMessage(e)); werr != nil {
		e.printf("%s ! could not update %s: %v\n", stamp(), e.PromptPath(), werr)
	}

	switch login.Kind {
	case LoginUnreachable:
		e.printf("%s offline: could not reach Chainguard after %d attempts; will retry next run (%s)\n",
			stamp(), attempts, oneLine(firstLine(chainctlDetail(err))))
		return nil
	case LoginExpired:
		e.printf("%s error: %s (%s)\n", stamp(), login.Describe(e), oneLine(chainctlDetail(err)))
		e.notify("expired", "Chainguard login expired: run cg-dev-auth login")
		return ErrReported
	case LoginError:
		e.printf("%s error: %s\n", stamp(), oneLine(err.Error()))
		return ErrReported
	}

	var buf strings.Builder
	out := e.Out
	e.Out = &buf
	rerr := refreshWith(ctx, e, token)
	e.Out = out
	msg := strings.ReplaceAll(strings.TrimSpace(buf.String()), "\n", "; ")
	if msg == "" {
		msg = "nothing to refresh"
	}
	if !login.ExpiresAt.IsZero() {
		msg += "; login expires " + e.clock(login.ExpiresAt)
	}
	if rerr != nil {
		e.printf("%s error: %s; %s\n", stamp(), msg, oneLine(rerr.Error()))
		return ErrReported
	}
	e.printf("%s %s\n", stamp(), msg)
	if login.Kind == LoginExpiring {
		e.notify("expiring", "Chainguard login expires at "+e.clock(login.ExpiresAt)+": run cg-dev-auth login")
	}
	return nil
}

// chainctlDetail returns chainctl's own message from a classified error.
func chainctlDetail(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if i := strings.Index(s, "\n  ("); i >= 0 {
		return strings.TrimSuffix(strings.TrimSpace(s[i+4:]), ")")
	}
	return s
}

// notify posts a macOS notification, at most once per notifyInterval for
// each kind, and logs what happened so missing notifications can be traced.
func (e *Env) notify(kind, message string) {
	if e.goos() != "darwin" {
		return
	}
	stamp := e.Now().Format(time.RFC3339)
	stampFile := filepath.Join(e.ConfigDir, "last-notify-"+kind)
	if fi, err := os.Stat(stampFile); err == nil && e.Now().Sub(fi.ModTime()) < notifyInterval {
		e.printf("%s notification skipped (%s sent %s ago)\n", stamp, kind, e.Now().Sub(fi.ModTime()).Round(time.Minute))
		return
	}
	script := fmt.Sprintf("display notification %q with title %q", message, "cg-dev-auth")
	if _, err := e.exec(context.Background(), Cmd{Name: "osascript", Args: []string{"-e", script}}); err != nil {
		e.printf("%s notification failed: %s\n", stamp, oneLine(err.Error()))
		return
	}
	_ = fsutil.WriteFileAtomic(stampFile, []byte(stamp+"\n"), 0o644)
	e.printf("%s notification sent: %s\n", stamp, message)
}
