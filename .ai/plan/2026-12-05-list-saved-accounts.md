# List saved accounts
Date: 2026-12-05
Status: done

## Summary
`acm list` shows the accounts saved for `acm switch`. Legacy runtime profiles stay on the same command only when that older directory still has entries.

## Goal
A migrated machine should not report `no profiles` when saved switch accounts exist.

## Acceptance Criteria
- `acm list` prints each switch client, its current token, and the saved account names.
- The current account is marked when the live account matches a saved one.
- Clients with no saved account are shown as `not imported` when any saved account exists.
- An empty ACM home still prints `no profiles`.
- A home that only has legacy runtime profiles keeps the previous profile list.
- Container tests pass.

## Key Decisions
- `acm list` reads `~/.acm/configs`, the store used by `acm switch`.
- Legacy `~/.acm/runtime` profiles are still listed, after the saved accounts, so older `acm import` results do not disappear.

## Changes
- `acm list` renders switch accounts and current status.
- The command summary now describes saved accounts.

## Notes
- Codex can still show `custom or modified` when account fields differ and no switch has been recorded. Listing the saved names is separate from choosing one of them.
