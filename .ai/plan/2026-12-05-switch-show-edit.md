# Show and edit saved accounts
Date: 2026-12-05
Status: done

## Summary
`acm switch show` prints an account summary without secrets. `acm switch edit` changes the saved account, and applies that change to the live config when the account is current.

## Goal
A saved account can be inspected and changed without opening its files or printing its key.

## Acceptance Criteria
- `acm switch show <client>` shows the live account. `acm switch show <client> <name>` shows the saved account.
- The summary includes description, login, endpoint, model, whether a key is set, and whether it is current. Secrets and tokens are not printed.
- `acm switch edit` changes description, endpoint, model, or the API key. The key is read from the terminal.
- Gemini accepts only a key. A ChatGPT or OAuth login accepts only a description.
- Editing the current account updates the live account fields. Editing another account leaves the live files unchanged.
- Container tests pass.

## Key Decisions
- Show and edit use the same account fields as switch. Framework settings stay out of both commands.
- A login account is not converted into an API account. That remains `acm switch create`.
- The edited copy is the saved account. The live files change only when that account is the current one.

## Changes
- Added `acm switch show` and `acm switch edit`.
- API-key edits keep one key field for the account shape and refresh the stored patch.
- Grok model edits move the existing key onto the named model.

## Notes
- A binary built before this change does not include these commands.
