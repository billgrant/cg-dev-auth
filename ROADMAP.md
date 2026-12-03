# Roadmap

Status as of 2026-12-03.

## Done

- npm, Yarn Classic, Yarn Berry, pip, uv and Docker (`cgr.dev/ORG`) configured
  by `cg-dev-auth install`, each confirmed on macOS by following
  [TESTING.md](TESTING.md).
- Background refresh (macOS LaunchAgent, every 5 minutes): installed and
  running. Tokens stayed valid when the Mac was left idle.
- `off` / `on` to compare upstream with Chainguard; `uninstall` restores every file.
- CI: GitHub Actions on Ubuntu and macOS (Node 24 actions), plus a GoReleaser
  check and snapshot build on every push.
- v0.1.0 released; the cask is published to `billgrant/homebrew-tap`.
  Release: push a `v*` tag (needs the `HOMEBREW_TAP_GITHUB_TOKEN` secret,
  a fine-grained token with contents:write on the tap; it expires, and
  releases fail when it does).
- Homebrew install confirmed on macOS: `brew install billgrant/tap/cg-dev-auth`
  runs without a Gatekeeper prompt (the cask clears the quarantine flag),
  and the LaunchAgent uses the brew binary.
- README for first-time users (why it exists, prerequisites,
  troubleshooting), ready to share with the team.
- v0.3.1: `status` shows `login_lifetime` and `warn_before`, marked
  `(default)` when `config.yaml` (e.g. one written by v0.1.0) leaves them out.

## Next

1. **Chainguard checks.** Add a `.chainguard/ci` config so `run-ci` and the
   Chainguard checks run alongside GitHub Actions.
2. **Test the login-expiry release on macOS** (released as v0.2.0). It
   adds:
   - "offline" vs "login expired", classified from chainctl's real messages,
     with quiet retries for about a minute on wake;
   - an expiry estimate (`auth_time` + `login_lifetime`, 20h by default) in
     `status`, plus warnings from `warn_before` (2h);
   - a shell prompt warning (`install --shell-hook`, zsh and bash);
   - logged notification outcomes; no more duplicate log lines.

   To confirm on the Mac: the estimate matches the real login time,
   notifications appear (or the log says why not), the prompt warning works
   in a new terminal, and a wake without network logs `offline:` with no
   warning. Recipes are in TESTING.md ("Login expiry warnings").

   **Partly confirmed 2026-12-03 (v0.3.1), with a staged warning
   (`warn_before: 24h`):** `status` shows the estimated expiry and the
   warning, and notifications are sent and logged. Still to do: the
   estimate against a real expiry, and a wake without network.
3. **Test click-to-log-in notifications on macOS** (released as
   v0.3.0). The goal is to know *before* the login expires, at a
   convenient moment, not from a 401. Logging in early resets the clock: a
   new sign-in gives a fresh ~20 hours.
   - Notifications now come from terminal-notifier, a dependency of the
     Homebrew cask, so they no longer depend on Script Editor's permission
     (the likely reason `osascript` banners were dropped).
   - They appear top right, and you can ignore them: **clicking one opens
     Terminal and runs `cg-dev-auth login`** (via `login.command`, so no
     extra macOS permission is needed).
   - A new one replaces the last (one group), and logging in removes it and
     resets the 2-hour throttle.
   - `status` shows a `notify` line from `terminal-notifier -diagnose`.
     Without terminal-notifier, it falls back to `osascript`.
   - The cask is now macOS-only (terminal-notifier is macOS-only); Linux
     uses the release tarballs or `go install`.

   **Confirmed on macOS 2026-12-03 (v0.3.1), with a staged warning
   (`warn_before: 24h`):** the permission prompt, the notification staying
   on screen once the style is Alerts/Persistent, and clicking it opening
   Terminal and signing in. **Still to test: a real expiry** (needs a full
   ~20h login to run out).

   **Requirement: the notification must stay on screen until it's closed or
   clicked.** A warning that slides away after five seconds is easy to miss,
   and missing it is the problem this project exists to solve. On macOS this
   depends on a per-app setting that only the user can change (Banners by
   default), and `status` can't read it, so for now it's a documented setup
   step (README, "Make the notification stay on screen"). Any other OS, or
   other users, need the same guarantee: see "Later ideas".

   If clicking feels unclear, the next step is a labelled **Log in now**
   button (`terminal-notifier -action`, which waits for the click, so the
   background job would have to start it without waiting).
4. **Make Yarn Classic support explicit.** Today `install` adds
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
5. **More ecosystems: Go, .NET and Java.** Only after 2 is confirmed
   (or there's a better plan for keeping logins alive), because these tools
   mostly read static config files, like npm. Each would follow the same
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
6. **APK packages.** Support Chainguard OS / Wolfi packages from
   `apk.cgr.dev`, mainly for building images on the laptop (apko, melange,
   or Dockerfiles that run `apk add`). To research: how those tools
   authenticate to `apk.cgr.dev`, and what chainctl already provides.

## Later ideas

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
- chainctl messages seen in real logs: offline is `refresh token exchange
  failed (the token is still valid) ... context deadline exceeded`; expired
  is `no session for libraries.cgr.dev and no terminal to sign in at ... no
  credentials available non-interactively`.
- Demo tips (2026-12-03): zsh doesn't treat `#` as a comment in pasted
  commands unless `setopt interactivecomments` is on, so keep paste-ready
  blocks free of trailing comments. Never `cat` `~/.npmrc` or
  `~/.yarnrc.yml` to show or check them: they hold a live token (use
  `status`, or `grep always-auth ~/.npmrc`).
