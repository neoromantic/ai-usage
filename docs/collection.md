# What a collection reads

The scheduler runs `ai-usage collect` every 15 minutes. Each run looks for the tools' folders and reads the last 90 days. The local [JSON report](json-schema.md#providers) includes the model names found in those logs when available. This list describes the files read on this machine. A name alone says nothing about which account paid for a request or what it cost. The list stays off the relay.

## Codex

- The collector reads plain and [Zstandard-compressed rollouts](https://github.com/openai/codex/blob/rust-v0.177.3/codex-rs/rollout/src/compression.rs) under `sessions` and `archived_sessions`. If both forms exist, the plain copy wins.
- The last request in a `token_count` event counts once. The total supplies the difference when the last request is absent. Cache reads are part of input and reasoning is part of output. A `token_usage_record` with no matching count contributes once per response, including during compaction. Turn context and response records name models.
- Each run matches replayed requests across forks and copies, including a parent older than the window if needed. Matching takes place before the collector assigns tokens to logins. Mirrored sessions can use the thread table's creator account and quota reset times to distinguish logins.
- The [app server](https://developers.openai.com/codex/app-server/) supplies the login and rate limits. The same pass over rollouts also keeps the latest dated limits for each bucket. A logged limit keeps its original date. The collector never gives an old reading to a login that replaced another.

## Claude Code

The collector counts each assistant message once across streaming updates and copies. It also reads the session totals by model in `cost-state` and uses them to recover usage missing from the transcript. Input, output, cache creation and cache reads are separate [counters](https://code.claude.com/docs/en/statusline). A refusal can identify a full window until its reset.

The collector checks the account before using Claude Code's own cached percentages, reset times and model limits. It discards a cache belonging to another account. [Other data folders](../README.md#other-data-folders) explains when it asks Claude Code to refresh them and how desktop sessions work.

## Grok

The collector reads each [recorded turn](https://github.com/xai-org/grok-build/blob/main/crates/codegen/xai-grok-shell/src/session/usage_file.rs) in a session's `usage.json` once. It skips the parent's turns copied before a fork began. It uses `turn_completed` entries in `updates.jsonl` when the ledger has no turns. The session total and per-model breakdown overlap those turns. Adding either would double count. The collector separates cached input and counts reasoning only within output. Grok can flag an incomplete count, which makes the collection partial.

Grok's unified logs identify the user and record dated credit readings. With an identified user and a CLI that advertises plan usage, the collector asks `grok usage --json` for the [plan limit](https://grok.com/help/models-and-usage/usage-limits) and reset. On macOS and Linux it looks for a running leader's socket first. If that reading fails, a matching log reading keeps its original age.

## Antigravity

The collector looks under `~/.gemini` for `antigravity-cli`, `antigravity-acp` and `antigravity`. Gemini CLI alone does not count. An extra home added with `ai-usage home add antigravity` is another directory containing these product folders.

- For a conversation database it reads generation and step metadata and the project directory. Each response counts once. Output includes thinking. If the combined count is absent, the collector adds visible output and thinking. A conversation without usable database counts can supply completed planner steps from `transcript_full.jsonl` instead. Encrypted histories are skipped.
- The default CLI home can supply [model group quotas](https://antigravity.google/docs/cli/commands/usage/) through `agy usage --json`. A remaining fraction gives the percentage left. Disabled buckets and buckets that report only a balance provide no percentage. A missing reset stays unknown.
- This command does not identify the login. The report shows `unknown`, keeps each machine's reading separate and leaves the plan and price unset. Each kind of token has weight 1 because the groups span models with different prices.

## Reusing work

The local `cache/` holds file identities, positions, hashes and parsed usage metadata. It stores the identifiers and counters needed to match copies, the project, model names, hourly usage and dated limits. It stores no conversation text, tool output, credentials or raw log records. Removing the cache costs a full read next time.

On macOS and Linux an unchanged file's identity, size, modification time and change time let the collector skip opening it. Before resuming a growing file the collector checks small samples at the start, middle and previous end. It reads a truncated or replaced file again, or one whose samples changed. Sampling cannot detect an arbitrary edit between samples followed by an append. A partial last line waits for the next run. A complete value without a final newline counts immediately and is checked again when the file grows. A live SQLite write-ahead log also requires a fresh read.

One collector at a time writes a machine's state. It replaces cache files atomically. If a cache is missing or unreadable, the source files still suffice. Each run checks the window, ownership and quota freshness again. A successful quota lookup can serve multiple homes for the same identified subscription within that run.
