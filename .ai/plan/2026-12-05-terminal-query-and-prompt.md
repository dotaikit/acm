# Consume terminal replies and cache update notices
Date: 2026-12-05
Status: done

## Summary
Interactive client launch no longer leaves a mode reply in the shell input, and the update notice no longer waits on the npm registry.

## Goal
`codex --version` prints the version and returns the prompt. The next input line stays empty, and the command does not wait on a network request.

## Acceptance Criteria
- A DECRQM reply is read before the terminal is given back. It does not remain in the input buffer.
- Mode 1049 is still left only when the terminal reports it on.
- A query is not sent when this process cannot read the controlling terminal.
- `acm client prompt` reuses a notice for 24 hours. A slow registry check stops after 400ms and is retried after one hour.
- Container tests pass.

## Key Decisions
- The reply `CSI ? 1049 ; 2 $ y` means the alternate screen is off. Unread, the shell shows `1049;2$y`.
- The process group is claimed before the query. ENOTTY still allows the query, because that reply cannot reach the parent shell.
- The notice cache is only for the launch prompt. `acm client update` still asks the registry directly.

## Changes
- Read terminal replies with a foreground process group and a bounded poll.
- Cache the launch-time update notice.

## Notes
- The installed shim still starts `acm client prompt` before the client. A fresh notice file makes that process local.
