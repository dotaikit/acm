# Round 6 performance
Date: 2026-12-06
Status: done

## Goal

Performance is the only dimension that has not been measured, so the product as a whole cannot be rated. This round writes performance targets, builds a repeatable timing method, measures the core paths and the main failure paths in a fixed environment, and records performance at the level the evidence supports. Measure only; do not optimize. An item over target is written as a gap, unless the cause is obvious and the change is small.

## Acceptance Criteria

- The repository has a repeatable timing method (a script or a Go test or benchmark), run in the image built from `Dockerfile.test` with `docker run --rm --network=none`. It builds the acm binary, puts stand-in clients and test accounts in a temporary `HOME`, does not use the network, and does not read any host client config or `~/.acm`.
- Measurements, at least 20 runs each, recording min / median / p95 / max: `acm version`; `acm list`; `acm switch <client> show`; `acm switch diff`; switch to another account (no conflict); a switch that hits a conflict and writes nothing; non-interactive account create; extra cost of starting a stand-in client through the shim and exiting (compared with running the stand-in directly); `acm upgrade --check` against a local stand-in server inside the container; create failing when the client is not installed; upgrade failing on a checksum mismatch. Cover at least Codex and Claude among the four clients, and Gemini and Grok as well when that is cheap.
- The performance section of `docs/readiness.md` states the written targets (see Key Decisions), the environment (machine, image, Go version, CPU count, date), the numbers for each item, and whether each met its target, and assigns a level from the L1–L5 definitions. What was not measured is written as not measured. Numbers come only from this round, the same environment, and the same code. If the code changes during measurement, measure again.
- The performance L1–L4 checks are rewritten as checkable sentences, with target numbers.
- Evidence goes to `.ai/tmp/evidence-r6-performance.md`: commands, raw results, and environment. No secrets, tokens, endpoint addresses, or config bodies.
- `go test ./...` and `go test -race ./...` still pass in the container at the end of this round.
- Do not run `go test`, `acm switch`, or the timing script on the host. Do not change the host `~/.acm`, client configs, shell rc, or `~/.acm-rollback/`, and do not replace the installed acm binary. Do not change `.ai/plan/`. Do not commit.

## Review fixes

The five-person review triage is in `.ai/tmp/review-r6-performance-triage.md`. The P numbers below match that table. Do only the items marked fix.

- P1: on client launch, the update notice reads only the local cache and never waits on the network on the launch path. When the cache is missing or stale, start a non-blocking short-lived refresh (its own timeout, exits when done, not a resident process). The notice shows on the next launch. Concurrent launches of the same client do not refresh twice. Container tests cover a stand-in source that is slow, down, and recovered, and a cache that is missing, stale, and fresh.
- P2: the timer uses a PTY to measure the two entries resolved through `PATH`, `~/.acm/bin/<client>` and `~/.acm/shims/<client>`, covering cache missing, stale, and fresh. The direct-launch control uses the same arguments and environment. Client entry time and terminal handback time after exit are recorded separately.
- P3: shim targets become: hot-start extra cost median ≤ 10 ms and p95 ≤ 25 ms; first start with a stale cache median ≤ 20 ms and p95 ≤ 50 ms. At least 100 pairs per client per entry, and report p99.
- P4: the whole release query shares a 10 s deadline. If it is still unfinished after 1 s, print one line "checking" on stderr. After install is confirmed, reuse the confirmed version and do not query again. Download has its own no-progress timeout. Container tests and timings stall, separately, on a later page, the latest request, the checksum body, and the archive body. Record total time from the call and time to first output, and confirm the original binary is kept.
- P5 / P13: upgrade failure reports by stage: query, download, and checksum. State that the current version was kept and give the next command. Write only the status code and the category, not the raw URL. Tests assert stderr, the exit code, and the binary state.
- P6: the timer writes pass/fail for every item and exits non-zero if any item is over target. Child processes go in their own process group and, on timeout, are killed together with their descendants. Check by injecting a known delay and a descendant that holds a pipe, and confirm the timer fails on time.
- P7: add a representative HOME with 20 accounts per client and a stretch of switch backup history. Measure `list`, `diff`, and switch on that set too. After a successful switch, outside the timed interval, check the active account and the live fields. After create, check the saved config.
- After the changes, measure again. Replace the scorecard performance section and the evidence as a whole with that one new data set. `go test ./...` and `go test -race ./...` pass in the container.

## Key Decisions

- Written targets, measured in the container environment, using p95:
  - `acm version`, `acm list`, `show`, and `diff`: ≤ 100 ms.
  - One conflict-free switch, a conflict refusal, and a non-interactive create: ≤ 300 ms.
  - Extra cost of starting a client through the shim: median ≤ 20 ms, p95 ≤ 50 ms.
  - `acm upgrade --check` against a local server: ≤ 1 s. An unreachable source fails inside the stated timeout with a plain-language error.
  - Failure paths (client not installed, checksum mismatch): ≤ 300 ms and a plain-language error.
  Reason: these are local file operations and one process start. A person notices delay in a terminal at about 100 ms. The shim is on every client start, so it is the tightest target.
- Measure only in the container. A measurement on the installed binary is added later, as the L2 "author's machine" evidence, after that binary is updated.
- Five-person review handling is in `.ai/tmp/review-r6-performance-triage.md`. Fix P1–P7 and P13. Reject P8 (a switch only writes local files; "switched and usable" is one switch plus one launch, and both segments have targets). Reject the P2 claim that the wrong entry was measured: `~/.acm/bin` is the managed client's entry. Defer P9–P12 and P14–P17, and record them as gaps on the matching dimensions.
- The update notice at launch reads only the cache. A newly fetched version is shown on the next launch. No new resident process.
- The upgrade query has a 10 s overall deadline and prints a notice after 1 s.

## Review fixes, round 2

The second review triage is in `.ai/tmp/review-r6-performance-2-triage.md`. Do only Q1–Q7, which are marked fix.

- Q1: the checksum, the archive, and the unpacked binary each have a size cap, and the download as a whole has a total time limit. In an interactive terminal, a wait past 1 s shows which file is downloading. Container tests cover a steady trickle, an oversized response, and a slow download that still finishes. Assert exit time, the staged error, and that the original binary still runs.
- Q2: the timer adds a fixture regression gate of p95 ≤ 50 ms for switch, list, diff, show, and create. 300 ms stays the user-facing cap. Time for a real client to read the new account is an L2 gap.
- Q3: the foreground read of pin and notice has a size cap, reads only regular files, and treats anything else as a missing cache. The lock file does not follow symlinks and accepts only a regular file. The refresh process environment is a whitelist. A version string is cached and shown only after it is checked. A burst of stale launches does not fork a refresh process every time. The timer confirms the refresh process has exited before it finishes. Each item has a container test.
- Q4: writing "checking" does not hold the command open. When stderr is blocked, the command exits within 11 s. There is a test.
- Q5: the next step depends on the failure category. Say so when the query's total time limit is used up. CLI tests assert each category.
- Q6: Codex and Claude `~/.acm/shims` cases with a selected profile run inside a nested project directory, and the client checks the effective environment. Terminal handback checks the foreground process group and the terminal mode. 100 pairs each.
- Q7: raw samples and verdicts are written under `docs/performance/`, with no secrets. The `Dockerfile.test` base image is pinned to a digest. Download trickle and oversize, and refresh burst and cleanup, are ordinary Go tests.
- Measure again after the changes. The scorecard performance section, `docs/performance/`, and the evidence are replaced with that one new data set. `go test ./...` and `go test -race ./...` pass in the container. Q8 and Q9 are recorded as gaps.

- Round 2 handling is in `.ai/tmp/review-r6-performance-2-triage.md`. The rejection of P8 was overturned by all five reviewers and is accepted, changed into a regression gate (Q2). Q8 (plaintext resource URLs and redirects) joins the security round. Q9 joins the reliability round.
- The third review is the last round. There is no fourth fix round. R1–R11 are all deferred and written into the scorecard gaps. See `.ai/tmp/review-r6-performance-3-triage.md`. The next round should be reliability, starting with R1, R2, and R3.

## Summary

Performance has written targets, a repeatable offline timer, and raw samples in the repository. After three independent reviews and two rounds of fixes, all 93 timing gates passed. 2,400 PTY pairs were measured: launch extra cost p95 at most 12.8 ms with a fresh cache, 18.4 ms when stale, and terminal handback 11.5 ms. Local command p95 values are all within 25 ms. The upgrade query deadline is 10 s and the download deadline is 30 s, with size caps, and a notice after 1 s. `go test ./...`, `go test -race ./...`, and macOS and Windows cross builds pass in the container. Performance is recorded as L1, and the product as a whole has a level for the first time: L1. The installed acm binary was not replaced.

## Changes

- `internal/performance/`: the offline timer. PTY paired measurement of the `~/.acm/bin` and `~/.acm/shims` entries (including a selected profile), a representative HOME, regression gates, non-zero exit when over target, and process-group cleanup.
- The update notice at launch reads only the local cache. The refresh process is short-lived, has an environment whitelist and a lock, writes only after the version is checked, and backs off on failure. Foreground reads have a size cap.
- `acm upgrade`: the query shares a 10 s deadline and prints a notice after 1 s; after confirmation it reuses the version already queried; download has a total time limit, a no-progress timeout, and size caps; errors are reported by stage and do not print URLs.
- The `Dockerfile.test` base image is pinned to a digest. `docs/performance/` keeps round 6's raw samples and verdicts.
- `docs/readiness.md`: the performance section, the P/Q/R gaps, the next-round suggestion, and History.

## Notes

- Not yet measured: time from switch until a real client is usable, the installed version, an independent operator, and a real release source. Those wait on an update of the installed acm binary (L2).
- The three review triage files are in `.ai/tmp/review-r6-performance*-triage.md` and are gone after `dotai clean`. The gaps are already in the scorecard.
