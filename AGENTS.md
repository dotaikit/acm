# acm · Agent Spec

> Read `~/dotai/AGENTS.md` (global workflow) first, then this file (project constraints), then the role file specified in the prompt.

## Project Overview

acm (Agent Config Manager) is a Go CLI that installs agent clients (Codex, Claude Code, Gemini, Grok) and switches saved accounts by overlaying them on each client's config directory.

## Rules

- All user-facing output, docs, code comments, and commit messages are in English.
- Never put personal data in the repository: real account names, relay or provider names, endpoints, hostnames, hardware details, usernames, or keys. Tests and docs use neutral placeholders such as `work`, `relay`, and `relay.example`.
- Tests must not run real clients or touch the real `~/.acm` or client directories.

## Git Workflow

### Branching

- `main` — stable branch; accepts squash merges only.
- `dev` — development branch, cut from `main` and deleted after the merge.
- `archive/<version>` — archived development history, kept for debugging.
- `archive/fix-<slug>` — archived fix branches, also under `archive/`.

### Releases

- During development, test builds ship as pre-releases: tag a `dev` commit `vX.Y.Z-pre.N` and push the tag. The workflow publishes a GitHub pre-release that is never marked latest.
- The formal release is `vX.Y.Z`, tagged on `main` after the squash merge. The workflow refuses a formal tag that is not contained in `main`.
- Tags and pushes are the user's steps. The Orchestrator never pushes.

### Commits

- Commit each task's plan file (status: done) in the **same commit** as its code.
- Do not batch plan updates for later.

### Squash Merge

Run the steps in order; finish each before starting the next:

1. **Confirm all work on `dev` is done** — code, tests, and plan files are committed, and every plan has status: done.
2. **`dotai snapshot`** — absorb all completed plans into `snapshot.md` and delete the plan files.
3. **Check `dev` is clean** — no plan files left, and the snapshot is correct.
4. **Commit the snapshot** — `chore: snapshot — absorb all completed plans`.
5. **Archive the branch** — `git branch archive/<version> dev`.
6. **Squash merge** — `git checkout main && git merge --squash dev && git commit`.
7. **Delete `dev`** — `git branch -D dev`.
8. **User pushes** — the Orchestrator does not push.

### Notes

- Do not amend after the squash merge; finish everything before the merge.
- Start new development on a fresh `dev` branch cut from `main`.
- Make every change on a branch, never directly on `main`.

## Toolchain

- Go; build and test with `go build ./...`, `go test ./...`, and `go vet ./...`.
- Run tests in Docker with networking off: `docker build -f Dockerfile.test -t acm-switch-test .` then `docker run --rm --network=none acm-switch-test`.
