# AGENTS.md

<!-- devkit:agents v1 -->
<!-- managed by devkit v1: edit in https://github.com/neoromantic/devkit/blob/main/agents/AGENTS.shared.md -->

## Shared rules (devkit)

These rules apply to people and coding agents in every repo that uses
[devkit](https://github.com/neoromantic/devkit). Project rules follow in `## Project` below.
Where they conflict, the project section wins.

### Data

- Use only made-up data in tests, fixtures, examples, docs and screenshots. No real people, chats,
  phone numbers, tokens, session files or local paths such as home directories.
- Never commit `.env` files with values, or credentials; `.env.example` and password-manager
  reference files are fine. Tests run offline by default; live API tests are opt-in and read
  their credentials from the environment.

### Commands

Use the project section's native commands for checks, offline tests and builds:

- Bun: `bun run <script>` (`check`, or `lint` and `typecheck`; `test`, `test:e2e`, `build`).
  `bun fmt` formats; `check` fails on unformatted code and on lint errors.
- Python: the documented `uv run` / `uvx` commands, such as pytest, unittest and ruff.
- Go: the documented `go` commands from `go.mod`. Do not add Bun wrappers for Python or Go.
- Use Bun, uv or Go modules for installs. Use npm only for `npm publish` and `npm view`.

### Code

- Make the smallest change that works, then make it smaller. No drive-by refactors.
- Validate input at the boundaries (CLI arguments, HTTP, files, environment) and trust it
  inside: no fallbacks or checks for states that can't happen, no compatibility code for
  callers that don't exist. Published interfaces change only as the release procedure allows.
- No helpers or abstractions for logic with a single caller. More in the
  [code patterns standard](https://github.com/neoromantic/devkit/blob/main/docs/standards/code-patterns.md).
- Where a `package.json` has a `mirrors` script, run `bun run mirrors` after committing a
  TypeScript change: import each repeat it prints from its `source`, or keep the copy and say why
  in the pull request ([Coherence](https://github.com/neoromantic/devkit/blob/main/docs/standards/coherence.md)).

### Definition of done

- The change works end to end and the project's applicable checks and tests pass locally.
  Verify with targeted checks and builds for what changed; wait for a full CI run only when the
  task needs its result. Required checks still gate the merge.
- README, docs and affected demos change with the behaviour they describe; follow the
  [product content standard](https://github.com/neoromantic/devkit/blob/main/docs/standards/product-content.md).
- No new warnings, no commented-out code, no stray debug output.
- JS and TS follow the [lint and format standard](https://github.com/neoromantic/devkit/blob/main/docs/standards/lint-format.md):
  no prose comments (rationale goes in the PR), tests beside their code, no mocks of the code
  under test, no fixed sleeps or retries. Fix the code; exceptions go in `bunfig.toml`.
- A test names the behaviour it protects and fails on a believable bug. Strengthen the test that
  owns a contract instead of adding another; delete tests that repeat one or restate the code.
  Tests run in parallel workers, each with its own temp dir, port, database and environment
  ([testing standard](https://github.com/neoromantic/devkit/blob/main/docs/standards/testing.md)).
- A pull request's CI runs one runtime version and only the jobs its diff can affect; other
  versions and platforms run after merge, on a schedule or on request
  ([CI speed standard](https://github.com/neoromantic/devkit/blob/main/docs/standards/ci-speed.md)).

### Commits and releases

- Conventional Commits: `feat:`, `fix:`, `docs:`, `chore:`, `refactor:`, `test:`, `ci:`.
  A breaking change adds `!` (`feat!:`) and a `BREAKING CHANGE:` footer. In a monorepo the
  scope names the workspace (`feat(web):`). With squash merges the pull request title is the
  commit title and follows the same format.
- One logical change per commit. Never rewrite published history or force-push `main`.
- Follow the project's documented release procedure, including any owner-only steps. It defines
  versioning, tags, changelog and delivery (release, skill revision or production deployment).

### Files

- Don't add planning or progress files (`progress.md`, `docs/plans/`). Plans live in issues.
  `ROADMAP.md`, if present, is a short "Known gaps" list that links issues.
- Don't add agent hooks that rewrite tracked files.
- `AGENTS.md` is the canonical instruction file. `CLAUDE.md` contains only `@AGENTS.md`.
- Files marked "managed by devkit" (this block, `SECURITY.md`, `CONTRIBUTING.md`, the PR
  template, `.gitleaks.toml`, `.github/zizmor.yml`, `renovate.json`, `lefthook.yml`, the
  CI stub, the `devkit:lint` block in `bunfig.toml` and the usage telemetry
  clients) are synced from devkit. Change them there, not here.

<!-- /devkit:agents -->

## Project

How to work in this repository. [README.md](README.md) says what ai-usage does and how people use it.

### What is here

ai-usage is a Go command-line tool: a collector that the system scheduler runs every 15 minutes, the report it prints, and a relay through which a team's machines see each other. `macos/` holds a menu bar app in Swift that shows the Go report.

| Path | What it holds |
| --- | --- |
| `cmd/ai-usage/` | the command: its subcommands, help, scheduling, and updates |
| `internal/collect/` | one run: read the logs, ask each tool, store the sample, publish to the relay |
| `internal/logs/`, `internal/probe/` | token counts from the files the tools write; the account and quota, asked of the tools |
| `internal/meter/` | tokens by kind and by hour, and weighted tokens |
| `internal/state/`, `internal/snapshot/`, `internal/team/` | the collector's own folder; the document a device publishes; the team key |
| `internal/view/` | the report: the JSON and the printed page, with golden files in `testdata/` |
| `internal/tui/` | the interactive report |
| `internal/schedule/`, `internal/selfupdate/`, `internal/fsutil/` | the system scheduler, self-update, and shared file helpers |
| `relay/`, `api/` | the relay and its client; the relay as a Vercel function |
| `bb/` | the BB plugin, `@goodit/bb-plugin-ai-usage`, in TypeScript with Bun: `host.ts` runs ai-usage and its installer on a BB machine, `server.ts` keeps each machine's report and runs the long operations as jobs, `app.tsx` and `components/` draw the page, Settings, and the sidebar footer, `src/` holds what they share, `test/` its tests |
| `macos/` | the menu bar app, a Swift package: `AIUsageBar`, the app; `AIUsageKit`, what it reads from the report and the words it shows; `AIUsageChecks`, its checks; `build.sh` builds the bundle |
| `scripts/demo/` | the made-up reports and every picture in `docs/demo/` |
| `scripts/prices/` | the weekly check of `internal/cost/prices.json` against the providers' pages, run by `.github/workflows/prices.yml` |
| `scripts/verify.sh`, `.agents/skills/verify-ai-usage/` | the checks a change needs, and the skill that says how to prove a change, with a map of the features |
| `tools/coherence/` | the pinned [Coherence](https://github.com/neoromantic/devkit/blob/main/docs/standards/coherence.md) mirror reading that `bun run mirrors` in `bb/` runs before a pull request: it lists the values and lists a branch wrote again in the plugin and `scripts/demo/` |
| `docs/` | the JSON reference, the relay and its protocol, containers, releasing, the release notes in `docs/releases/`, and the demo in `docs/demo/` |
| `install.sh`, `install.ps1`, `.github/` | the installers; CI, the release workflow, and their scripts, among them `.github/scripts/formula.sh`, the Homebrew formula, and `tap.sh`, which puts it in the tap `neoromantic/homebrew-tap` after each release |

### The repository is public

No real data goes anywhere in it: not in code, tests, golden files, docs, pictures, release notes, or commit messages. That means no real emails, names of people, hosts, devices, or bots, no account IDs, and no names or paths of private companies or repositories. Use made-up ones, such as ann@acme.dev, mira-mbp, or srv1. The demo data is made up in `scripts/demo/main.go`, which writes `docs/demo/`; take reports and pictures from there, never from a real machine.

The made-up demo reports, golden files and tests hold made-up home folders, so `.privacy-scan-ignore` exempts those files from the devkit privacy scan's home-path rule, and `.gitleaksignore` lists the made-up device IDs that gitleaks takes for keys. Add to them only for made-up data.

Before every push, read the diff and the commit messages for real data. Push only your own branch. Never push an old ref or a tag, and never use `git push --tags`: a pushed tag publishes a release.

### The menu bar app shows the Go report

The app runs `ai-usage report --json` and shows what it says. It never works out a report, a forecast, an alert, or a total of its own. When it needs something the report does not have, add the field to the Go JSON: describe it in [docs/json-schema.md](docs/json-schema.md), test it in Go, and check the app's use of it in `AIUsageChecks`.

### The BB plugin shows the Go report too

`bb/` draws the report the same way: `src/report.ts` types the fields it shows of schema 4, and reads a field an earlier release leaves out as the app does, `src/format.ts` prints numbers and times as the app's `Format.swift` and `Glance.swift` do, and `src/message.ts` reads what went wrong as its `CLI.swift` does. Its rules:

- The host entry, on each BB machine, runs only ai-usage and its installer, with every argv checked against `src/args.ts`; `team key` is the one command whose output is the key.
- Every run gets `src/env.ts`'s environment, without BB's own folders on PATH: a launch agent or crontab line keeps the PATH of the run that registered it, so those folders would outlive BB in the schedule.
- `src/spawn.ts` reads both pipes while a child runs, since a report is larger than a pipe holds.
- The server keeps each machine's last report in memory and never logs the team key or what a report says. It runs the long operations as jobs, one per machine at a time, since each writes that machine's ai-usage state.
- It installs ai-usage on the primary machine when the plugin starts, once per machine, and records a machine that already has it too, so removing ai-usage there later does not bring it back.
- It asks for the team key only of a machine that has collected: `team key` on one that never did makes a new team. Before v0.11.0, `status --json` did the same, so the host asks an older binary only for its version.

### Checks before a push

`scripts/verify.sh` runs the checks the branch's changes need and keeps what they showed in `.verify/latest/`; `scripts/verify.sh --push` runs them at the depth CI does. Run that before a branch's first push. After a rebase, run `scripts/verify.sh` only when you resolved a conflict, for what the resolution touched; CI runs the rest. The skill [verify-ai-usage](.agents/skills/verify-ai-usage/SKILL.md) says what each step proves, how to read its evidence, and how to drive the report, a team, and the app by hand without touching this machine's own ai-usage.

CI runs no macOS job: it tests and installs on Linux, builds for every release OS, and installs on Windows only in a run by hand, as [docs/releasing.md](docs/releasing.md) says before a release. A Mac is the macOS gate. A change that touches how ai-usage behaves on macOS needs `scripts/verify.sh --push` on a Mac before its push: `macos/`, the launchd and scheduling code (`internal/schedule`, `cmd/ai-usage/schedule.go`), self-update and the app's install (`internal/selfupdate`, `cmd/ai-usage/app.go`, `cmd/ai-usage/update.go`), darwin-only Go files, the installer's macOS path in `install.sh`, the Homebrew formula and how the binary knows brew installed it (`.github/scripts/formula.sh`, `internal/fsutil`), the report's JSON that the app reads (`internal/view`, `internal/snapshot`), and `docs/demo/*.json`. On a Mac, `--push` runs `go test` on darwin, the app's checks and its release build, the installer smoke test, and the Homebrew smoke test, which CI ran on macOS before. The install and brew steps stop when Homebrew has installed ai-usage on that Mac; run `brew uninstall ai-usage` first, and install it again after. Say in the pull request that `--push` passed on a Mac.

CI, `.github/workflows/ci.yml`, runs these, on Linux, with the Go of `go.mod`'s `toolchain` line:

```sh
gofmt -l .              # prints nothing
go vet ./...
go test -race ./...
go mod tidy -diff
```

staticcheck and deadcode run at the versions CI pins, for each release OS:

```sh
go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
go install golang.org/x/tools/cmd/deadcode@v0.52.0
bin=$(go env GOPATH)/bin
for os in linux darwin windows; do
  GOOS=$os go vet ./...
  GOOS=$os "$bin/staticcheck" ./...
  GOOS=$os "$bin/deadcode" -test ./...   # prints nothing
done
```

After a change under `macos/`, to the report's JSON, or to `docs/demo/*.json`, which the app's checks read, `scripts/verify.sh` runs the app's checks and builds it, the same as:

```sh
(cd macos && xcrun swift run AIUsageChecks)
sh macos/build.sh v9.9.9-local /tmp/ai-usage-app.zip
```

After a change to a shell script, CI runs `sh -n` and `shellcheck -s sh` on it.

After a change in `bb/` or to `scripts/demo/*.ts`, run `bun fmt . ../scripts/demo/*.ts` and then `bun run check` in `bb/`. `bun fmt`, Bun's built-in formatter, formats that TypeScript and every other file of `bb/` it knows, at the 100 columns set in `bb/bunfig.toml`, and `bun lint`, its built-in linter, lints the TypeScript with devkit's shared rules, the landmines rules among them; the rules, and this repo's exceptions to them, are in `bb/bunfig.toml`. Knip runs last and fails on a file of `bb/` that no entry reaches, a package in `bb/package.json` that nothing uses, and a package imported but not declared there; its entries, in `bb/knip.json`, are the plugin's `server`, `app` and `host`, and it finds the scripts and tests by itself. `bun fmt` formats nothing outside `bb/` and `scripts/demo/*.ts`: the Go code keeps gofmt, and the docs keep their own layout.

After a change to a workflow, CI's hygiene job runs actionlint and zizmor on it; run `actionlint` and `uvx zizmor@1.31.1 --offline .` first. Pin each action to a full commit with its version in a comment, as in `actions/checkout@<sha> # v7.0.1`, and give a checkout `persist-credentials: false`.

`go test ./internal/view -update` rewrites the golden files. Do it only on purpose, and read the diff.

### Docs are part of every change

A change is done when its docs say so, in the same branch:

- `README.md`, for anything a person sees or runs
- `docs/*.md`: the JSON in `docs/json-schema.md`, the relay in `docs/relay.md` and `docs/relay-protocol.md`, containers, and releasing

When something visible changes, in the report, the interactive view, or the app, make its pictures again with the demo tooling, as [docs/demo/README.md](docs/demo/README.md) says, and look at them.

### Commits and releases

Each commit is one plain-English sentence that says what changed and why, as in `git log`, with the issue at the end when there is one, such as `(#20)`. Releases follow [docs/releasing.md](docs/releasing.md), with notes in `docs/releases/<tag>.md` for the people who install them.

Each wait for CI on the way to a release costs about three minutes on a pull request that changes Go code, and the run on `main` can take longer, so keep them few. Merge each branch whose `ci` is green as soon as GitHub can merge it; the ruleset does not ask for a branch brought up to date. Rebase only a branch with a conflict, one at a time. Branches that change the same report code (`internal/view`, `internal/tui`, `macos/`) start from the branch they build on, or merge in that order. The release notes and redrawn pictures go into the last branch, or into a branch opened while the others' CI runs, never into a pull request after the merges.

### Website

[au.sergeybaus.com](https://au.sergeybaus.com) repeats the README's promise and features, the exact install commands, pictures from `docs/demo/`, and the list of releases. The maintainer updates it after each release. When a change alters any of these, say so in the release notes, so the site can be brought up to date.
