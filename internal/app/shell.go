package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/billgrant/cg-dev-auth/internal/fsutil"
)

// Shells the prompt hook supports.
var Shells = []string{"zsh", "bash"}

const (
	rcBegin = "# >>> cg-dev-auth >>> (managed block: edit with cg-dev-auth, not by hand)"
	rcEnd   = "# <<< cg-dev-auth <<<"
	prevRC  = "shell.rc"
)

// shellQuote single-quotes s for sh-compatible shells.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// ShellInit returns the hook for shell. It only prints the prompt message
// file that refresh maintains: no network calls and no date arithmetic run
// in the shell, so it works with the bash 3.2 that macOS ships. A message is
// shown once per shell, and again whenever it changes.
func ShellInit(e *Env, shell string) (string, error) {
	f := shellQuote(e.PromptPath())
	switch shell {
	case "zsh":
		return `# cg-dev-auth: show Chainguard login warnings above the prompt.
_cg_dev_auth_prompt() {
  local f=` + f + ` m=""
  [[ -r $f ]] && m=$(<$f)
  if [[ -n $m && $m != "${_cg_dev_auth_last-}" ]]; then
    print -r -- $'\e[33m'"$m"$'\e[0m'
  fi
  _cg_dev_auth_last=$m
}
autoload -Uz add-zsh-hook
add-zsh-hook precmd _cg_dev_auth_prompt
`, nil
	case "bash":
		return `# cg-dev-auth: show Chainguard login warnings above the prompt.
_cg_dev_auth_prompt() {
  local f=` + f + ` m=""
  [ -r "$f" ] && m=$(<"$f")
  if [ -n "$m" ] && [ "$m" != "${_cg_dev_auth_last-}" ]; then
    printf '\033[33m%s\033[0m\n' "$m"
  fi
  _cg_dev_auth_last=$m
}
case ";${PROMPT_COMMAND-};" in
  *";_cg_dev_auth_prompt;"*) ;;
  *) PROMPT_COMMAND="_cg_dev_auth_prompt${PROMPT_COMMAND:+;$PROMPT_COMMAND}" ;;
esac
`, nil
	}
	return "", fmt.Errorf("unsupported shell %q (supported: %s)", shell, strings.Join(Shells, ", "))
}

// DetectShell returns the user's login shell from $SHELL.
func DetectShell() (string, error) {
	sh := filepath.Base(os.Getenv("SHELL"))
	for _, s := range Shells {
		if sh == s {
			return s, nil
		}
	}
	return "", fmt.Errorf("can't tell which shell to set up from $SHELL=%q; pass --shell-hook=zsh or --shell-hook=bash", os.Getenv("SHELL"))
}

// rcPath is the startup file an interactive shell reads. On macOS, Terminal
// opens login shells, which read ~/.bash_profile rather than ~/.bashrc.
func rcPath(e *Env, shell string) string {
	if shell == "zsh" {
		if z := os.Getenv("ZDOTDIR"); z != "" {
			return filepath.Join(z, ".zshrc")
		}
		return filepath.Join(e.Home, ".zshrc")
	}
	if e.goos() == "darwin" {
		return filepath.Join(e.Home, ".bash_profile")
	}
	return filepath.Join(e.Home, ".bashrc")
}

func rcBlock(shell string) string {
	return rcBegin + "\n" +
		`command -v cg-dev-auth >/dev/null 2>&1 && eval "$(cg-dev-auth shell-init ` + shell + `)"` + "\n" +
		rcEnd + "\n"
}

// cutRCBlock removes the managed block from content.
func cutRCBlock(content string) (string, bool, error) {
	s := strings.Index(content, rcBegin)
	if s < 0 {
		return content, false, nil
	}
	n := strings.Index(content[s:], rcEnd)
	if n < 0 {
		return "", false, fmt.Errorf("found the cg-dev-auth begin marker without its end marker; fix the file by hand")
	}
	stop := s + n + len(rcEnd)
	if stop < len(content) && content[stop] == '\n' {
		stop++
	}
	return content[:s] + content[stop:], true, nil
}

// InstallShellHook adds (or updates) the managed block in the shell's
// startup file.
func InstallShellHook(e *Env, shell string) error {
	if _, err := ShellInit(e, shell); err != nil {
		return err
	}
	path := rcPath(e, shell)
	data, _, err := fsutil.ReadFileIfExists(path)
	if err != nil {
		return err
	}
	rest, _, err := cutRCBlock(string(data))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if rest != "" && !strings.HasSuffix(rest, "\n") {
		rest += "\n"
	}
	out := rest + rcBlock(shell)
	if out != string(data) {
		if err := e.Store.EnsureBackup(path); err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if fi, err := os.Stat(path); err == nil {
			perm = fi.Mode().Perm()
		}
		if err := fsutil.WriteFileAtomic(path, []byte(out), perm); err != nil {
			return err
		}
	}
	p := path
	e.Store.State().Prev[prevRC] = &p
	e.printf("✓ prompt warnings enabled in %s (open a new terminal to see them)\n", path)
	return nil
}

// RemoveShellHook removes the managed block that InstallShellHook added.
func RemoveShellHook(e *Env) error {
	v, ok := e.Store.Prev(prevRC)
	if !ok || v == nil {
		return nil
	}
	path := *v
	if err := restoreFile(e, path, func(b []byte) ([]byte, error) {
		s, _, err := cutRCBlock(string(b))
		return []byte(s), err
	}); err != nil {
		return err
	}
	delete(e.Store.State().Prev, prevRC)
	e.printf("✓ prompt warnings removed from %s\n", path)
	return nil
}

// shellHookCheck reports whether prompt warnings are set up.
func shellHookCheck(e *Env) Check {
	if v, ok := e.Store.Prev(prevRC); ok && v != nil {
		if data, _, _ := fsutil.ReadFileIfExists(*v); strings.Contains(string(data), rcBegin) {
			return Check{OK, "prompt", "login warnings shown above the prompt (" + *v + ")"}
		}
	}
	return Check{Info, "prompt", "login warnings above the prompt are off (optional: cg-dev-auth install --shell-hook)"}
}
