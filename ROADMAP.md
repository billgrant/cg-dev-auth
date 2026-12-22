# Roadmap

Status as of 2026-12-07.

## Done

- npm, Yarn Classic, Yarn Berry, pip, uv and Docker (`cgr.dev/ORG`) configured
  by `cg-dev-auth install`, each confirmed on macOS by following
  [TESTING.md](TESTING.md).
- Background refresh (macOS LaunchAgent, every 5 minutes): installed and
  running. Tokens stayed valid when the Mac was left idle.
- `off` / `on` to compare upstream with Chainguard; `uninstall` restores every file.
- Chainguard Checks (`.chainguard/ci/go.yaml`, 2026-12-08): `test` (gofmt,
  vet, `go test -race` on Go 1.24, go.mod's minimum) and `goreleaser`
  (check plus snapshot build), on presubmit and postsubmit.
- GitHub Actions only for what Checks can't do (2026-12-08): the macOS
  tests (`ci.yaml`, Checks run on Linux guests) and the release
  (`release.yaml`, which needs `GITHUB_TOKEN` and the tap token; a check
  holds no GitHub token). Locally: `run-ci`, which runs the steps in the session as
  it is, not in the declared environment; `chainctl checks run . --follow`
  runs a pushed commit on the sandbox plane.
- v0.1.0 released; the cask is published to `billgrant/homebrew-tap`.
  Release: push a `v*` tag (needs the `HOMEBREW_TAP_GITHUB_TOKEN` secret,
  a fine-grained token with contents:write on the tap; it expires, and
  releases fail when it does).
- Homebrew install confirmed on macOS: `brew install billgrant/tap/cg-dev-auth`
  runs without a Gatekeeper prompt (the cask clears the quarantine flag),
  and the LaunchAgent uses the brew binary.
- README for first-time users (why it exists, prerequisites,
  troubleshooting), ready to share with the team.
- **Login-expiry warnings (v0.2.0) and click-to-log-in notifications
  (v0.3.0), confirmed on macOS with v0.3.1.** Staged with `warn_before: 24h`
  on 2026-12-03, used in a customer demo on 2026-12-04, and through a real
  expiry over the weekend of 2026-12-04 to 2026-12-07:
  - `status` shows the estimated expiry (`auth_time` + `login_lifetime`)
    and the warning; the estimate matched the real expiry (signed in the
    evening of 12-03, expired about 16:00 on 12-04).
  - Notifications come from terminal-notifier (a cask dependency), stay on
    screen once the style is Alerts/Persistent, and clicking one opens
    Terminal and runs `cg-dev-auth login` (via `login.command`).
  - After expiry: *"Chainguard login expired"* notifications, at most one
    every 2 hours (one per day over the weekend), logged as `notification sent`.
- v0.3.1: `status` shows `login_lifetime` and `warn_before`, marked
  `(default)` when `config.yaml` (e.g. one written by v0.1.0) leaves them out.

## Requirements

- **A login warning must stay on screen until it's closed or clicked.** A
  warning that slides away after five seconds is easy to miss, and missing
  it is the problem this project exists to solve. On macOS this depends on a
  per-app setting that only the user can change (Banners by default), and
  `status` can't read it, so for now it's a documented setup step (README,
  "Make the notification stay on screen"). Any other OS, or other users,
  need the same guarantee: see "Later ideas".

## Next

1. **CVE-remediated packages, for every ecosystem.** Python is done: one
   setting, `remediated` (default true), sets up `python` and
   `python-remediated` together (README, "Which build you get").

   The order we want: a remediated build when a pinned version has one, then
   Chainguard's own build, then upstream. Checked against the registry with uv
   0.14, pip 26.3 and npm 12 on 2026-12-22:
   - **`python-remediated` is not a superset of `python`**: 91 packages, only
     the versions with a fix. So uv's default `first-index` with remediated
     first is wrong: unpinned `flask` gets the old 3.1.2+cgr.1, and
     `flask==3.1.3` fails.
   - **Comparing versions across both indexes is right**
     (`unsafe-best-match` in uv; what pip always does). `+cgr.N` satisfies an
     exact pin and sorts above the plain version.
   - **`python` is listed first and remediated last (uv's `default`)**, so
     overriding the strategy with `first-index` falls back to `python` alone.
   - **Chainguard over a newer upstream release** can't be expressed
     client-side (Django: upstream 6.1.4, Chainguard 6.1.3). It takes no
     upstream fallback, or a cooldown policy.
   - **No PyPI index is needed**: `python` already includes upstream packages.

   Still to do:
   - **JavaScript:** remediated versions (`-cgr.N`) are prereleases in the same
     registry, so no pin or range matches them. `chainctl libraries remediate`
     adopts them per project. Maybe wrap it, or have `status` mention it.
   - **Java:** a remediated repository too. Work this into the Maven and
     Gradle support (item 4): likely a mirror order in `settings.xml`.
   - **Go, .NET:** extend the same `remediated` setting.
   - **Orgs without the remediated tier:** `status` says to set
     `remediated: false`; not tested with such an org.
2. **Make Yarn Classic support explicit.** Today `install` adds
   `always-auth` only if `yarn --version` succeeds and reports 1.x, and it
   says nothing when the probe fails. On 2026-12-03 Homebrew's yarn 1.22.22
   couldn't run at all: its `#!/usr/bin/env node` found no `node`, because
   nvm's lazy-load shell function isn't a binary (`brew install node` fixed
   it). In that state `install` would silently leave `always-auth` out, and
   Yarn would fail with `Couldn't find package ... on the "npm" registry`.
   Options:
   - a `yarn_classic: auto|true|false` key in `config.yaml`, shown on the
     `status` settings line, with `auto` reporting when the probe fails;
   - or write `always-auth` to `~/.yarnrc` (read by Yarn Classic, not by
     npm) and drop detection entirely. Untested.
3. **Confirm offline on wake.** The last untested piece of v0.2.0: waking
   the Mac without network should log one `offline:` line and no warning
   (recipe in TESTING.md, "Login expiry warnings"). No hurry; it shows up
   in the log the first time it happens.
4. **More ecosystems: Go, .NET and Java.** These tools mostly read static
   config files, like npm. Each would follow the same
   pattern: a managed config edit, plus the background refresh where a
   token has to be stored. To research, per ecosystem:
   - **Go:** `GOPROXY` pointing at Chainguard Libraries, and how the Go
     toolchain authenticates to it (likely `~/.netrc` or `GOAUTH`).
   - **.NET:** NuGet sources in the user-level `NuGet.Config`. chainctl
     already has `chainctl auth configure nuget`, which writes a token that
     expires within the hour (or a pull token); check whether to reuse it.
   - **Java:** Maven `~/.m2/settings.xml` (mirror + server credentials) and
     Gradle (`~/.gradle/gradle.properties` or an init script). Both store the
     credential in a file, so they'd need the background refresh.
5. **APK packages.** Support Chainguard OS / Wolfi packages from
   `apk.cgr.dev`, mainly for building images on the laptop (apko, melange,
   or Dockerfiles that run `apk add`). To research: how those tools
   authenticate to `apk.cgr.dev`, and what chainctl already provides.

## Later ideas

- A labelled **Log in now** button on the notification, if clicking the
  notification itself ever feels unclear (`terminal-notifier -action` waits
  for the click, so the background job would have to start it without
  waiting). Not needed so far: clicking works.
- **Persistent notifications, checked.** `status` should warn when
  terminal-notifier is set to Banners, not just when it's blocked, if
  `terminal-notifier -diagnose` (or something else) reports the style. On
  Linux or Windows, pick a notification type that stays until dismissed
  (e.g. `notify-send --urgency=critical`), and check it the same way.
- `status` login line: when the login is inside `warn_before`, say so
  ("login expires at …: run `cg-dev-auth login`") instead of relying on the
  `!` marker. The current text reads like a healthy login.
- A testing channel, once anyone else uses cg-dev-auth: pre-release tags
  (e.g. `v0.4.0-rc.1`) published to a separate `cg-dev-auth@beta` cask, so
  `brew install billgrant/tap/cg-dev-auth` only gets tested releases.

- Read the login expiry from chainctl instead of estimating it, if `chainctl auth
  status` starts reporting the refresh token's expiry (worth asking the chainctl
  team).
- "Demo insurance": an opt-in fallback pull token in the Keychain, used only
  when the login has expired. Held back because it brings back the long-lived
  secret this project removes; revisit if the warnings aren't enough.
- More shells for the prompt hook (fish, PowerShell).
- Linux notifications (`notify-send`); WSL would need Windows toasts, which
  is extra work. The prompt hook already works on both.
- pnpm and bun (both read `.npmrc`).
- Linux background refresh (systemd user timer); today Linux users schedule
  `cg-dev-auth refresh` themselves.
- Named Libraries repositories end to end (`init --repo`, partly built).
- A `compare` command that runs the upstream/Chainguard comparisons from
  TESTING.md automatically.

## Notes

- `chainctl auth token --audience=libraries.cgr.dev` renews from chainctl's
  cached refresh token without a browser. It returns the cached token until
  chainctl decides to renew it, and this chainctl has no force-refresh flag.
  That is why the refresh interval is 5 minutes.
- Yarn Berry lockfiles show about 0% in `chainctl libraries verify`: Berry
  stores checksums of its own repacked zips. Check the tarball URL instead.
- need to look at clean uninstall. The config is left behind on uninstall this
  causes the install to fail until the config is deleted.
- chainctl login lifetime: about 20 hours by default (org-configurable), so
  expect one `cg-dev-auth login` per working day. Observed on macOS
  2026-11-26 to 2026-11-30.
- The token's `auth_time` claim is the last interactive sign-in and stays
  the same across refreshes, which is what the expiry estimate relies on.
- `chainctl auth login` doesn't open a browser while the login is still valid:
  it renews the tokens and keeps `auth_time`, so the expiry doesn't move
  (seen on macOS 2026-12-22). `cg-dev-auth login` detects this and runs
  `chainctl auth logout` first.
- chainctl messages seen in real logs: offline is `refresh token exchange
  failed (the token is still valid) ... context deadline exceeded`; expired
  is `no session for libraries.cgr.dev and no terminal to sign in at ... no
  credentials available non-interactively`.
- Demo tips (2026-12-03): zsh doesn't treat `#` as a comment in pasted
  commands unless `setopt interactivecomments` is on, so keep paste-ready
  blocks free of trailing comments. Never `cat` `~/.npmrc` or
  `~/.yarnrc.yml` to show or check them: they hold a live token (use
  `status`, or `grep always-auth ~/.npmrc`).
- Chainguard Checks, learned setting them up (2026-12-08): a check's
  `environment` replaces the file-level one, so each check lists every
  package; network is deny-by-default (`network.egress` per check); the
  checkout has no git tags (GoReleaser snapshots say v0.0.0); `chainctl
  checks status` can say "no Run" for a while after a push (the first
  postsubmit on main took about 8 minutes to appear), so check again
  before debugging. It also lists the App's "members read" request as a
  reason: that is an organization permission a personal account can't
  grant, and Runs work without it.
  `chainctl checks migrate --dry` drafts from Actions but
  emits a Linux "macos" check and drops third-party actions.
- GitHub Actions' `test-macos` is advisory. On this free account, macOS
  arm64 runners are often unavailable: the job is cancelled after 15
  minutes with "The job was not acquired by Runner of type hosted" and no
  steps run (twice on 2026-12-08, and before). That's capacity, not a
  failure: rerun it from the Actions page when convenient (the
  chainguard-develop App can't rerun Actions jobs). If it ran and failed,
  it's a real macOS problem. Chainguard Checks (Linux) is the gate, and the
  Mac itself is the real macOS test (TESTING.md).
