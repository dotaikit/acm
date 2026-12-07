# Round 3 quality fixes
Date: 2026-12-06
Status: done

## Goal

Fix account-identity mistakes that the review showed already hold in the code. Do not change the status wording that is already confirmed, and do not make switch follow `CODEX_HOME`.

## Acceptance Criteria

- Claude switch and "already the current account" both follow `settings.json`. When `patch.json` conflicts with it, rewrite the patch from `settings.json` before applying. An old patch must not write another secret into the live files.
- A non-empty top-level `apiKeyHelper` is part of the Claude identity. Two accounts that differ only in this field are not the same account.
- A comment at the end of a TOML table header still belongs to that table. Grok's `[auth] # note` takes part in compare and write-back.
- A missing account file is still empty. When the read is a directory, a permission error, or damaged content, status and switch fail and do not write `active.json`.
- In `.env`, spaces or tabs after `export` are both recognized as an account assignment. Switching to an account that does not have that key no longer leaves it in the live files.
- After Codex has written `auth.json`, if the config, `.mode`, or `active.json` write fails, live auth, config, and `.mode` are restored to their pre-write state.
- `acm switch <client> status` does not import old configs. When it finds old configs, it only prints the import command.
- The status line uses a separate name list to decide whether there are multiple accounts, so a separator inside a name does not change the result.
- Failed test output does not print secrets or a whole config.
- `go test ./...` from `docker run --rm --network=none acm-switch-test` passes. The image is rebuilt from the current source. Do not run `go test`, `go run`, or `acm switch` on the host.
- Do not change the installed acm binary, `~/.acm`, the rollback directory, shell config, or live client configs. Do not run git.
- Tests run only in Docker. Updating the installed binary is out of scope.

## Summary

`go test ./...` passes in the container. Claude follows `settings.json` and rewrites a conflicting patch. Codex restores live files when a later write fails. Failure assertions no longer print test secrets. The installed `acm` binary was not replaced.

## Changes

- The Claude identity includes `apiKeyHelper`. A conflicting `patch.json` is rewritten from `settings.json` before the switch.
- A damaged or unreadable account file makes status and switch fail, and does not write `active.json`.
- `.env` accepts a space or a tab after `export`. A comment at the end of a TOML table header still belongs to that table.
- When Codex fails after writing `auth.json`, it restores auth, config, and `.mode`.
- `acm switch <client> status` only suggests import. It does not import. Failed test output does not print secrets.

## Notes

- Interactive `acm switch <client>` still imports when the account directory is missing.
- Codex `auth.json` is still compared by bytes. Non-JSON content is not separately classified as damaged.
- The installed binary is still the one that was already installed. Updating it is out of scope.

## Key Decisions

- Accept M2, M3, M4, M5, M6, M7, M8, m1, and m2. See `.ai/tmp/review-r2-quality-triage.md`.
- Reject the rule that an empty identity cannot name an official Claude account, and reject the `name (modified)` display. That behavior is already confirmed.
- Defer interactive menu numbers, the runtime-profile arrow, byte-level auth comparison, an incomplete add, and a second operator's hands-on check.
