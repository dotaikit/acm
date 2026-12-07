# List saved accounts in switch usage
Date: 2026-12-05
Status: done

## Summary
`acm switch <client>` lists the accounts actually saved for that client. In a terminal it opens the menu.

## Goal
The usage line must not keep offering only the original built-in account names after other accounts exist.

## Acceptance Criteria
- Non-terminal `acm switch codex` prints the saved account names.
- An empty client prints `name|status` instead of the old built-in names.
- A terminal opens the existing selection menu.
- Container tests pass.

## Key Decisions
- The menu was already reading saved accounts. The usage line was still using the built-in order.
- Terminal detection follows the same stdin check as the API-key prompt.

## Changes
- Switch usage reads `~/.acm/configs`.
- A real terminal is recognized when `IsTerminal` is not set by the caller.

## Notes
- A binary built before this change still prints the old usage line.
