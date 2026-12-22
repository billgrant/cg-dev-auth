# cg-dev-auth

Point your Mac's package tools at Chainguard, and keep their credentials
fresh, without an artifact manager (Nexus, Artifactory) in between.

## Why this exists

Without an artifact manager, using Chainguard from a laptop means setting up
every package tool by hand, and each one does it differently:

- **Point it at Chainguard.** `registry=` in `~/.npmrc`, `npmRegistryServer`
  in `~/.yarnrc.yml`, `index-url` in `pip.conf`, an `[[index]]` in `uv.toml`.
  Each file lives somewhere different, and each has its own format and quirks.
- **Give it credentials.** Usually a pull token pasted into the same files.
  Pull tokens expire (after 30 days, a week or a year depending on the plan),
  and nothing warns you. You find out when `npm install` or `docker pull`
  suddenly fails with a 401, then you go hunting for which file holds the
  stale token. In the middle of a demo that's embarrassing. On a real team it
  can mean a developer is blocked until someone with the right access issues
  a new token, sometimes through a ticket.

cg-dev-auth does both, for every tool, with one command. It writes each
tool's registry settings so they point at Chainguard, and it removes the
long-lived token: each tool gets credentials from your `chainctl` login,
which renews itself in the background, so pulls keep working without anyone
tracking expiry dates. The same command works on any Mac for any
organization (only `--org` changes), and `cg-dev-auth off` switches the
tools back to their previous registries when you want to compare.

## What it configures

| Tool | Pulls from | Credentials |
|---|---|---|
| npm, Yarn Classic | `libraries.cgr.dev/javascript/` | short-lived token in `~/.npmrc`, refreshed in the background |
| Yarn Berry (2+) | `libraries.cgr.dev/javascript` | short-lived token in `~/.yarnrc.yml`, refreshed in the background |
| pip | `libraries.cgr.dev/python/simple/` | [keyrings-chainguard-libraries](https://github.com/chainguard-dev/keyrings-chainguard-libraries): token fetched from chainctl on demand, never stored |
| uv | `libraries.cgr.dev/python/simple/` | same keyring backend |
| Docker | `cgr.dev/ORG/...` | chainctl's credential helper (`docker-credential-cgr`), on demand |

Every credential comes from your `chainctl` login. There are no API keys or
pull tokens to create, store or rotate.

> A personal project, not an official Chainguard product. macOS is the main
> target; Linux works without the background refresh (see [Linux](#linux)).

## Before you start

- **macOS with [Homebrew](https://brew.sh).**
- **[`chainctl`](https://edu.chainguard.dev/chainguard/chainctl-usage/how-to-install-chainctl/), logged in:**
  `brew install chainguard-dev/tap/chainctl && chainctl auth login`.
- **Your organization name:** `chainctl iam organizations list`. It looks
  like `example.com`.
- **Libraries entitlements** for the ecosystems you want:
  `chainctl libraries entitlements list --parent YOUR_ORG`. Without one, that
  ecosystem's installs fail with 401/403.
- **For Python:** `uv` (`brew install uv`) or `pipx`, used to install the
  keyring backend.
- **For Docker:** Docker Desktop (or another Docker that reads
  `~/.docker/config.json`).

> **It changes your user-level config.** If `~/.npmrc`, `~/.yarnrc.yml`,
> `pip.conf` or `uv.toml` already point somewhere else (a company
> Artifactory, say), cg-dev-auth overrides that registry setting. It backs
> each file up first and records what it replaced, and `cg-dev-auth off`
> puts your previous settings back at any time.

## Install

```sh
brew install billgrant/tap/cg-dev-auth
```

To upgrade later: `brew update && brew upgrade cg-dev-auth`. Without
`brew update`, Homebrew can miss a new release for up to a day.

Homebrew also installs [terminal-notifier](https://github.com/julienXX/terminal-notifier)
for the login notifications. With Go 1.24+ instead:
`go install github.com/billgrant/cg-dev-auth/cmd/cg-dev-auth@latest && brew install terminal-notifier`.

## Quick start

```sh
cg-dev-auth init --org YOUR_ORG          # writes ~/.config/cg-dev-auth/config.yaml
cg-dev-auth install --shell-hook         # configures every tool, starts the background refresh,
                                         # and shows login warnings above your prompt
cg-dev-auth status                       # checks config, token lifetimes and live registry access
```

`--shell-hook` is optional. It adds one line to `~/.zshrc` (or
`~/.bash_profile` on macOS and `~/.bashrc` on Linux for bash), and
`uninstall` removes it.

To manage only some tools: `cg-dev-auth init --org YOUR_ORG --ecosystems npm,python`
(the options are `npm`, which covers Yarn too, `python`, which covers pip and uv, and `docker`).

A healthy `status` looks like this:

```text
chainctl
  ✓ login        logged in; login expires at Tue 09:57 (in 16h14m)
  · estimate: last sign-in + login_lifetime (20h); tokens renew without a browser until then
  · settings     login_lifetime 20h, warn_before 2h
  ✓ prompt       login warnings shown above the prompt (/Users/you/.zshrc)
npm
  ✓ .npmrc       registry https://libraries.cgr.dev/javascript/
  ✓ token valid for 39m
  ✓ .yarnrc.yml  registry https://libraries.cgr.dev/javascript
  ✓ token valid for 39m
  ✓ registry     GET https://libraries.cgr.dev/javascript/lodash → 200
python
  ✓ keyring      Chainguard backend installed
  ✓ pip.conf     index https://libraries.cgr.dev/python/simple/
  ✓ uv.toml      index https://libraries.cgr.dev/python/simple/
  ✓ registry     GET https://libraries.cgr.dev/python/simple/requests/ → 200
docker
  ✓ config.json  credential helper for cgr.dev, skills.cgr.dev, uploads.cgr.dev
  ✓ helper       returns a credential for cgr.dev
background
  ✓ launchd      refreshing every 5m
  ✓ notify       terminal-notifier: notifications appear top right; click one to log in
```

Then try a tool for real: [TESTING.md](TESTING.md) has a recipe for each
one that confirms the packages came from Chainguard, using
`chainctl libraries verify`. It also shows how to compare upstream with
Chainguard.

**On another machine or org,** only `--org` changes. The Libraries URLs are
the same for every org, and your login picks the org. Only Docker image
paths (`cgr.dev/ORG/...`) and named repositories use the org name.

## Commands

| Command | |
|---|---|
| `init --org ORG [--ecosystems npm,python,docker] [--remediated=false] [--repo NAME] [--force]` | Write the config |
| `install [--no-agent] [--shell-hook[=zsh\|bash]]` | Configure every enabled tool; on macOS also install the background refresh. `--shell-hook` adds login warnings above your prompt. Safe to re-run |
| `status` (`doctor`) `[--offline]` | Show what is configured, when the login expires, and whether it all works |
| `refresh` | Write a fresh token into the npm/yarn config now (never opens a browser) |
| `off [npm\|yarn\|python\|pip\|uv\|docker]...` | Switch tools back to your previous registries, e.g. to compare upstream and Chainguard (all tools when none are named) |
| `on [...]` | Switch them back to Chainguard |
| `login` | Start a new chainctl login (opens a browser), then refresh. If you are still logged in, it logs you out first: `chainctl auth login` alone would only renew the current login, without extending it |
| `shell-init zsh\|bash` | Print the prompt hook, for adding to your shell's startup file yourself: `eval "$(cg-dev-auth shell-init zsh)"` |
| `uninstall` | Undo everything. Backups and `~/.config/cg-dev-auth/config.yaml` are kept |

## Which build you get

For pip and uv, `install` sets up two Chainguard indexes, `python` and
`python-remediated`, and has the tool compare versions across both:

| You ask for | You get |
|---|---|
| An exact version with a CVE-remediated build (`flask==3.1.2`) | The remediated build (`3.1.2+cgr.1`) |
| Any other version | Chainguard's own build of it, or upstream's if Chainguard hasn't built it |
| No version, or a range | The newest version that fits |

- **The newest version can be upstream's.** pip and uv compare versions, not
  who built them, so when upstream has a release that Chainguard hasn't built
  yet, an unpinned install gets it. Only server-side settings change that:
  upstream fallback, or a cooldown policy (`chainctl libraries policy`).
- **Compiled packages on a Mac usually come from upstream.** Each wheel is for
  one platform, and Chainguard's compiled wheels are for Linux (none for macOS
  in orjson, numpy, cryptography, pydantic-core, PyYAML or lxml, checked
  2026-12-22). So `orjson==3.13.0` is upstream's build on a Mac and Chainguard's
  in a glibc-based Linux container on x86_64 or arm64. Pure-Python packages such
  as Flask have one wheel for every platform, so they aren't affected.
- **Only remediated builds have a `+cgr` suffix.** Chainguard's build of 3.1.3
  is also called 3.1.3. For Flask, the installed `flask-3.1.3.dist-info` has an
  `sboms` folder only when it's Chainguard's, but some upstream wheels (orjson)
  have one too. `chainctl libraries verify` on the downloaded wheel checks
  properly.
- **uv and hash-pinned requirements files.** A hash for plain 3.1.2 doesn't
  match 3.1.2+cgr.1, so uv stops with `no hashes were provided`. Regenerate
  the file, or install it as it is with
  `UV_INDEX_STRATEGY=first-index uv pip install -r requirements.txt`, which
  uses only the regular index. pip falls back to the plain version by itself,
  and an existing `uv.lock` keeps its versions until `uv lock --upgrade`.
- **To turn remediated builds off,** set `remediated: false` in
  `~/.config/cg-dev-auth/config.yaml` and run `cg-dev-auth install`.

**npm and Yarn** can't do this through configuration. Remediated versions are
in the same registry under their own versions (`lodash@4.17.20-cgr.6`), and
neither `4.17.20` nor `^4.17.20` matches them. Adopt them per project:

```sh
chainctl libraries remediate            # show what's available
chainctl libraries remediate --apply    # pin it and update the lockfile
```

`--apply` needs a project `.npmrc` pointing at Chainguard; see
`chainctl libraries remediate --help`.

## When your chainctl login expires

chainctl mints the short-lived tokens (about an hour each) from the refresh
token that `chainctl auth login` saved, with no browser involved. That
refresh token, your *login*, lasts about **20 hours** by default (an org
can change this). In practice that means one `cg-dev-auth login` per
working day.

cg-dev-auth tells you before it becomes a problem:

- **`status`** shows when the login expires. It's an estimate: the time of
  your last sign-in (the token's `auth_time`) plus `login_lifetime` from the
  config, 20h by default. If your org uses a different lifetime, set
  `login_lifetime` to match. The `settings` line in `status` shows both
  values, marked `(default)` when `config.yaml` doesn't set them (configs
  created before v0.2.0 don't).
- **From 2 hours before** (`warn_before`), a notification appears at the
  top right of the screen: *"Chainguard login expires at 15:04: click to
  log in"*. **Click it** and a Terminal window opens and runs
  `cg-dev-auth login`: sign in in the browser, and you're covered for
  another 20 hours. With `--shell-hook`, your terminal also shows
  `⚠ Chainguard login expires at 15:04: run cg-dev-auth login` above the
  prompt.
- **Once it has expired,** the notification says *"Chainguard login
  expired: click to log in"*, and so does the prompt line. npm and yarn
  keep working until their last token runs out (up to about an hour);
  pip, uv and Docker fail on their next request.
- **Being offline isn't an expired login.** When Chainguard can't be reached
  (no Wi-Fi yet after waking the Mac, say), the background refresh retries
  for about a minute, logs one `offline:` line, and tries again on its next
  run. No warnings.

Each warning is shown once per terminal (and again if it changes), and
notifications are sent at most every 2 hours; a new one replaces the last.
Logging in, by clicking or with `cg-dev-auth login`, clears them all.

### Make the notification stay on screen (recommended)

The warning is meant to stay at the top right **until you deal with it**:
click it to log in, or close it to do it later. macOS doesn't do that by
default. Every app starts with **Banners**, which slide away after about
five seconds, so you can easily miss the warning. Only you can change this
setting; cg-dev-auth can't set it for you.

1. **Allow notifications.** The first notification makes macOS ask whether
   terminal-notifier may send notifications: click **Allow**. If you missed
   that, turn on **Allow notifications** in step 2.
2. **Make them persistent.** Open System Settings → Notifications →
   **terminal-notifier** and set the alert style to **Alerts**. Recent
   macOS versions call it **Persistent**, with **Temporary** for banners.
3. **Check it** without waiting for a real expiry. Set `warn_before: 24h`
   in `~/.config/cg-dev-auth/config.yaml`, then run:

   ```sh
   rm -f ~/.config/cg-dev-auth/last-notify-*      # clear the 2-hour limit
   launchctl kickstart -k gui/$(id -u)/dev.cg-dev-auth.refresh
   ```

   The notification should stay top right until you close it or click it.
   Clicking opens Terminal and runs `cg-dev-auth login`. Then remove the
   `warn_before` line (2h is the default) and run `cg-dev-auth refresh`.

`cg-dev-auth status` (the `notify` line) checks that notifications are
allowed, but **not** whether they're Alerts or Banners. Check that setting
yourself, and again after a macOS upgrade.

Notifications come from
[terminal-notifier](https://github.com/julienXX/terminal-notifier), which
the Homebrew cask installs. Without it, cg-dev-auth falls back to a plain
`osascript` banner, which macOS often hides and which can't start a login.
The shell prompt warning (`--shell-hook`) doesn't depend on notifications at
all.

## Troubleshooting

| Symptom | Fix |
|---|---|
| npm/yarn `E401`, or pip `401 Error, Credentials not correct` | The chainctl login expired: `cg-dev-auth login`, then `cg-dev-auth status` |
| Yarn 1.x: `Couldn't find package "..." on the "npm" registry` | `~/.npmrc` is missing `always-auth`. Run `cg-dev-auth install` again (it detects Yarn 1.x); the background refresh also adds it within 5 minutes |
| Yarn 2+: `The nearest package directory ... doesn't seem to be part of the project declared in ...` | A `package.json` in a parent directory. Run `touch yarn.lock` in your project, or remove the stray file |
| `status`: `keyring ... not found on PATH` | `uv tool update-shell` (or `pipx ensurepath`), then open a new terminal |
| `docker pull cgr.dev/...`: `unauthorized` | Check `cg-dev-auth status` (the `helper` line), and that your org can pull that image: `chainctl images repos list --parent YOUR_ORG` |
| `brew install` won't overwrite `/opt/homebrew/bin/cg-dev-auth` | It's a copy you built by hand: delete it, run `brew install` again, then `cg-dev-auth install` |
| Notifications never appear | Run `terminal-notifier -diagnose`: it says what's blocking them (permission not granted, a Focus mode, Scheduled Summary). The log shows each attempt: `grep notification ~/Library/Logs/cg-dev-auth.log` (`sent`, `skipped`, `blocked` or `failed`). `cg-dev-auth status` has a `notify` line too. The prompt warning (`--shell-hook`) doesn't depend on notifications |
| The notification disappears after a few seconds | It's set to Banners, the macOS default. Set System Settings → Notifications → terminal-notifier → alert style to **Alerts** (**Persistent** on recent macOS); see [Make the notification stay on screen](#make-the-notification-stay-on-screen-recommended). A missed banner is still in Notification Centre |
| Clicking the notification does nothing | Check `~/.config/cg-dev-auth/login.command` exists. Running `open -a Terminal ~/.config/cg-dev-auth/login.command` does the same as the click |
| The prompt warning doesn't show | Open a new terminal (the hook loads at startup) and check `cg-dev-auth status` for the `prompt` line. The message comes from `~/.config/cg-dev-auth/prompt-message`, which the background refresh updates every 5 minutes |
| `offline: could not reach Chainguard` in the log | Harmless: the Mac had no network (often right after waking). It retries on the next run |
| `init`: `config.yaml already exists` | `cg-dev-auth init --org YOUR_ORG --force` |

The background refresh logs every run to `~/Library/Logs/cg-dev-auth.log`.
Check that `launchctl print gui/$(id -u)/dev.cg-dev-auth.refresh` shows the
job. `state = not running` is normal: it runs for a moment every 5 minutes
and exits.

## How it works

**npm / Yarn Classic.** A managed block goes at the end of `~/.npmrc` (npm
lets the last occurrence of a key win):

```ini
# >>> cg-dev-auth >>> (managed block: edit with cg-dev-auth, not by hand)
registry=https://libraries.cgr.dev/javascript/
//libraries.cgr.dev/javascript/:_authToken=<token from chainctl auth token --audience=libraries.cgr.dev>
# <<< cg-dev-auth <<<
```

`always-auth=true` is added when Yarn 1.x is installed: Yarn Classic needs
it, and npm 11+ warns about it. Nothing outside the block is touched.

**Yarn Berry.** `npmRegistryServer` plus an `npmRegistries` entry with
`npmAuthToken` in `~/.yarnrc.yml`. The YAML is edited as a tree, so your
comments and other keys stay.

**Background refresh (macOS).** The LaunchAgent `dev.cg-dev-auth.refresh`
runs `cg-dev-auth agent` at login and every `refresh_interval` (5m by
default). It writes only when chainctl hands out a new token, and launchd
catches up after the Mac wakes from sleep. If Chainguard is unreachable it
retries for about a minute before giving up until the next run. Each run
also writes the one-line warning (or nothing) to
`~/.config/cg-dev-auth/prompt-message`, which the shell hook prints.

**pip / uv.** `install` installs `keyring` with Chainguard's backend as a uv
(or pipx) tool, pulling the packages from Chainguard Libraries itself, then
sets:

```ini
# pip.conf (~/.config/pip/pip.conf, or ~/Library/Application Support/pip/pip.conf if that directory exists)
[global]
index-url = https://_token@libraries.cgr.dev/python/simple/
extra-index-url = https://_token@libraries.cgr.dev/python-remediated/simple/
keyring-provider = subprocess
```

```toml
# ~/.config/uv/uv.toml (the first two lines are in a managed block at the top, the indexes at the end)
keyring-provider = "subprocess"
index-strategy = "unsafe-best-match"

[[index]]
name = "chainguard"
url = "https://_token@libraries.cgr.dev/python/simple/"
authenticate = "always"

[[index]]
name = "chainguard-remediated"
url = "https://_token@libraries.cgr.dev/python-remediated/simple/"
default = true
authenticate = "always"
```

Your own `[[index]]` entries for these two Chainguard indexes, and your own
`index-strategy`, are commented out so they don't compete; `off` and `uninstall`
put them back. Other indexes are left alone, and `status` points them out.

`_token` is the username the backend answers for. The token comes from
`chainctl` each time pip or uv asks, so nothing needs refreshing.

**Docker.** `chainctl auth configure-docker` sets `credHelpers` for
`cgr.dev` (and its sibling hosts) to `cgr`; Docker Desktop's
`credsStore: osxkeychain` still handles every other registry. Your
`FROM`/`image:` lines are untouched: pull `cgr.dev/ORG/IMAGE:TAG` explicitly.

**Undo.** Each file is copied to `~/.config/cg-dev-auth/backups/` before its
first edit. `state.json` records any value that was replaced, so `off` and
`uninstall` put back what was there and leave your later edits alone.

## Caveats

- **Project config wins.** A project `.npmrc`/`.yarnrc.yml`, `[[tool.uv.index]]`
  in `pyproject.toml`, or `--index-url` in a requirements file overrides the
  user-level settings. `status` also flags environment variables
  (`PIP_INDEX_URL`, `UV_INDEX_URL`, ...) that override them.
- **GUI apps and PATH.** pip and uv call `keyring`, which calls `chainctl`;
  both have to be on the PATH of whatever launches pip or uv (IDEs started
  from the Dock may not see `~/.local/bin`). Docker Desktop needs
  `docker-credential-cgr` on its PATH (Homebrew's `/opt/homebrew/bin` is).
- **Lockfiles.** Existing lockfiles still point at the registries they were
  made with; see `chainctl libraries update-hashes`.
- **Upstream fallback** is a server-side setting on your Libraries repository.
  cg-dev-auth adds no client-side fallback to npmjs or PyPI.

## Linux

Everything except the background refresh and notifications works on Linux,
including `--shell-hook` (zsh and bash). Install from the release tarballs
or with `go install`: the Homebrew cask is macOS-only. npm and yarn store
a token that lasts about an hour, so schedule a refresh yourself, e.g.
with cron:

```cron
*/5 * * * * /path/to/cg-dev-auth refresh >/dev/null 2>&1
```

## Roadmap

See [ROADMAP.md](ROADMAP.md): next up are Chainguard checks, then
Go, .NET and Java, and APK packages.

## Development

```sh
go test ./...
go build -o cg-dev-auth ./cmd/cg-dev-auth
```

Releases: push a `v*` tag. GoReleaser builds darwin/linux binaries for arm64
and amd64 and updates the cask in [`billgrant/homebrew-tap`](https://github.com/billgrant/homebrew-tap). 

## License

[Apache License 2.0](LICENSE), the same license Chainguard uses for its open-source projects.
