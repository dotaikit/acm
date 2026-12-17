# Inspect the base and saved fields; compare two configs
Date: 2026-12-17
Status: done

## Summary

Added read-only `acm config show --fields`, `acm config show <client> --base` and `acm config diff <client> <a> <b>` with built-in account-field classification and `--keep`; one review round fixed provider-table classification and display; all item-17 gates pass.

---

## Goal

Users cannot see what the base holds or which fields a saved config sets without reading `~/.acm/applied/<client>/stack.json` (which holds secrets) or exporting files. They also need to keep two configs aligned so that only account fields (endpoint, token, login) differ, and today there is no way to see how two configs differ.

Add read-only inspection:

1. Show the base values the current config covers.
2. Show every field a saved config sets.
3. Compare two saved configs, separating account fields from the rest, so the user can align them by hand (`acm config edit` or manual edits).

No command in this plan writes any file. Automatic alignment is out of scope (user decision).

## Acceptance Criteria

### A · Account field classification

1. One built-in account-field list per client lives in core and is used by every command below. It covers at least:
   - Codex: `auth.json` (whole file), `openai_base_url`, `chatgpt_base_url`, `forced_chatgpt_workspace_id`, `preferred_auth_method`, `forced_login_method`, and, inside the selected provider table, `base_url`, `experimental_bearer_token`, `http_headers`, `env_key`, and any other credential-bearing provider key the code already treats as secret.
   - Claude: `env.ANTHROPIC_BASE_URL`, `env.ANTHROPIC_AUTH_TOKEN`, `env.ANTHROPIC_API_KEY`, and credential files acm tracks.
   - Gemini: `.env` keys acm tracks as secrets, `GOOGLE_GEMINI_BASE_URL`, `oauth_creds.json`, and the auth selection in `settings.json`.
   - Grok: `endpoints` and endpoint URLs on models, `auth.json`, and API key fields.
   The Worker confirms the list against the fields acm already tracks for each client and reports any change made to this list and why.
2. Secret detection reuses the existing secret rules. Secrets are never printed: text and JSON show them as `(set)` / changed, never the value.

### B · `acm config show` additions

3. `acm config show <client> <name> --fields` lists every tracked field the saved config sets, one per line: file, key path, value (secrets masked), and an `account` mark on account fields. Whole tracked files (such as `auth.json`) appear as one entry with their identity summary when one exists, not their content.
4. `acm config show <client> --base` lists the base values the current config covers (from the applied record), in the same format, plus a line naming the current config. A key the base did not have (the config added it) is shown as `(absent)`, so the user can see the key is removed when switching away. With no current config, it exits 1 with a clear message and changes nothing.
5. `--base` and `<name>` are mutually exclusive. `--fields` requires `<name>`. Invalid combinations exit 2 with usage help.
6. Both support `-j|--json` with a documented schema in `docs/cli.md`.
7. The existing `acm config show <client> <name>` summary output is unchanged.

### C · Compare two saved configs

8. `acm config diff <client> <a> <b>` compares two saved configs. The existing `acm config diff [client]` behavior is unchanged. Exactly two names are required. One name exits 2 with usage help.
9. Output has two sections: `Account fields` (differences expected) and `Other fields` (differences to align). Each row shows the file, key path, value in `<a>`, value in `<b>`, with `(absent)` for missing values and secrets masked (equal secrets shown as `same`, different as `differs`, never the value). When `Other fields` is empty, print a line saying the configs are aligned apart from account fields.
10. Codex provider tables are compared by role, not by name: the table named by each config's `model_provider` is compared as `model_providers.<selected>`. Keys inside it are classified per item 1. A different provider table name is itself reported under `Other fields` only if the user's alignment would be affected (the Worker decides and documents; default: report the two names as one informational row). Other provider tables a config carries are compared by name.
11. `--keep <field>` (repeatable) treats extra key paths as account fields for this run only. Unknown or malformed paths exit 2 and name the path. Nothing is saved.
12. Exit codes: 0 when the comparison ran (aligned or not), 1 when a config is missing or unreadable, 2 for invalid arguments. `-j|--json` gives `client`, `a`, `b`, `account_fields`, `other_fields`, `aligned`, with the schema in `docs/cli.md`.
13. The comparison reads saved configs only. It never reads or locks live client files beyond what loading saved configs already requires, and it does not finish journals that need writes. If a pending journal for the client must be finished first, follow the existing rule other read commands use and document it.

### D · Docs, help, completion

14. README config section, `docs/cli.md` output contract, command help with examples, and shell completion for the new flags and the two-name `diff` form.
15. English only. Neutral placeholders (`work`, `relay`, `relay.example`). No real config, relay, or host names.

### E · Tests and gates

16. Unit and CLI tests with temporary homes: classification per client; `--fields` masking; `--base` including `(absent)` and no-current-config; compare with equal and different secrets; Codex provider tables with different names; `--keep`; invalid argument combinations; JSON schemas; unchanged existing `show` and `diff` output. No file under the temp home changes after any of these commands (compare a tree hash before and after).
17. Gates: `go build ./...`, `go vet ./...` (linux, windows, darwin), gofmt, `go test ./...`, `go test -race ./...`, Docker suite `--network=none`, five cross-builds.

### Out of scope

- Any command that changes a config to align it (`align`, shared settings layers).
- Saved custom account-field lists.

## Key Decisions

- The account-field list is in `internal/core/switch_inspect.go` and is narrower than the tracked field list. In Codex, every provider table's `base_url`, `requires_openai_auth`, token, headers and `env_key` count as account fields, not only the selected table's (review round 1). `model_provider` is an informational selector row. Claude adds `apiKeyHelper` and `CLAUDE_CODE_OAUTH*`. Gemini adds `GOOGLE_GENAI_USE_VERTEXAI` and both `security.auth` settings. Grok adds `auth.preferred_method`.
- Codex compares each config's selected provider at `model_providers.<selected>`. Suppose the other config also stores a table with that ID as an extra table. That table is then listed once by name, and the side whose table was already compared by role shows `(by role)` instead of `(absent)`. Rows show stored labels, never a placeholder.
- Comparison decides equality before masking. Secrets show `same` or `differs` in a `Secret` column.
- Saved-config views never touch live files and never replay journals. A pending recovery exits 1 and points to `acm config status`. The read lock opens an existing lock file read-only and never creates one, so a fresh home stays unchanged.

## Changes

- New: `internal/core/switch_inspect.go`, `internal/core/switch_compare.go`, and tests `internal/core/switch_inspect_test.go` and `internal/cli/config_inspect_test.go`.
- Changed: `internal/core/keydoc.go`, `internal/core/switch_lock*.go` (non-creating lock), `internal/cli/command.go`, `command_run.go` and `complete.go`, `README.md`, and `docs/cli.md`.

## Notes

- Review round 1 came from a smoke run on a private copy of real configs. It found extra provider tables classified as settings, duplicate `(absent)` rows, a literal `<selected>` value, and an unlabeled secret column. The first Worker stopped on codex 429 rate limits partway through the fix. A second codex Worker finished it.
- A real saved Codex config carried another config's provider table, left over from an earlier save. The new comparison surfaces it. Cleaning it up is the user's call.
- Automatic alignment is out of scope (user decision).
