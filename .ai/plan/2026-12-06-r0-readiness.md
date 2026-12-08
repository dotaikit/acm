# Round 0 readiness audit
Date: 2026-12-06
Status: done

## Goal

Build round 0 of the acm maturity scorecard from the product skill. Audit only commands and tests that already run. Write `docs/readiness.md` and the evidence. Do not implement the Web UI, do not change behavior, and do not commit.

## Acceptance Criteria

- `docs/readiness.md` exists, dated on this round's actual audit day, and records the environment and the `dev` state at that time, including uncommitted workspace changes.
- All seven dimensions have a current level, a suggested target, dated evidence, and open gaps. The dimensions are features, quality, reliability, security, ux, performance, and operations. Levels use only the L1–L5 definitions. A check with no evidence is written as not measured. Do not estimate a number.
- Levels reflect only verified behavior. The Web UI does not exist yet, so features and ux cannot rise above L1 because a plan mentions `acm ui`.
- Evidence is in `.ai/tmp/evidence-r0-readiness.md`. It has commands, results, and file paths. It has no secrets, tokens, endpoint addresses, or config bodies.
- Tests run only in the existing `acm-switch-test` image, with `docker run --rm --network=none`. Do not run `go test`, `go run`, or `acm switch` on the host. Do not mount or copy the host's `~/.codex`, `~/.claude`, `~/.gemini`, `~/.grok`, or `~/.acm`.
- Uncommitted changes already in the workspace stay as they are. This round does not revert, format, or commit.
- The suggested target defaults to L4 for every dimension, marked as waiting for confirmation. Round 1 does not start before that confirmation.

## Notes

The product skill's process applies to acm. Its proxy, subscription, and port guidance does not apply to acm.

acm's core path is: install acm, install Codex, Claude, Gemini, and Grok into `~/.acm/clients`, import or create an account, merge only account fields on switch, view and edit saved accounts, announce a new version and block client self-update, upgrade with `acm upgrade` on an explicit channel, and have the interactive shim hand the terminal back after exit and suspend.

Web boundaries already confirmed, recorded this round and not implemented:

- The command is `acm ui`. It listens only on `127.0.0.1`, and the service disappears when the command exits.
- There is no background resident process, and shell startup files are not changed.
- Pages only do what existing commands already do: status, switch, import, and create. Secrets are entered only at create time, are not echoed, and do not enter the address bar.
- Permissions, hooks, and sandbox are not edited. Upgrade only prompts, and installs only after confirmation.

The host already had acm installed. A Claude wrapper name had been removed from the active shell config. A rollback script existed. The audit does not read or print the config contents there.

## Summary

The scorecard and the evidence are written. Six dimensions are L1, performance is not measured, and the product as a whole is not rated. 189 tests pass in the container. The Web UI was not implemented. Nothing was committed.

## Key Decisions

- Accepted: the target for all seven dimensions is L4. Confirmed on 2026-12-06.
- Accepted: levels reflect only verified behavior. The Web plan does not raise features or ux.
- Recorded: when the live Claude identity matches `relay`, `acm list` still labels it `claude`. This is a quality gap, left for the next round.
