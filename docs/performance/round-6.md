# Round 6 performance evidence

Measured on a development machine on 2026-12-06 15:38:32–15:40:32 (+08:00), after the second review's fixes. Tests and timings used the same image `sha256:082024d73bca9f3cf1998abca428604f3c81baef1ef23c51d65707b22ce3ab8f`, created at `2026-12-06T15:35:53.552579341+08:00`. The test image's base image is `golang:1.22-bookworm@sha256:3d699e4d15d0f8f13c9195c0632a16702b8cbdece2955af1c23b37ae5d55a253`.

The workspace, the build context, and `cmd/`, `internal/`, and `go.mod` inside the image were compared file by file with SHA-256. 92 files, and the three lists match. The list SHA-256 is `dd6c51c3e61ec238bc124bb6ccec5183abcf910ec781f4d72a4cc455356a3387`. The workspace and the build context both have `Dockerfile.test` SHA-256 `0d7e9aad486da307163b81c042bd6511e60fb08234389799c233db1bfdf38bc1`.

The [scorecard](../readiness.md#performance) records targets, environment, and results. The SHA-256 of [raw samples and per-item verdicts](round-6-samples.tsv) is `99d0c9c8d5b48dc75cab4cc548ec16f63afca51cd5cdb97510853ee2afb48cc9`. All 93 timing gates passed, and both cases that actively change the terminal mode passed. An independent recount checked the samples, the statistics, the 2,400 PTY pair differences, and every verdict.

## Retest commands

The build command is on the scorecard. Docker CLI `HOME` and `DOCKER_CONFIG` are under `/tmp`. `perf_image` below comes from the same `docker image inspect`. The container has no host mount, uses `--network=none`, and the local stand-in service is reached through the container loopback interface.

```sh
docker run --rm --init --network=none -e HOME=/tmp/acm-home \
  -e DOCKER_CONFIG=/tmp/acm-docker-config --entrypoint bash "$perf_image" -c '
  set -e
  mkdir -p "$HOME" "$DOCKER_CONFIG"
  export GOTOOLCHAIN=local GOPROXY=off
  go build -o /tmp/acm-performance ./internal/performance
  /tmp/acm-performance
  for mode in --probe-delay --probe-pipe; do
    rc=0
    /tmp/acm-performance "$mode" || rc=$?
    test "$rc" -eq 1
  done'
docker run --rm --init --network=none -e HOME=/tmp/acm-home \
  -e DOCKER_CONFIG=/tmp/acm-docker-config --entrypoint bash "$perf_image" -c '
  set -e
  mkdir -p "$HOME" "$DOCKER_CONFIG"
  export GOTOOLCHAIN=local GOPROXY=off
  go test ./...
  go test -race ./...
  go test -v ./internal/cli -run "TestUpgrade(DownloadBounds|ReportsSlowDownloadInTerminalAndInstalls|QueryExitWithBlockedStderr)$"
  GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build ./...
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...'
```

## Sample format

- `raw_ns` has one line per case name and the nanosecond values kept in sample order.
- `pair_ns` has, in order, the case name, the pair number, direct-launch entry, stand-in-launch entry, direct-launch handback, and stand-in-launch handback. Times are nanoseconds. Handback starts at the stand-in exit mark. Lines whose name contains `shims` measured the removed `~/.acm/shims` path. The current timer measures only `~/.acm/bin`.
- `summary_ms` has the sample count, minimum, median, nearest-rank p95 and p99, maximum, gates, and verdict. Times are milliseconds. A gate of 0 means that column has no separate gate.
- `assertion` records the check, at that time, that Codex and Claude actively changed the terminal mode after a profile was selected. The current timer no longer runs that check. The two injected failure probes outside the measurement phase both exited 1 as expected.

## Container environment

```text
x86_64 Linux
CPU(s):                                  8
Model name:                              x86_64
Thread(s) per core:                      1
Core(s) per socket:                      8
Socket(s):                               1
max 100000
0-7
go version go1.22.12 linux/amd64
acm
/src
```

## Probe and test output

```text
=== failure probes ===
summary_ms	case	n	min	median	p95	p99	max	median_target	p95_target	fixture_p95_target	verdict
raw_ns	injected delay	158271071
summary_ms	injected delay	1	158.271	158.271	158.271	158.271	158.271	0.000	25.000	0.000	fail
--probe-delay exit 1
summary_ms	case	n	min	median	p95	p99	max	median_target	p95_target	fixture_p95_target	verdict
timeout_ms	inherited pipe	250.798	fail
--probe-pipe exit 1
=== go test ./... ===
?   	acm/cmd/acm	[no test files]
?   	acm/internal/performance	[no test files]
ok  	acm/internal/cli	30.217s
ok  	acm/internal/core	1.113s
=== go test -race ./... ===
?   	acm/cmd/acm	[no test files]
?   	acm/internal/performance	[no test files]
ok  	acm/internal/cli	31.288s
ok  	acm/internal/core	8.348s
=== regular test fixture timings ===
=== RUN   TestUpgradeDownloadBounds
=== PAUSE TestUpgradeDownloadBounds
=== RUN   TestUpgradeReportsSlowDownloadInTerminalAndInstalls
=== PAUSE TestUpgradeReportsSlowDownloadInTerminalAndInstalls
=== RUN   TestUpgradeQueryExitWithBlockedStderr
=== PAUSE TestUpgradeQueryExitWithBlockedStderr
=== CONT  TestUpgradeDownloadBounds
=== RUN   TestUpgradeDownloadBounds/trickle
=== PAUSE TestUpgradeDownloadBounds/trickle
=== RUN   TestUpgradeDownloadBounds/checksum_oversize
=== PAUSE TestUpgradeDownloadBounds/checksum_oversize
=== RUN   TestUpgradeDownloadBounds/archive_oversize
=== PAUSE TestUpgradeDownloadBounds/archive_oversize
=== RUN   TestUpgradeDownloadBounds/binary_oversize
=== PAUSE TestUpgradeDownloadBounds/binary_oversize
=== CONT  TestUpgradeDownloadBounds/trickle
=== CONT  TestUpgradeQueryExitWithBlockedStderr
=== RUN   TestUpgradeQueryExitWithBlockedStderr/blocked=false
=== PAUSE TestUpgradeQueryExitWithBlockedStderr/blocked=false
=== RUN   TestUpgradeQueryExitWithBlockedStderr/blocked=true
=== PAUSE TestUpgradeQueryExitWithBlockedStderr/blocked=true
=== CONT  TestUpgradeQueryExitWithBlockedStderr/blocked=false
=== CONT  TestUpgradeDownloadBounds/checksum_oversize
=== CONT  TestUpgradeDownloadBounds/binary_oversize
=== CONT  TestUpgradeDownloadBounds/archive_oversize
=== CONT  TestUpgradeQueryExitWithBlockedStderr/blocked=true
=== CONT  TestUpgradeReportsSlowDownloadInTerminalAndInstalls
=== NAME  TestUpgradeDownloadBounds/checksum_oversize
    upgrade_linux_test.go:125: exited in 946.193µs and the previous executable remained runnable
=== NAME  TestUpgradeDownloadBounds/binary_oversize
    upgrade_linux_test.go:125: exited in 4.278253ms and the previous executable remained runnable
=== NAME  TestUpgradeDownloadBounds/archive_oversize
    upgrade_linux_test.go:125: exited in 303.884315ms and the previous executable remained runnable
=== NAME  TestUpgradeReportsSlowDownloadInTerminalAndInstalls
    upgrade_linux_test.go:174: reported the checksum at 1.005335152s and the archive at 2.606178808s, installed in 3.207546396s
--- PASS: TestUpgradeReportsSlowDownloadInTerminalAndInstalls (3.23s)
=== NAME  TestUpgradeQueryExitWithBlockedStderr/blocked=false
    upgrade_linux_test.go:239: queried later page and exited in 10.01044702s
=== NAME  TestUpgradeQueryExitWithBlockedStderr/blocked=true
    upgrade_linux_test.go:239: queried later page and exited in 10.111178765s
--- PASS: TestUpgradeQueryExitWithBlockedStderr (0.00s)
    --- PASS: TestUpgradeQueryExitWithBlockedStderr/blocked=false (10.01s)
    --- PASS: TestUpgradeQueryExitWithBlockedStderr/blocked=true (10.11s)
=== NAME  TestUpgradeDownloadBounds/trickle
    upgrade_linux_test.go:125: exited in 30.032614961s and the previous executable remained runnable
--- PASS: TestUpgradeDownloadBounds (0.00s)
    --- PASS: TestUpgradeDownloadBounds/checksum_oversize (0.03s)
    --- PASS: TestUpgradeDownloadBounds/binary_oversize (0.11s)
    --- PASS: TestUpgradeDownloadBounds/archive_oversize (0.30s)
    --- PASS: TestUpgradeDownloadBounds/trickle (30.04s)
PASS
ok  	acm/internal/cli	30.040s
=== cross builds ===
darwin/amd64 and windows/amd64 builds passed
```
