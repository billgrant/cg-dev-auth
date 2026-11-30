# Roadmap

Status as of 2026-11-30.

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
3. **Opt-in alert window with a "Log in now" button.** The goal is to know
   *before* the login expires, at a convenient moment (say, before a demo),
   not to find out from a 401. Logging in early resets the clock: a new
   sign-in gives a fresh ~20 hours.
   - Opt-in (`alerts: true` in the config, or `install --alerts`), because
     it interrupts whatever you're doing.
   - Shown by the background job with `osascript` `display alert`, which
     needs no notification permission. It closes itself after a few minutes
     so it doesn't hold up the next run.
   - **Before expiry** (at `warn_before`): "Chainguard login expires at
     15:04", with buttons **Log in now** and **Later**. "Later" waits until a
     second reminder closer to expiry (e.g. 30 minutes before).
   - **After expiry:** "Chainguard login expired", with **Log in now**.
   - **Log in now** runs `chainctl auth login` from the background job: the
     browser opens, you sign in, and the job refreshes everything. To check:
     that the browser sign-in works when started from a LaunchAgent, and
     what happens if you close the browser without signing in.
   - Throttled like notifications, so an ignored alert doesn't come back
     every 5 minutes.

   Related: `display notification` banners from the background job are
   dropped by macOS. `osascript` reports success, but nothing appears
   (seen 2026-11-30); from Terminal they appear. The likely cause is that
   they're attributed to Script Editor, which has no notification
   permission. Try allowing Script Editor in System Settings →
   Notifications; if that's the fix, document it in the README.
4. **More ecosystems: Go, .NET and Java.** Only after 2 is confirmed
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
5. **APK packages.** Support Chainguard OS / Wolfi packages from
   `apk.cgr.dev`, mainly for building images on the laptop (apko, melange,
   or Dockerfiles that run `apk add`). To research: how those tools
   authenticate to `apk.cgr.dev`, and what chainctl already provides.

## Later ideas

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
- Revisit Yarn Classic's `always-auth` detection. It worked once `install`
  was re-run with Yarn 1 on PATH; writing it to `~/.yarnrc` instead (which
  npm doesn't read) might remove the need for detection. Untested.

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
