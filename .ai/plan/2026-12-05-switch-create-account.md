# Create an API account from scratch
Date: 2026-12-05
Status: done

## Summary
`acm switch import` can save an existing live account, and `acm switch create` writes a new API account from a prompted key.

## Goal
Adding an account is either importing one that already exists or creating one from an API key. Neither path has to log in through the client first.

## Acceptance Criteria
- `acm switch import` with no name still imports the legacy Codex and Claude profiles.
- `acm switch import <client> <name>` saves the current live account and does not change it. `--from` and `--description` work as they do for `add`.
- `acm switch create <client> <name>` reads the API key from a hidden terminal prompt, or from one stdin line when stdin is not a terminal. The key is not an argument.
- Create writes only `~/.acm/configs/<client>/<name>/`. Codex, Claude, Gemini, and Grok each get a complete account. Switching that name applies it and keeps framework settings.
- Grok requires `--model`. Gemini rejects `--endpoint` and `--model`.
- Container tests pass.

## Key Decisions
- Import and create are separate commands. `acm switch add` still saves the current live account.
- Claude uses `ANTHROPIC_API_KEY` when there is no endpoint, and `ANTHROPIC_AUTH_TOKEN` plus `ANTHROPIC_BASE_URL` when there is one.
- Grok stores the key on `[model."<name>"].api_key` with `preferred_method = "api_key"`. The endpoint is that model's `base_url`, not `[endpoints]`, so the model list does not require `XAI_API_KEY`.
- Gemini's custom endpoint and model fields are not confirmed, so create accepts only the API key.

## Changes
- Added `acm switch create` and named `acm switch import`.
- Created accounts use the same switch and status path as imported ones.

## Notes
- Verified with `docker build -f Dockerfile.test -t acm-switch-test .` and `docker run --rm --network=none --entrypoint go acm-switch-test test -count=1 -timeout 180s ./internal/core/ ./internal/cli/`.
- Not committed.
