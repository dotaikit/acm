# npm resolves client versions; acm registry override; upgrade download via API
Date: 2026-12-17
Status: done

## Summary

npm now resolves client versions against its own configured registry (`ACM_NPM_REGISTRY` overrides it for acm only), a stale registry `latest` never downgrades, and `acm upgrade` downloads through GitHub API asset URLs with safe network causes; all plan-18 gates pass.

---

## Goal

Two host failures on 2026-12-17 showed design flaws.

1. `acm client update` picked grok `1.0.112` from `registry.npmjs.org` (acm's own HTTP lookup in `internal/core/client_fetch.go` `npmLatest`), then ran `npm install <pkg>@1.0.112`. npm used the system-configured registry (a mirror), which did not have that version, so the update failed. acm re-implements npm's tag resolution against a different registry than the one npm installs from. Fix: let npm resolve versions against the registry it is configured to use, and give users an acm-specific registry override.
2. `acm upgrade` checks releases through `api.github.com` but downloads assets through `browser_download_url` (`github.com/.../releases/download/...`, redirecting to `release-assets.githubusercontent.com`). On a host where `github.com` is unreachable but `api.github.com` and `release-assets.githubusercontent.com` work, the download fails. Unclassified network errors also hide the real cause behind "network request failed".

## Acceptance Criteria

### A · npm resolves versions

1. acm no longer queries `registry.npmjs.org` (or any registry) over its own HTTP client for client versions. `npmLatest`, its HTTP path, and errors and diagnostics that only it uses are removed. Every lookup goes through npm.
2. Unpinned install and update run `npm install --prefix <staging> --no-fund --no-audit <pkg>@latest`. After npm finishes, acm reads the installed version from `<staging>/node_modules/<pkg>/package.json`, validates it with the existing version validation, and stores and activates it under that version. The existing staging, verification, activation, and rollback guarantees still hold. If that version is already installed and there is no `--reinstall`, acm drops the staging copy and reports the client as up to date.
3. Check-only paths (`acm client update` "Checking latest versions" phase if it stays, background update notices in `client_notice.go`, any `--check`-style output) use `npm view <pkg>@latest version` (with the same registry handling as install), with the existing metadata timeout.
4. Exact version and saved pin paths keep `<pkg>@<version>`.
5. No downgrade. If npm resolves `latest` to a version lower than the active one (example: a mirror whose `latest` tag is stale), acm does not activate it, keeps the active version, and reports a clear status saying the registry's latest is older than the installed version, naming the registry in use. This is not a failure exit for `update` of other clients.
6. When npm cannot find a requested exact or pinned version, the error names the registry in use and suggests `ACM_NPM_REGISTRY=<url>` for a one-off retry.

### B · acm-specific registry override

7. Environment variable `ACM_NPM_REGISTRY`. When set and non-empty, every npm call acm makes (install, view) gets `--registry <value>`. When unset, npm's own configuration (`.npmrc`, `npm_config_*`, auth, proxy) applies unchanged. acm does not write or replace any `.npmrc`.
8. The value is validated as an absolute `http` or `https` URL. An invalid value is a clear error before any npm call, with nothing changed.
9. The registry in use is reported where useful: `acm client update` and `install` output (text and `--json`) say which registry npm used when the override is set, or "npm configured registry" otherwise. Do not run extra npm commands only to print this, unless it is cheap and stays offline-safe in tests.
10. No saved setting and no new command. Only the environment variable.

### C · `acm upgrade` download path

11. Release assets download through the GitHub API asset endpoint (`asset.url`, `https://api.github.com/repos/<owner>/<repo>/releases/assets/<id>` with `Accept: application/octet-stream`), not `browser_download_url`. The redirect to the asset host is followed. The allowed host list for redirects is updated to match (api.github.com plus the asset hosts); `github.com` is no longer needed. Checksum and signature verification are unchanged.
12. Release test fixtures (`internal/releasetest`, `internal/performance`) are updated to serve the API asset form.
13. Unclassified network errors in `safeUpgradeNetworkError` (and the client npm network diagnostics if they have the same pattern) include the underlying cause in a short, safe form (for example the `net.OpError` op and a short syscall or DNS error), never a full signed URL or query string. Existing classified messages stay.

### D · Docs and help

14. README, `acm client install` and `acm client update` help, and any docs that say acm looks up the latest version on the public npm registry are rewritten: npm resolves versions with its configured registry, `ACM_NPM_REGISTRY` overrides it for acm only, and the no-downgrade rule. `acm upgrade` docs describe API asset downloads if they mention the download host.
15. English only. Neutral placeholders (`registry.example`). No real mirror names in tests or docs.

### E · Tests and gates

16. Unit tests with a fake npm (no real npm, no network): unpinned install reads the version from the staged `package.json`; `ACM_NPM_REGISTRY` adds `--registry` to install and view; invalid override is rejected before any npm call; stale `latest` lower than active is not activated; already-installed resolved version is reported up to date; exact and pinned versions unchanged; npm 404 message names the registry.
17. Upgrade tests: asset download uses the API asset URL with the octet-stream Accept header; redirect host allowlist; no `github.com` request; checksum and signature still verified; unclassified network error message contains the cause and no query string.
18. Gates: `go build ./...`, `go vet ./...` (linux, windows, darwin), gofmt, `go test ./...`, `go test -race ./...`, Docker suite `--network=none`, five cross-builds. Tests never run real clients or touch the real `~/.acm`.

### Out of scope

- `install.sh` and `install.ps1` download URLs (first install from a host without `github.com` access). Note in Notes if they use `github.com`; do not change them.
- Upgrading the host from `0.1.0-pre.12`. pre.12 still has the old download code, so the host needs one manual install or a working `github.com` route after this ships.

## Key Decisions

- acm no longer looks up versions over its own HTTP client. Unpinned install and update run `npm install <pkg>@latest`. The exact version comes from the staged `node_modules/<pkg>/package.json`. The update check and background notices use `npm view <pkg>@latest version`. The check is advisory, because npm resolves `@latest` again during install.
- No downgrade. An older registry `latest` gives the state `latest is older than the installed version`, which is a success. Under the publication lock, acm checks the staged version against the active version again. When npm rejects an older tag with EBADPLATFORM before it writes a manifest, an `npm view` call confirms the tag is older, and acm reports the same state. This happens on the host's mirror, whose grok `latest` is 0.1.4 for darwin only.
- The registry override is the `ACM_NPM_REGISTRY` environment variable only (user decision). It adds `--registry` to every npm call. acm does not touch `.npmrc`. The value must be an absolute http(s) URL and is checked before any npm call. Output shows a sanitized label or `npm configured registry`.
- `acm upgrade` downloads release assets through the API asset `url` with `Accept: application/octet-stream`. Requests may start only at `api.github.com/repos/*/*/releases/assets/<id>`. Redirects may go to the API host or to the release-assets and objects storage hosts. `github.com` is no longer contacted.
- Unclassified upgrade network errors now carry a bounded, safe cause (op, errno, DNS). The text never includes a signed URL or query string.

## Changes

- Core: `internal/core/client_fetch.go` (`runNPM` shared runner, registry override, `npm view`, staged manifest version, npm error codes naming the registry), `client.go` (install and update flow, older-latest state), `client_notice*.go`, `upgrade.go` (API asset URLs, origin checks, network cause).
- CLI: `command.go` help, `command_run.go`, `diag.go`, `jsonout.go` (`registry` field).
- Docs: `README.md`, `docs/cli.md`.
- Tests and fixtures: new `internal/cli/client_registry_linux_test.go` and `internal/core/upgrade_asset_test.go`. Updated the release test server, the performance fixtures, the operations release server, and the existing CLI and core tests.

## Notes

- Gates: build, vet (linux, windows, darwin), gofmt, five cross-builds, `go test`, `-race`, and the Docker suite with `--network=none` all passed. The extra `internal/performance` run failed the 50 ms fixture p95 for config-switch cases. That code did not change, and the Gemini populated-config gate was already pending a clean solo run (MEMORY.md). The registry and upgrade benchmark cases passed.
- `install.sh` and `install.ps1` still download from `github.com` (out of scope). The host runs `0.1.0-pre.12`, which still has the old download code. It needs a working `github.com` route or one manual install to get this fix.
- Asset downloads now go through the GitHub API, which adds requests against the unauthenticated rate limit (60 per hour).
