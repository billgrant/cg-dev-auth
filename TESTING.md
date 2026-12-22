# Testing that each tool really uses Chainguard

Each recipe installs something in a fresh scratch directory, then uses
`chainctl libraries verify` to check that what arrived was built by
Chainguard. `verify` checks artifacts against Chainguard's attestations;
coverage near 100% means the packages came from Chainguard Libraries.

Run `cg-dev-auth status` first; everything it lists should be ✓.

If you belong to more than one organization, add `--parent YOUR_ORG` to the
`chainctl libraries verify` commands.

> Coverage below 100% isn't automatically a misconfiguration. With upstream
> fallback on, packages Chainguard hasn't built yet are served from upstream
> and won't verify. A misconfigured tool shows close to 0%.

## pip

```sh
mkdir -p /tmp/cg-pip && cd /tmp/cg-pip
pip3 download flask                     # flask and its dependencies, as wheels
chainctl libraries verify *.whl
```

`pip3 download` prints `Looking in indexes: https://****@libraries.cgr.dev/python/simple/`.
Add `--detailed` for one line per wheel.

## uv

```sh
mkdir -p /tmp/cg-uv && cd /tmp/cg-uv
uv venv                                 # creates .venv
uv pip install flask
chainctl libraries verify --detailed .venv/
```

To see the index uv used: `uv pip install -v flask 2>&1 | grep libraries.cgr.dev`.

## npm

```sh
mkdir -p /tmp/cg-npm && cd /tmp/cg-npm
npm init -y
npm install express
grep -m3 '"resolved"' package-lock.json      # https://libraries.cgr.dev/javascript/...
chainctl libraries verify package-lock.json
```

You can also verify what's on disk: `chainctl libraries verify node_modules`.

## Yarn

Yarn has two very different generations, and cg-dev-auth configures both:

| | Yarn Classic (1.x) | Yarn Berry (2, 3, 4) |
|---|---|---|
| `yarn --version` | `1.22.x` | `4.x` |
| Reads registry config from | `~/.npmrc` | `~/.yarnrc.yml` |
| Get it | `npm install -g yarn` or `brew install yarn` | inside a project: `yarn set version stable` (needs Yarn installed first) |

`yarn --version` inside a project tells you which one that project uses: a
project with `packageManager: "yarn@4..."` in `package.json`, or a
`.yarnrc.yml` with `yarnPath`, runs Berry even if the global `yarn` is 1.x.

### Yarn Classic

```sh
mkdir -p /tmp/cg-yarn1 && cd /tmp/cg-yarn1
yarn --version                          # should print 1.x
echo '{"name":"t","version":"1.0.0"}' > package.json
touch yarn.lock                         # this directory is its own project (see below)
yarn add express
grep -m3 resolved yarn.lock              # https://libraries.cgr.dev/javascript/...
chainctl libraries verify yarn.lock
```

If `yarn add` fails with `Couldn't find package "..." on the "npm" registry`,
`~/.npmrc` is missing `always-auth=true`. Yarn Classic needs it to send the
token. cg-dev-auth adds it when it detects Yarn 1.x, so run
`cg-dev-auth install` again after installing Yarn 1.x (the background
refresh also adds it within a few minutes). `cg-dev-auth status` warns about
this.

### Yarn Berry

```sh
mkdir -p /tmp/cg-yarn4 && cd /tmp/cg-yarn4
echo '{"name":"t","version":"1.0.0"}' > package.json
touch yarn.lock                         # this directory is its own project (see below)
yarn set version stable                 # switches this directory to Berry
yarn --version                          # should print 4.x
yarn config get npmRegistryServer       # https://libraries.cgr.dev/javascript
yarn add express
yarn npm info express --fields dist --json | grep tarball   # https://libraries.cgr.dev/javascript/...
```

`chainctl libraries verify yarn.lock` reports about 0% for Berry lockfiles,
with "without a usable digest". That's expected: Berry records checksums of
its own repacked zip files, not of the registry tarballs, so they can't be
matched to attestations. The tarball URL above is the reliable check.

The empty `yarn.lock` matters. Without it, Yarn walks up the directory tree
and treats the first `package.json` it finds as the project root. A stray
`/tmp/package.json` then gives Yarn Berry's `The nearest package directory
... doesn't seem to be part of the project declared in /private/tmp`, and
`yarn set version` writes `.yarnrc.yml` and `.yarn/` into the parent
directory. If that already happened, delete those leftovers from the parent.

## Docker

```sh
docker pull cgr.dev/YOUR_ORG/IMAGE:TAG
```

To list the images your org can pull: `chainctl images repos list --parent YOUR_ORG`.
To find Chainguard equivalents of the images a project uses: `chainctl images discover`.

If the pull fails with `unauthorized`, check `cg-dev-auth status`; the
`helper` line runs the credential helper directly.

## Which build you get (pip and uv)

```sh
for s in flask flask==3.1.2 flask==3.1.3; do
  echo $s | uv pip compile -q --no-deps --no-header --emit-index-annotation -
  pip3 install --dry-run --no-deps --ignore-installed $s | grep Would
done
```

Expect the newest Flask from `python`, then 3.1.2+cgr.1 from
`python-remediated`, then 3.1.3 from `python`. If the first is 3.1.2+cgr.1,
something is setting uv's `index-strategy`: check `cg-dev-auth status`.

## Comparing upstream with Chainguard

`off` puts back the registries you had before cg-dev-auth; `on` switches
back. Use a fresh directory each time, so lockfiles and installed packages
from the other source don't carry over.

```sh
cg-dev-auth off npm
mkdir -p /tmp/up-npm && cd /tmp/up-npm && npm init -y >/dev/null && npm install express
chainctl libraries verify package-lock.json       # low: these came from npmjs
cg-dev-auth on npm

cg-dev-auth off python
mkdir -p /tmp/up-pip && cd /tmp/up-pip && pip3 download flask
chainctl libraries verify *.whl                   # low: these came from PyPI
cg-dev-auth on python
```

pip and uv keep a local cache keyed by URL, so the "off" run downloads
from PyPI even after earlier Chainguard runs. npm's cache is keyed by
content hash, and Chainguard builds have different hashes from npmjs, so
the two don't mix either.

## Background refresh (macOS)

npm and yarn store a token that lasts about an hour. The LaunchAgent replaces
it every 5 minutes.

```sh
launchctl print gui/$(id -u)/dev.cg-dev-auth.refresh | head -20   # loaded?
tail -f ~/Library/Logs/cg-dev-auth.log                             # one line per run
```

The real test: leave the machine for over an hour (including sleep), then:

```sh
cd /tmp/cg-npm && rm -rf node_modules && npm install    # should work without a refresh
```

## Login expiry warnings

The chainctl login lasts about 20 hours. `status` shows when it ends:

```sh
cg-dev-auth status | sed -n '/^chainctl/,/^npm/p'
#   ✓ login        logged in; login expires at Tue 09:57 (in 16h14m)
```

Check the estimate: it should be about 20 hours after your last
`chainctl auth login`. If your org uses a different lifetime, set
`login_lifetime` in `~/.config/cg-dev-auth/config.yaml`.

### The prompt warning

With `cg-dev-auth install --shell-hook`, open a new terminal, then fake a
warning:

```sh
printf '⚠ test warning' > ~/.config/cg-dev-auth/prompt-message
# press Enter: the yellow line appears once, not before every prompt
cg-dev-auth refresh     # rewrites the file from the real state; normally empty
```

To see a real "expires soon" warning without waiting 18 hours, temporarily
widen the warning window:

```sh
# in ~/.config/cg-dev-auth/config.yaml
warn_before: 24h
```

Within 5 minutes (or straight away after `cg-dev-auth refresh`), new
terminals show `⚠ Chainguard login expires at …`, and the background
refresh sends the matching notification (`grep notification
~/Library/Logs/cg-dev-auth.log` shows whether it was sent). Put
`warn_before` back to `2h` afterwards.

### Clicking the notification

Notifications come from terminal-notifier (installed with the Homebrew
cask). Check it's allowed to show them:

```sh
terminal-notifier -diagnose     # authorization, alert style, Focus modes
cg-dev-auth status | grep notify
```

Set System Settings → Notifications → terminal-notifier → alert style to
**Alerts** (**Persistent** on recent macOS), so notifications stay until you
close or click them. With the default, **Banners**, they slide away after
about five seconds. The log still says `sent`, and `status` can't tell the
two styles apart, so you have to check this one by eye.

To see one without waiting, use the `warn_before: 24h` trick above, clear
the 2-hour throttle and run the background job now:

```sh
rm -f ~/.config/cg-dev-auth/last-notify-*
launchctl kickstart -k gui/$(id -u)/dev.cg-dev-auth.refresh
grep notification ~/Library/Logs/cg-dev-auth.log | tail -1
# … notification sent (terminal-notifier): Chainguard login expires at …
```

A notification appears top right: *"Chainguard login expires at 15:04:
click to log in"*. Wait ten seconds: it should still be there. If it slid
away, the style is still Banners. Click it: a Terminal window opens and runs
`cg-dev-auth login`, the browser opens, and once you've signed in the
window shows the refresh. `status` then shows a fresh expiry about 20
hours away.

With `warn_before: 24h` still set, even a fresh login counts as "expiring
soon", so the prompt warning stays. Put `warn_before` back to `2h` and run
`cg-dev-auth refresh`: the warning clears.

### Logging in before the login expires

```sh
cg-dev-auth status | grep login     # note the expiry
cg-dev-auth login                   # "only renewed the current login", then the browser opens
cg-dev-auth status | grep login     # expires about 20 hours from now
```

### A real expiry

`chainctl auth logout` ends the login straight away:

```sh
chainctl auth logout
cg-dev-auth refresh                 # fails: login expired
cg-dev-auth status | head -6        # ✗ login  login expired
# new terminal: ⚠ Chainguard login expired: run cg-dev-auth login
cg-dev-auth login                   # browser sign-in; the warning clears
```

`chainctl auth logout` may word its error differently from a login that
expired on its own. If `status` shows `token request failed` instead of
`login expired`, send the message so it can be added to the patterns.

### Offline is not "expired"

Turn Wi-Fi off, then run the agent by hand:

```sh
cg-dev-auth agent       # takes about a minute: it retries, then prints
# … offline: could not reach Chainguard after 4 attempts; will retry next run
```

There should be no notification and no prompt warning. Turn Wi-Fi back on,
and the next run (or `cg-dev-auth refresh`) succeeds.
