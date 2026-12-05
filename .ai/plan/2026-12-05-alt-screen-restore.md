# Leave the alternate screen only when it is active
Date: 2026-12-05
Status: done

## Summary
Managed-client exit now asks whether the alternate screen is active and leaves it only when the terminal says it is.

## Goal
`codex --version` and other one-line commands keep their output. A client that dies inside the alternate screen still returns the terminal to the main screen.

## Acceptance Criteria
- A terminal that reports mode 1049 off does not receive `CSI ? 1049 l` after the client exits.
- A one-line client keeps that line in the recorded output.
- A terminal that reports mode 1049 on still receives `CSI ? 1049 l`.
- Cursor and mouse sequences are still sent. The Kitty keyboard stack is not popped.
- Container tests pass.

## Key Decisions
- The alternate-screen exit sequence restores the previous screen buffer, so it is not idempotent.
- The terminal is asked with DECRQM (`CSI ? 1049 $ p`). No answer means the mode is left unchanged.

## Changes
- Split the alternate-screen exit from the cursor and mouse reset.
- Query mode 1049 before leaving it.

## Notes
- Terminals that answer DECRQM report the mode. A terminal that does not answer is not forced off the alternate screen.
