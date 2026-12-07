# Switch add and remove
Date: 2026-12-04
Status: done

## Summary
An existing client can add and remove one named config. `go test ./...` passes inside the Docker container.

## Goal
Save and delete saved copies through `acm switch`, without a second switch command.

## Acceptance Criteria
- `acm switch add <client> <name>` stores the current live files as `~/.acm/configs/<client>/<name>/` and does not change the live files.
- `--from <dir>` reads from the given directory. `--description` writes the description.
- An existing config is not overwritten. A missing file or invalid Claude JSON does not create a saved copy.
- `acm switch rm <client> <name>` deletes only the saved copy, not the live files or old profile files.
- After a config is added, switch and status can see it. Claude's mismatch notice counts the actual number.
- Verification runs only inside the Docker container.

## Key Decisions
- Add and remove are subcommands of `acm switch`, not a new switch mechanism.
- `status`, `import`, `add`, and `rm` cannot be config names.

## Changes
- Added `acm switch add` and `acm switch rm`.
- Claude status mismatch text is now "does not fully match any of the N imported configs".
- README documents both commands.

## Notes
- Verification command: `docker build -f Dockerfile.test -t acm-switch-test .` then `docker run --rm --network=none acm-switch-test`. Exit code 0.
- `go test`, `go run`, and `acm switch` were not run on the host.
- Install, proactive update, Gemini, and Grok are still not done.
