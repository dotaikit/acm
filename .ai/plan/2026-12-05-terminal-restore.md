# Terminal restore on client launch
Date: 2026-12-05
Status: done

## Summary
Managed-client launches on a terminal now restore that terminal when the client exits or is suspended.

## Goal
When acm launches a managed client on a terminal, it restores that terminal after the client exits or is suspended.

## Acceptance Criteria
- Interactive `claude`, `codex`, `gemini`, and `grok` shims delegate to `acm client run` when stdin is a terminal and `acm` is on `PATH`.
- A client that clears echo still leaves echo on after it exits.
- Suspending the client restores the terminal before acm itself stops, and continuing acm resumes the client.
- Kitty keyboard flags are set back to the value observed at startup. The stack is not popped.
- A non-terminal launch does not query or rewrite the terminal.
- Shell aliases are not edited.
- Container tests pass.

## Key Decisions
- One launch path in acm covers all four clients. The shim delegates only when stdin is a terminal.
- Kitty keyboard state is restored with the saved flags. The stack is not popped.
- Shell startup files are left unchanged.

## Changes
- Added terminal save and restore around foreground client processes.
- Pointed interactive shims at `acm client run`.
- Propagated the client exit code from `acm client run`.

## Notes
- Verified with `docker build -f Dockerfile.test -t acm-switch-test .` and `docker run --rm --network=none --entrypoint go acm-switch-test test -count=1 -timeout 120s ./...`.
- Removing an external shell wrapper waits for a later migration.
