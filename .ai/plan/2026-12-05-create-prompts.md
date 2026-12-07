# Prompt for account fields when creating
Date: 2026-12-05
Status: done

## Summary
On a terminal, `acm switch create` asks for the description, endpoint, and model before the API key. Flags already supplied are not asked again.

## Goal
Creating an account collects the account fields instead of leaving them empty unless the user knows the flags.

## Acceptance Criteria
- A terminal create asks for description, endpoint, and model, then the API key.
- An empty answer skips an optional field. Grok still requires a model.
- Gemini asks only for the description and API key.
- A field passed with a flag is not prompted.
- A pipe still reads only the API key from stdin.
- Container tests pass.

## Key Decisions
- Prompts stay on stderr. The key is still read with echo disabled.
- Earlier answers are read one byte at a time so the key remains for the hidden read.

## Changes
- `acm switch create` prompts for the missing account fields on a terminal.

## Notes
- A binary built before this change does not ask for these fields.
