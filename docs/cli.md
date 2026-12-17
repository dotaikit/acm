# CLI output

Command results go to stdout. Records use aligned label and value rows with sentence-case labels. Lists use tables or group related rows under a heading when a table would repeat the group. Columns align by terminal display width, including CJK characters and emoji. Actions and empty results print a sentence-case outcome. Progress, warnings, questions, and errors go to stderr. Diagnostics such as `doctor` may return a result on stdout and a nonzero status when the result needs attention.

`config list` groups saved configs under client headings. The current config has a `->` marker, and any edit marks appear beside the heading. The heading shows the state when the list has no current-config row. Terminal output colors the heading and highlights the current config. It dims other config names and descriptions. Descriptions appear beside the names when present.

Commands that offer `--json` also accept `-j`. They emit a single indented JSON document with stable field names, including on failure. A failure that cannot produce the normal result includes an `error` field. Lists in JSON use arrays, including empty arrays. Details that contain credentials are redacted in both formats. acm replaces terminal control characters in text fields before printing them. [Endpoint display rules](../README.md#command-surface)

Stderr notices use `acm: note:` for backups and other completed actions, `acm: hint:` for next steps, and `acm: warning:` for conditions that require attention.

| JSON command | Result fields |
| --- | --- |
| `version` | `version`, `commit`, `build_date` |
| `doctor` | `checks`, with `name`, `status`, and `detail` |
| `upgrade` | `current`, `channel`, `latest`, `status`, `asset`, `managed_by`, `upgrade_command`, `executable`, `shims`, `rollback`, `recovery`, `timings_ms`. Optional fields include `requested_channel` and `release_policy` for package-manager installations, `error` on failure, and `help` for usage or recovery guidance. |
| `client list` | `clients`, with `client`, `installed`, `version`, `path`, and an optional `problem` |
| `client install`, `client update` | `registry` (the `ACM_NPM_REGISTRY` override or `npm configured registry`) and `clients`, with `client`, `state`, `current`, and `target` |
| `config status` | `clients`, with `client`, `state`, `config`, `edited`, `base_edited`, and `problem` |
| `config list` | The status fields and each client's `configs`, with `name`, `description`, and `current` |
| `config show` | `client`, `name`, `description`, `login`, `identity`, `endpoint`, `model`, `key_set`, `credentials`, `current` |
| `config show --fields`, `config show --base` | `client`, `name`, `base`, `fields` |
| `config export` | `client`, `name`, `dir`, `files` |
| `config diff` | `clients`, with `client`, `config`, `busy`, `config_changes`, `base_changes`, and `warnings`; `error` on failure |
| `config diff <client> <a> <b>` | `client`, `a`, `b`, `account_fields`, `other_fields`, `aligned` |
| `config backups` | `backups`, with `client`, `time`, `reason`, and `path` |
| `config field list` | `client` and `fields`, with `file`, `key`, `scope`, and `custom` |

Upgrade checks report `up-to-date`, `installed version is newer`, `update available`, or `native reinstall available`. When the installed version is newer, `help` points to the pinned installer for the selected version. Homebrew and Scoop always use `stable` as the effective `channel`. Their `requested_channel` is the saved or one-shot selection and `release_policy` explains where previews are available. A package-manager check exits 0 with status `no formal release` and an empty `latest` when there is no signed formal release.

Upgrade attempts can also report `updated`, `confirmation required`, `cancelled`, `failed`, or `recovery pending`. A result with `status` set to `updated` can still exit 1 if a post-install step failed. The `recovery` field gives the recovery directory when one remains after a failure or interrupted update. Diff changes include `file`, `key`, `label`, `from`, `to`, and `secret`. Secret changes use `changed` for both values.

## Config inspection

`acm config show <client> <name> --fields -j` returns the saved config's tracked fields. `acm config show <client> --base -j` returns only the base entries covered by the current config in the applied record. Both return:

- `client`, `name` (strings): client and saved config name, or the current config name for the base.
- `base` (boolean): true for `--base`.
- `fields` (array): each entry has `file`, `key`, `value` (display strings), `account` and `secret` (booleans). A whole credential file is one `*` entry, with an identity label when available. Missing base values use `(absent)`. Secrets use `(set)`, never their contents.

`acm config diff <client> <a> <b> --json` compares two saved configs, without consulting live values. It returns:

- `client`, `a`, `b` (strings): client and config names in argument order.
- `account_fields`, `other_fields` (arrays): rows with `file`, `key`, `a`, `b` (strings), `secret`, `same` (booleans). Row values are display strings, including `(absent)` for missing fields and `(set)` for secrets. Equal non-secret values are omitted. Secret rows report `same` or `differs` in text. Use the JSON `same` flag, not the display strings, to compare masked or abbreviated values.
- `aligned` (boolean): true when no other field differs. A successful comparison exits 0 either way.

Account fields include credentials, login choices and endpoints. For Codex these include `base_url`, `experimental_bearer_token`, `http_headers`, `env_key`, `requires_openai_auth` and other secret keys in **every** provider table, including those not selected.

Codex compares the provider selected by each `model_provider` as `model_providers.<selected>`. Different selectors are one informational account row, since a table rename alone does not require alignment. If both selected providers use their own IDs as `name`, those labels are equivalent. Otherwise a name difference shows the stored labels. Settings such as `wire_api` still compare.

Other provider tables compare by name. If one config carries an extra table that the other selects, the extra table keeps its own key path. In both text and JSON, `(by role)` on the selected side means the table was already compared under `model_providers.<selected>`, not that the table is absent.

Repeat `--keep <field>` to move additional key paths into account fields for this comparison only. Use an exact path present in either config, without a filename or wildcard, e.g. `--keep model --keep 'model_providers.<selected>.wire_api'`. Unknown paths and invalid argument combinations exit 2.

The three inspection forms do not write files or run recovery. A busy client, pending journal, missing or unreadable config, or missing current config for `--base` exits 1. For pending recovery run `acm config status <client>` separately first. Saved-config operations need no current config; they use the registered custom field names when present.

## Special formats

- `completion` prints a shell script. `__complete` prints tab-delimited candidates and a completion directive.
- `client shell` prints a shell statement suitable for evaluation by a POSIX shell.
- `client run` and managed shims pass the client's streams and exit status through. acm's launch notices and errors go to stderr.
- `version` keeps the single-line `acm VERSION` format used by the installers and rollback steps. Help prints command usage.

## Confirmations

acm prompts when stdin and stderr are terminals. A question is one short line, such as `Upgrade now? [y/N]`; the facts it rests on (paths, backups, what changes) are printed before it as an aligned record on stderr. Yes/no confirmations use `[y/N]` and accept `y` or `yes` regardless of case or surrounding whitespace. Declining or cancelling exits 0 and prints `Cancelled. Nothing was changed.` to stderr. A missing answer in a non-interactive run exits 2 and names the option that supplies it.

| Command | Unattended input |
| --- | --- |
| `upgrade`, `client migrate`, `config remove`, `config discard` | `--yes` (`-y`) |
| `config save` | `--to config\|base\|all --yes` |
| `config use` | Supply the name. For unsaved changes, choose `--save` or `--discard`. |
| `config edit` | Use `--keep-live` or `--take-config` to resolve differing live values. |
| `config create`, `config edit` | Read a key with `--api-key-stdin`. Set an endpoint with `--endpoint-file` or `--endpoint-stdin` to keep it out of command arguments. Give the endpoint line first when reading both values from stdin. |

## Exit status

Unless specified below, 0 means success, including a cancelled prompt or a no-op. Runtime failures exit 1 and invalid invocations exit 2.

| Command | Additional exit status details |
| --- | --- |
| `help`, `version`, `completion` | Follow the general rule. |
| `doctor` | 1 if any check is `error`. Missing paths and warnings alone exit 0. |
| `upgrade` | A successful check exits 0. Replacing the binary on Windows exits 1 when a manual update is available. Lookup, install, and shim refresh failures exit 1. |
| `upgrade channel` | Follow the general rule. |
| `client list` | 1 if the named client's package cannot be validated. An all-client listing reports per-client problems in its rows. |
| `client install`, `client remove`, `client pin`, `client unpin`, `client migrate` | Follow the general rule. |
| `client update` | 1 if an update fails or no installed client could be checked. A valid pin counts as a check. A `latest is older than the installed version` row keeps the installed version and counts as a successful check. A mixed batch can exit 0 with `latest unreadable` rows alongside successful checks or updates. Inspect each row to determine its outcome. |
| `client run` | Uses the child's exit status. A missing launcher exits 127 and a launcher that cannot execute exits 126. |
| `client shell` | Follow the general rule. |
| `config list` | 1 if the named client is busy. An all-client listing reports per-client problems under their headings and exits 0. |
| `config status` | 1 if the named client is busy, has a missing config, or has a read error. Reporting those states for all clients exits 0. |
| `config use`, `config show`, `config create`, `config import`, `config export`, `config edit`, `config rename`, `config remove`, `config save`, `config discard` | Follow the general rule. Choosing to keep conflicting live values during `config edit` returns 1. |
| `config diff` | 0 after reading the diff, even when there are unsaved changes. A named client that is busy or lacks a current config exits 1. The all-client command skips clients without a current config and reports held locks. |
| `config backups`, `config field list`, `config field add`, `config field remove` | Follow the general rule. |
| `__complete` | 0 after writing candidates and the completion directive. |
| `__prompt`, `client prompt`, `__refresh-notice`, `client __refresh-notice`, `__refresh-shims`, `__audit-client-packages`, `__prepare-rollback` | Internal helpers follow the general rule. |
| `__npm-guard`, `client npm-upgrade` | 1 when a managed npm upgrade is blocked and 10 when npm may proceed. The wrapper exits 1 without running npm on a block. On 10 it runs npm and passes through npm's exit status. |
| `__install-lock` | 0 when the inherited lock is held, 1 when it cannot be taken, and 2 when locking is unsupported. |
