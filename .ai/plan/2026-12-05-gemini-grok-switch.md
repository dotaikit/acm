# Gemini and Grok account switch
Date: 2026-12-05
Status: done

## Summary
`acm switch` now saves and applies Gemini and Grok accounts without replacing framework settings.

## Goal
`acm switch` saves and applies Gemini and Grok accounts the same way it does for Codex and Claude. Framework settings stay on the live files.

## Acceptance Criteria
- `acm switch gemini` and `acm switch grok` accept saved account names.
- Gemini switching changes the auth selection, API env keys, and `oauth_creds.json`. UI, MCP, sandbox, and enforced auth stay.
- Grok switching changes `auth.json` and the model, endpoint, and auth tables. Permission, UI, hooks, and trusted folders stay.
- A missing credential file in the saved account removes that live credential file.
- Editing only framework settings keeps the current account name.
- Container tests pass.

## Key Decisions
- Gemini account state is the auth selection, the API env keys, and `oauth_creds.json`.
- Grok account state is `auth.json` plus the models, endpoints, and auth tables.
- There is no legacy import for either client.

## Changes
- Added Gemini and Grok to `acm switch`, including add, remove, and status.
- Account files are optional when at least one is present.

## Notes
- Verified with `docker build -f Dockerfile.test -t acm-switch-test .` and `docker run --rm --network=none --entrypoint go acm-switch-test test -count=1 -timeout 120s ./internal/core/ ./internal/cli/`.
