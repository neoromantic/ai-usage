# JSON output, schema version 4

`ai-usage --json`, `ai-usage collect --json`, and `ai-usage report --json` print one report object. `ai-usage status --json` prints a smaller object, described at the end.

A field changes meaning only with a new `schema_version`. New fields can appear within a version, so ignore the ones you do not know. [Changes from version 3](#changes-from-version-3) lists what version 4 changed, and [Added within version 4](#added-within-version-4) what it added since.

Conventions:

- Times are RFC 3339 strings. A time that never happened is `null`.
- An optional string is `null` when there is nothing to say. An error field is `null` when there was no error.
- Lists are `[]` when empty, never `null`.
- Percentages run from 0 to 100, except a forecast, which can pass 100.
- `tokens` has the four counts the tools record over the last 90 days. `usage`, `days`, and `window_tokens` count input plus output tokens only, cache left out.
- `burn`, `burn_days`, and `window_burn` count weighted tokens: every kind of token, each weighed by what the provider's API charges for it against an input token. Claude weighs output 5, a cache read 0.1, and a cache write 1.25, or 2 when it is kept an hour; Codex weighs output 8 and a cache read 0.1; Grok weighs output 5 and a cache read 0.25. Antigravity gives each kind weight 1 because its model groups have different prices. A cache write counts as input where a provider does not price it apart. A Hermes call takes the weights of the provider its account is named after, and Claude's when it names none. Weighted tokens are a proxy for how much quota a session uses, not the provider's quota formula. The console shows them, as `M weighted tokens`. `fresh` counts input, cache writes, and output, unweighted.
- Periods. Team objects count UTC days, as devices send them: a `usage` or a team object's `burn` has four periods, each ending with the report's UTC day: `today`, `7d`, `30d`, and `90d`, the last that many UTC days up to and including it, and `days` are UTC days. While the team's `today_local` is `true`, a team object's `today` is instead the hours since local midnight, in the time zone of the machine that made the report, from the hours each device sends; `7d`, `30d`, and `90d` stay UTC days. This device's own accounts and projects count their `burn`, `fresh`, and `active_sessions` in local periods: `today` is the hours since local midnight, and `7d`, `30d`, and `90d` the last 168, 720, and 2160 hours, ending with the current hour; their `burn_days` are local days. So this device's own numbers can differ from its row in the team's, but for `today` while `today_local` is `true`.
- A `state` is one of `out`, `over`, `tight`, `ok`, `under`, and `unknown`; see [states](#states).

## Report

| Field | Type | Meaning |
| --- | --- | --- |
| `schema_version` | number | `4` |
| `generated_at` | time | when the report was made |
| `collector` | object | this collector's health; see [collector](#collector) |
| `attention` | list | what needs attention now, most urgent first; see [attention](#attention) |
| `providers` | list | one entry each for `claude`, `codex`, `grok`, `antigravity`, and `hermes`, in that order; see [providers](#providers) |
| `projects` | list | this device's projects over every account, most weighted tokens in the last 7 days first; see [projects](#projects) |
| `team` | object | every device in the team, this one included; see [team](#team) |
| `cost` | object | what the team's subscriptions cost a month, and who used it; see [cost](#cost). `null` in a report saved by a release before v0.10.0 |

### collector

| Field | Type | Meaning |
| --- | --- | --- |
| `version` | string | the collector version, such as `v1.2.3`, or `devel` for a build from source (`dev` before v0.4.0) |
| `device` | string | this device's id, `d-` and 24 hex digits, made on the first run |
| `device_label` | string | the name this device goes by in the team: one set with `ai-usage name set` or `AI_USAGE_NAME`, else the host name |
| `os_user` | string | the OS user name |
| `name` | string | what the team calls this device: its OS user at its label, as `ann@mira-mbp`; see [device names](#device-names) |
| `team` | string | the team fingerprint |
| `last_run_at` | time | when the last run happened |
| `last_success_at` | time | the last run that collected without an error |
| `last_error` | string | the last run's error, if it had one. A `state.json` that did not parse is reported here; the collector then starts again from an empty state and keeps the damaged file as `state.json.bad` |
| `last_error_at` | time | when that error happened |
| `relay.url` | string | the relay in use |
| `relay.last_push_at` | time | when this device's snapshot last reached the relay |
| `relay.last_pull_at` | time | when the team was last read from the relay |
| `relay.pending` | bool | the newest snapshot has not reached the relay yet, because the relay could not be reached or it holds a newer snapshot for this device id |
| `relay.last_error` | string | the last relay error |
| `schedule.registered` | bool | the system scheduler, or `ai-usage schedule run`, runs this binary |
| `schedule.foreground` | bool | the last scheduled run came from `ai-usage schedule run`, not the system scheduler |
| `schedule.error` | string | why it is not registered; while it is, what is wrong beside it, such as another copy of ai-usage to remove, as `another ai-usage at /home/ann/.local/bin/ai-usage also runs; remove it: rm /home/ann/.local/bin/ai-usage` |
| `update.checked_at` | time | the last release check |
| `update.latest` | string | the newest release that check saw |
| `update.staged` | string | a release already installed; the next run uses it |
| `update.error` | string | the last update error |
| `update.method` | string | how this copy updates: `self`, a copy the installer put in place, which replaces itself with each release, or `homebrew`, a copy Homebrew installed, which only `brew upgrade` replaces. Read a missing one as `self` |
| `update.command` | string | what a person runs to update a `homebrew` copy, `brew upgrade neoromantic/tap/ai-usage`; `null` for a `self` copy, and as root, whom Homebrew refuses |
| `health` | list | how the collection, the relay, and the update are doing, one entry each in that order, as the console's header shows them; see below |

A `health` entry:

| Field | Type | Meaning |
| --- | --- | --- |
| `item` | string | `collection`, `relay`, or `update` |
| `status` | string | the first status in the table below that applies to the item |
| `state` | string | how the item is: `ok`; `warn`, it needs a look; `error`, it fails; `off`, it is not in use or has not run; `info`, news. The console's header colors the item's dot by it: green, yellow, red, gray, and blue |
| `at` | time | for `collection`, `last_success_at`, or with `failed` `last_error_at`, and `null` with `never`; for `relay`, the older of `relay.last_push_at` and `relay.last_pull_at`, and `null` with `none`; for `update`, `update.checked_at` |
| `release` | string | with `staged`, `update.staged`; with `available`, `update.latest`; `null` with any other status |

| `item` | `status` | `state` | When |
| --- | --- | --- | --- |
| `collection` | `never` | `error` | `last_run_at` is `null`: this device has never collected |
| `collection` | `failed` | `error` | the last run failed: `last_error_at` is set, and `last_success_at` is older or `null` |
| `collection` | `unscheduled` | `warn` | `schedule.registered` is `false` |
| `collection` | `ok` | `ok` | otherwise |
| `relay` | `none` | `off` | `relay.url` is `null` |
| `relay` | `failing` | `error` | `relay.last_error` is set |
| `relay` | `pending` | `warn` | `relay.pending` is `true`, or `relay.last_push_at` is `null` |
| `relay` | `stale` | `warn` | the device has a team, and `relay.last_pull_at` is `null` or over an hour old, three of the reads scheduled runs make |
| `relay` | `ok` | `ok` | otherwise |
| `update` | `dev` | `off` | `version` is not a release such as `v1.2.3`, so the collector does not update itself |
| `update` | `staged` | `info` | `update.staged` is set |
| `update` | `failed` | `error` | `update.error` is set |
| `update` | `unchecked` | `off` | `update.checked_at` is `null` |
| `update` | `available` | `warn` | `update.latest` is newer than `version` |
| `update` | `ok` | `ok` | otherwise |

### attention

Each entry is one thing that needs attention, from the team's view of each subscription and device. The report lists them most urgent first, by `kind` in the order of this table, with an `over` entry whose window's forecast is `stopped` after the other `over` entries; within a kind, the earliest `at` first, which for an `over` without `at` is its `resets_at`, and for `idle` puts the longest idle first, the highest `percent` first for `tight`, `outside`, and `pool_rise`, the lowest forecast first for `under`, and by device for `error`. The fields that apply depend on the kind; the others are absent. Every entry has `subject` and `text`, the console's words for it. A reader should skip a kind it does not know.

| `kind` | When | Fields |
| --- | --- | --- |
| `out` | a window of a subscription is at 100% | `provider`, `account`, `name`, `window`; `at` is when it resets |
| `over` | a window of a subscription will run out by its reset, at its pace | `provider`, `account`, `name`, `window`; `at` is when it runs out, absent when it runs out at its reset, `resets_at` when it resets, `percent` its forecast. When the forecast is `stopped`, `at` has passed and `text` says the window would run out then |
| `tight` | a window of a subscription logged in on this device will end its reset in the `tight` state | `provider`, `account`, `name`, `window`; `resets_at` is when it resets, `percent` its forecast |
| `outside` | a subscription has `outside` set: a window filled while no team device spent on it | `provider`, `account`, `name`; `at` is when it began to rise, `percent` how many points it rose |
| `error` | a device's collector or one of its tools fails; on this device, also a run a bug stopped before it could report, its relay, or its update check; on an `old` device that is not silent, its update check. A quota that could not be read is not an error | `devices` names the device; `message` is the error, which starts with `relay` or `update` when it is theirs; `at` is when that error happened, when its collector says (v0.4.0 on) |
| `no_reading` | a subscription with weighted tokens in the last 7 days has `no_reading` set | `provider`, `account`, `name`; `message` is the reason, with what to do. For the `unknown` account, it is where its tool answered that nobody is logged in, and how to log in |
| `silent` | a device has not reported for a day, with or without an error in its last report, and no other device took its place | `devices` names the device; `at` is when it last reported; `message` is the error it last reported, if it had one |
| `duplicate` | a device has `replaced_by` set: it was reinstalled, and its old record stays on the relay | `devices` names the device; `device_id` is its id, for `ai-usage team forget-device`, which takes its first 8 hex digits too; `message` is the `name` of the device that replaced it; `at` is when it last reported |
| `old` | devices run an older release than the team's newest | `devices` lists every one of them; `message` is the newest release; `at` is the earliest `behind_since` among those that have reported for 7 hours since it and are not `silent`, absent when none has. Devices whose release has `limitations` have an entry of their own, first, with those in `limitations`: they need a reinstall. A `duplicate` device is not counted |
| `under` | past half of a subscription's main window, its forecast is under 50% | `provider`, `account`, `name`; `resets_at` is when it resets, `percent` its forecast |
| `pool_rise` | a subscription has `pool_rise` set: a window filled while next to no team tokens counted on it, and a team device sends that provider's sessions through BB's Account Pooler, which may have spent it | `provider`, `account`, `name`; `devices` names the pooled devices; `at` is when it began to rise, `percent` how many points it rose |
| `check` | nobody can say a subscription is still paid: its cost's `state` is `unconfirmed` | `provider`, `account`, `name`; `at` is when its paid plan was last confirmed, its cost's `plan_confirmed_at`, else its `first_seen`. `text` says since when no device has it, when that is 14 days or more, and the commands that answer |
| `idle` | no team device has used a subscription with a reading for 7 days, by its `last_active_at`, and nothing says someone outside the team does: it has no `outside` or `pool_rise`, and its main window is under 1% or began before that last use. Not the `unknown` account, a Hermes account, or a free plan. It has no `under` entry then. `text` says its price a month, when its cost has one | `provider`, `account`, `name`; `at` is when a team device last used it |
| `cost` | for 3 days after it happened, a cost event of kind `new`, `plan_changed`, or `price_changed`: a new subscription, a change of plan, or of the list price of its plan | `provider`, `account`, `name`; `at` is when it happened; `event` is the event's `id` in the cost's `events` |

A window is one with `limits`: the account's main one, or one that limits it more. An `over`, `tight`, or `under` entry has `reading_age_seconds` when its window's reading is stale, an `over` entry also when its window's forecast is `stopped`, and an `out` entry when its reading is over 6 hours old, as the provider can reset a full window early.

| Field | Type | Meaning |
| --- | --- | --- |
| `kind` | string | one of the kinds above |
| `subject` | string | what the entry is about, as the console's ATTENTION line names it, uncut: an account, such as `claude ann@example.com`, with its window, as in `claude ann · Fable`; a device's `name`; or the devices of an `old` entry, as in `3 devices on v1.2.3` |
| `text` | string | what to know, as the console's ATTENTION line says it at its longest, without its badge and subject, such as `runs out ~Wed 12:00 at this week's pace, 2d before reset`. Clocks are in the time zone of the machine that made the report. A reader can show `subject` and `text` as they are, and use the other fields to link the entry to its subscription or device |
| `provider` | string | the account's provider |
| `account` | string | the account's label |
| `name` | string | the account's short name |
| `window` | string | the window's name, when it is not the account's main one |
| `devices` | list of strings | the devices it is about, by `name`; of a `pool_rise` entry, which is about a subscription, the pooled devices that may have filled it |
| `device_id` | string | a `duplicate` device's id |
| `at` | time | as the table says for each kind |
| `resets_at` | time | when the window resets |
| `percent` | number | the window's forecast at its reset, or the points an `outside` or `pool_rise` window rose |
| `reading_age_seconds` | number | how old the reading is, as the paragraph above the table says when |
| `message` | string | an error's text, the error a silent device last reported, why a subscription has no reading, the device that replaced a duplicate, or the newest release |
| `limitations` | list of strings | what the releases of the devices of an `old` entry cannot do, as a team device's `limitations` says |
| `event` | string | a `cost` entry's event, by its `id` |

### providers

| Field | Type | Meaning |
| --- | --- | --- |
| `provider` | string | `claude`, `codex`, `grok`, `antigravity`, or `hermes` |
| `status` | string | `ok`; `partial` when something failed but some data was read; `error` when nothing could be read; `skipped` when the tool is not installed |
| `error` | string | what failed, joined with `; `, then what keeps an account from a quota reading without failing the run, such as a Claude Code too old to cache the usage or a Grok log with no credit usage yet, which leaves `status` `ok` |
| `homes` | list of strings | the data folders read |
| `models` | list of strings | distinct model names in the logs read on this device, sorted and omitted when unknown. These names stay local |
| `covered_since` | time | the start of the first hour this device's ledger holds the tool's tokens for; `null` when it holds none. Before it the report knows nothing of them, so a `90d` that starts earlier counts less than was spent. Claude Code deletes its transcripts after 30 days unless `cleanupPeriodDays` says otherwise |
| `accounts` | list | every account seen on this device for this tool; see below |

An account is one login. After you switch accounts, the previous one stays, with the tokens it used and the last quota reported for it.

| Field | Type | Meaning |
| --- | --- | --- |
| `label` | string | what the tool calls the account, such as an email address or a user id; `unknown` when it did not say |
| `name` | string | the account's short name: the one the team gave it with `ai-usage alias`, else the part of an email before the `@`, the first 8 characters of an id (a UUID, or 16 or more letters, digits, `-`, and `_` with a digit among them), or else the whole label. When two accounts of one provider would go by the same name, in any case, both use their full label, even when the name is an alias; the team account's `alias` still holds it |
| `current` | bool | logged in right now. It turns `false` when the tool answers that nobody is logged in; a tool that does not answer leaves the last account current |
| `home` | string | the first of `homes` the account is logged in to now; absent when it is not logged in |
| `plan` | string | the plan the tool reports |
| `state` | string | the worst state of the windows that limit the account, those with `limits`; `unknown` without a reading |
| `quota` | object | the last good quota reading, `null` if there never was one; see below |
| `link` | object | `{provider, label}`: the account of another tool this one is assumed to bill through, `null` when there is none. Only Hermes has one: its `openai-codex` account is linked to a Codex account and `xai-oauth` to a Grok one. Each Hermes folder is taken to bill through the account logged in to the folder `ai-usage home add --quota-from` named for it, else to `~/.codex` or `~/.grok`; when its folders bill through several, the link is the one most of the account's tokens in the last 90 days went through. Hermes keeps its own login, so the link is an assumption, not a reading |
| `sessions` | number | sessions in the last 90 days |
| `tokens` | object | tokens in the last 90 days; see below |
| `usage` | object | input plus output tokens on this device in each period |
| `days` | list of numbers | input plus output tokens on this device per UTC day, newest first: the first is the report's UTC day, the next the day before, and so on, for up to 90 days. Trailing zeros are left out |
| `burn` | object | weighted tokens on this device in each local period |
| `fresh` | object | input, cache writes, and output on this device in each local period |
| `burn_days` | list of numbers | weighted tokens on this device per local day, newest first: the first is the report's local day, for up to 90 days. Trailing zeros are left out |
| `transcript_gaps` | object | where a Claude account's transcripts miss tokens over the last 90 days: `null_snapshots`, the replies whose transcript ends without a final token count, and `over_tracked`, the sessions whose Claude Code count has over twice the output of their transcripts. ai-usage uses Claude Code's own count where it wrote one. Absent for other tools, and when both are 0 |
| `linked_usage` | list | `{provider, sessions, tokens}` for each other tool assumed to bill through this account, such as Hermes on this Codex login; `[]` when none. These tokens are that tool's and are not in `tokens` |
| `last_active_at` | time | the newest session activity that used this account |
| `projects` | list | `{path, folders, sessions, tokens, usage, burn, fresh, active_sessions, last_active_at}` per project, this account's part only, most weighted tokens first; see [projects](#projects) |

A Hermes account is named after the billing provider it used, such as `openai-codex`, `xai-oauth`, `anthropic`, or `openrouter`. Its tokens include Hermes' auxiliary calls, such as title generation, compression, and vision, under the provider each call billed. An auxiliary call on a fallback route, which Hermes records with no provider, goes to the `unknown` account.

Antigravity's [quota command](collection.md#antigravity) reports model groups without a login or subscription price. Its local account is `unknown`. The team view keeps readings from different devices separate.

A session's tokens go to the account logged in to the home it was read from. Codex's `homes` include the per-account homes Orca keeps under its app data folder (`codex-accounts/<id>/home`); one with nobody logged in adds no account. Orca links each rollout file into `~/.codex` and every account's home, so such a file is read once. Its tokens go to the one account, among those logged in to the homes that hold the file, whose current quota reading has its longest window resetting within a minute of the reset time the session last recorded. When no account matches, or several do, they go to the account in the first of those homes, `~/.codex` first. A session from an earlier week cannot be matched this way; a collector running every 15 minutes matches sessions while they run.

Claude's `homes` include the Claude Code home the Claude desktop app keeps for each agent-mode session (`local-agent-mode-sessions/…/local_<id>/.claude` in its data folder). Nobody logs in to such a home, so it is never an account's `home`. A session read there goes to the account the app recorded for it, `unknown` when that record is missing or names none, and its project `path` is the first folder the person gave the session, else `Claude app`.

`tokens` has four counts: `input`, `output`, `cache_read`, and `cache_write`. `input` does not include cache reads.

`quota`:

| Field | Type | Meaning |
| --- | --- | --- |
| `observed_at` | time | when the tool took the reading; on a team account, the newest window's reading |
| `age_seconds` | number | the reading's age when the report was made |
| `stale` | bool | a window's reading is stale; see the window's `stale` |
| `source` | string | `harness` when the tool answered a command, `cache` when it came from the tool's own cache file, `log` when it came from the tool's logs, `rejection` when Claude refused requests because windows were full: those windows alone at 100%, as of the newest refusal, until they reset; only on this device's accounts |
| `from` | string | the tool whose account took the reading, when it is the reading of the account in `link`, unchanged, observation time included; absent otherwise. With no reading for that account, `quota` is `null` |
| `device` | string | the device whose reading is newest, by `name`; only on team accounts |
| `device_id` | string | that device's id, as a team device's `device`, so a reader can tell this device's reading from another's; only on team accounts |
| `windows` | list | the windows the tool reported; see below |

A window:

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | the tool's name for it, such as `5h` or `7d` |
| `percent` | number | how full it was at the reading; kept after `resets_at` passes, as the last value seen |
| `resets_at` | time | when it resets, if the tool said |
| `minutes` | number | its length in minutes; absent when the tool did not say |
| `main` | bool | the account's main window: the one named `7d`, else the first a week long, else the longest. An account with windows has exactly one |
| `limits` | bool | the window limits the account: it is the main window, or it has not reset and is `out`, `over`, or fuller than the main one, or used at all when the main one has reset. The account's `state` is the worst of these, and the console shows each one that is not the main window as a row of its own |
| `observed_at` | time | when this window was read. In the team view the windows of one account can come from different devices and readings |
| `stale` | bool | this window's reading is more than 6 hours old and the window was not full. A full window stays full until it resets, however old the reading |
| `reset` | bool | the window has reset since it was read, so how full it is now is not known; its `state` is `unknown` and `forecast` is `null` |
| `unread` | bool | a Claude 5-hour or weekly window the newest reading does not cover, because a request refused for a full window reads that window alone. Its `percent` is 0, `resets_at` and `forecast` are `null`, and its `state` is `unknown`. Absent when `false` |
| `state` | string | see [states](#states) |
| `forecast` | object | how full the window will be at its reset if it is used from now on at its pace; see below. `null` when the length or the reset time is unknown, when it has reset, and in its first tenth, or its first day in a window a day long or longer, unless it is over already |

`forecast`:

| Field | Type | Meaning |
| --- | --- | --- |
| `percent` | number | the window's `percent` plus `pace` times the hours from the reading to the reset, as a whole percent up to `999`. With the `window` pace from the window's start, past its first tenth or day, that is `percent` divided by `elapsed`. Over 100 means demand is larger than the quota: the window runs out before it resets |
| `elapsed` | number | the share of the window that had passed at the reading, from 0 to 1. The window began at `resets_at` minus its length, which is `minutes`, else the length its name starts with, such as `5h` or `7d` |
| `runs_out_at` | time | when the window reaches 100% at that pace, when the forecast is over 100 before it is rounded and the window is not full yet; `null` otherwise. A forecast of exactly 100 runs out at the reset, and has none |
| `basis` | string | the pace taken: `window`, the average since the window began, or since its last reading at 0% after that, over a tenth of the window at least, and a day at least in a window a day long or longer: what was used in less counts as used over those hours; or `recent`, what its readings gained from the newest one a day old or older, else the oldest, to the reading, over the hours between them, when those are as many and it is faster. A report from an earlier release has none: read it as `window` |
| `pace` | number | that pace, in percent of the window an hour |
| `stopped` | bool | `runs_out_at` has passed, and nobody on the team spent on the account since, by its `last_active_at`: at that pace the window would have run out then, but nothing says it did. Its `state` stays `over`. Absent when `false`. A reader that does not know it says the window ran out |

The readings are this device's samples and the team's reads of the last 2 days, of the same window and reset, and the reading itself; a drop of more than 2 points between two starts them again. The average includes nights and weekends, so one busy hour does not raise an alarm, and the recent pace catches a window that fills faster.

#### States

| State | When |
| --- | --- |
| `out` | the window is at 100% |
| `over` | its forecast is 100% or more |
| `tight` | its forecast is 85% to 99% |
| `ok` | its forecast is 50% to 84% |
| `under` | its forecast is below 50% |
| `unknown` | there is no forecast: no reading, a window that has reset since it was read or that the reading does not cover, an unknown length or reset time, or less than a tenth of the window gone, or a day of a window a day long or longer, and not over |

### projects

`projects` in the report lists this device's projects, with every account's tokens in each. The same object lists one account's part of each project under that account, without `providers`.

A project is a git repository: sessions in its subfolders and its linked worktrees count under it with its own. A working folder outside any repository counts under a folder above it that is one, or is a project of its own, as the last rules say. The report finds each folder's project on the file system when it is made, without running git, so a worktree that is gone still counts where its layout says:

- A folder's project is the nearest folder at or above it with a `.git` entry, short of the home folder: a home folder that is a repository is the project of the sessions in it alone. A `.git` file that names a folder in `<common>/worktrees` marks a linked worktree, whose project is the folder that holds the common git folder when that is `.git`, or hidden as `.bare` is; else the folder the common git folder's config names as its worktree, as a submodule's does, or the folder whose `.git` file names it, as `git clone --separate-git-dir` makes; and else the bare repository itself. Any other `.git` file, as a submodule's, makes its folder a project.
- A Claude Code worktree, `<repo>/.claude/worktrees/<name>`, with no `.git` entry left counts as `<repo>` does.
- A Codex worktree, `~/.codex/worktrees/<id>/<name>`, with no `.git` entry left is the project named `<name>` that a `.git` entry found, when there is exactly one. Else the Codex worktrees of that name are one project, whose path is `~/.codex/worktrees/*/<name>`.
- A folder that is gone counts where a `.git` entry placed it while it was there, as the collector remembers in `projects.json`.
- An Orca worktree, `~/orca/workspaces/<repo>/<name>`, that no `.git` entry places counts where a `.git` entry places every other folder under `~/orca/workspaces/<repo>`, when they agree on one project.
- Any other folder counts under the nearest folder above it that a session worked in and that is a project of its own, as that one does; in a folder that holds unrelated things, such as `~/Downloads`, under the folder right under that; else it is its own project. It never goes into or past the home folder, a folder that holds unrelated things, or a temporary folder. Codex's chats, `~/Documents/Codex/<date>/<name>`, are one project, `~/Documents/Codex`.
- On macOS nothing is read inside Desktop, Documents, Downloads, iCloud Drive, other cloud storage, other apps' data, or other volumes, since the system would ask the person first. A folder there is its own project, but for a Claude Code worktree.

Links are resolved, so a folder reached through one is the same folder. On macOS a link into one of the folders above is not followed.

| Field | Type | Meaning |
| --- | --- | --- |
| `path` | string | the project's folder |
| `folders` | number | how many working folders count under the project, 1 or more |
| `sessions` | number | sessions in the last 90 days |
| `tokens` | object | tokens in the last 90 days |
| `usage` | object | input plus output tokens in each period |
| `burn` | object | weighted tokens in each local period |
| `fresh` | object | input, cache writes, and output in each local period |
| `active_sessions` | object | the sessions last active in each local period, `today`, `7d`, `30d`, and `90d`, by the hours they spent in; `sessions` counts those with tokens in the last 90 days |
| `providers` | list of strings | the tools that used the project, most weighted tokens first; only in the report's `projects` |
| `last_active_at` | time | the newest session activity in the project |
| `team` | list | the team's other devices that work in the same repository, most `burn` in `7d` first; only in the report's `projects`, and left out when there are none. See below |
| `team_burn` | object | what the devices in `team` burned in the project together, in each period, as the console's TEAM shows it; left out with `team` |

The report's list is sorted by `burn` in `7d`, in whole millions as the console shows it, then by `burn` in `90d`, then by path.

A project's `team` lists the other devices whose snapshot holds the project's repository: the same `origin`, as the README's [Shared projects](../README.md#shared-projects) says. Each counts the device's accounts together, in UTC days as the device sent them, as team objects do; `today` is the device's UTC day, even while `today_local` is `true`.

| Field | Type | Meaning |
| --- | --- | --- |
| `device` | string | the device's id |
| `name` | string | the device's `name`, as the team's `devices` has it |
| `providers` | list of strings | the providers of the device's accounts that used the project |
| `sessions` | number | the device's sessions in the project with tokens in the last 90 days |
| `burn` | object | the device's weighted tokens in the project in each period |
| `last_active_at` | time or null | the device's newest activity in the project |

### team

| Field | Type | Meaning |
| --- | --- | --- |
| `pulled_at` | time | when the team was read from the relay; `null` if it has not been, in which case the lists hold this device only |
| `latest_version` | string | the newest collector release any device in the team runs, or the newest this device's update check saw, whichever is newer |
| `estimated` | bool | the weighted tokens of some device are estimated: a release before v0.4.0 sends none, so they are worked out from its input and output, at the ratio its 90 days' tokens give. Such devices have `burn_estimated` |
| `held_back_by` | list of strings | the devices, by `name`, whose release keeps this device from sending its own weighted days: until every device the team knows runs v0.4.0 or later, each device sends the snapshot an older release reads, without them |
| `estimated_reason` | string | why totals are estimated, with what to do, in a line, such as `leo@leo-air runs v0.3.4: it should update within 15 minutes`, `3 devices run releases before v0.4.0: reinstall ci@old-mini with install.sh; the other 2 should update within 15 minutes`, a device that `has not reported since …: forget it with ai-usage team forget-device …`, or `the team was last read 4h ago`; `null` when `estimated` is `false` |
| `cycles_held_back_by` | list of strings | the devices, by `name`, whose release keeps every device from sending its quota cycles: until every device the team knows runs v0.5.0 or later, none sends them, and each account's `utilization` holds this device's alone |
| `cycles_reason` | string | why `utilization` holds only this device's cycles, with what to do, in a line, such as `leo@leo-air runs v0.4.0: it should update within 15 minutes`, `2 devices run releases before v0.5.0: …`, `the relay did not accept cycles; trying again Sep 2 08:00`, or `the team was last read 4h ago`; `null` when the team's cycles are in |
| `today_local` | bool | `true` when every team object's `today` is the hours since local midnight, in the time zone of the machine that made the report, rather than the report's UTC day: every other device runs v0.7.0 or later, which sends its tokens by UTC hour for the last 48 hours, and the relay took them. A device that has not sent its hours yet, as in its first run on v0.7.0, counts its UTC day. `false` otherwise, and every `today` is the UTC day. `7d`, `30d`, and `90d` count UTC days either way |
| `devices` | list | one entry per device; see below |
| `providers` | list | `{provider, accounts}` with each account summed across devices; see below |
| `matrix` | object | every device against every subscription; see [matrix](#matrix) |

A device:

| Field | Type | Meaning |
| --- | --- | --- |
| `device` | string | its id |
| `label` | string | its name, the host name unless one was set, or `(unreadable)` if it does not decrypt with this team's key |
| `os_user` | string | its OS user, or `(unreadable)` |
| `name` | string | what the report calls it, in every row, list, and line that names a device: its OS user at its label, as `ann@mira-mbp`; see [device names](#device-names) |
| `this_device` | bool | this is the device making the report |
| `collector_version` | string | its collector version |
| `collected_at` | time | when it made its snapshot |
| `age_seconds` | number | the snapshot's age |
| `last_success_at` | time | its last run without an error |
| `last_error` | string | its last error |
| `last_error_at` | time | when that error happened; `null` from a collector before v0.4.0 |
| `update_error` | string | why its last release check failed, without IP addresses, while no newer release waits for its next run. It reaches the team one run after the check, and `null` for this device, whose own is `collector.update.error`, and for a collector before this field |
| `sources` | list | `{provider, status, error}` for each tool on that device |
| `error` | string | what fails on the device now: a tool's error, named after its provider, else the last run's error when it is newer than the last success; `null` when nothing does |
| `silent` | bool | it has not reported for a day |
| `old` | bool | it runs an older release than `latest_version` |
| `behind_since` | time | for an `old` device, its first run on the release it runs that this device's reads of the team found while a newer one was out, made since the read before, so that time it did not run, as a laptop asleep, does not count. The device has not updated itself for at least that long; once it has reported for 7 hours since, it had the runs to. `null` otherwise, until a read finds such a run, and once the device has not reported for a day, until it reports again |
| `not_updating` | bool | an `old` device that does not update itself: it has reported for 7 hours since its `behind_since` and is not `silent`. These are the devices behind the `old` entry's `at` in `attention` |
| `usage` | object | its input plus output tokens in each period, over every account. A device's days count from the UTC day it collected on, so one that last reported three days ago adds nothing to `today`; while `today_local` is `true`, its `today` is its hours since local midnight, up to its last report |
| `burn` | object | its weighted tokens in each period, as `usage` counts them |
| `burn_estimated` | bool | `burn` is estimated from its input and output, as its release sends no weighted tokens |
| `gap` | object | `{seconds, at}`: the longest time in the last 2 days this device's reads of the team did not find the device's snapshot growing, when over an hour, and when it began; `null` otherwise. For another device, only time this device was reading the team counts: a stretch ends at this device's last read before that device reported again |
| `replaced_by` | string | the `name` of the device that reinstalled this one: the same label and OS user, reporting while this one is silent; `null` otherwise |
| `note` | string | what the status view's NOTE says of the device, uncut: its silence, the error it reports, the release it is behind and why it does not update, what its release cannot do, the providers in `pooled`, or its longest gap in reporting, as `ai-usage report --devices` shows it. Clocks are in the time zone of the machine that made the report. `null` when there is nothing to note |
| `limitations` | list of strings | what its release cannot do: `no_claude_quota` before v0.2.3, and `no_update_errors` before v0.2.5 |
| `pooled` | list of strings | the providers, `claude` or `codex`, whose sessions on the device went through BB's Account Pooler in the last 7 days, as the device's logs, a run in a session the pool routes, or, from v0.13.3, BB's own pool status say; BB's status says which of its machines used the pool but not which one is asking, so a device can be marked for another's. The pool serves each request from one of several accounts, and neither the logs nor the tools say which, so the device's tokens of that provider count for the login of the folder that holds their logs, which may not be the account that spent them. `[]` when none did, and for a device whose release does not send it, before v0.11.0 |

#### Device names

A device goes by its `name`: the OS user its collector runs as, at its label, as `ann@mira-mbp` or `root@build-01`. A person and their machine are one consumer, and each OS user or bot on a shared server is one of its own. The label is the name set with `ai-usage name set` or `AI_USAGE_NAME`, else the host name. A label that has an `@` in it already is the name as it is, and so is the label of a device whose OS user is not known (`unknown`), or `(unreadable)`. A Windows OS user comes as `DOMAIN\user`, and the name keeps only the user, as `ann@DESKTOP-7Q`; `os_user` keeps it whole. Every release sends its OS user, so a device on an older one is named the same way. Each row, list, and line of the report that names a device says its `name`; `device` is what tells two devices apart.

A team account. Each provider's accounts are in the order the report lists them: the worst `state` first (`out`, `over`, `tight`, `ok`, `under`, then `unknown`), ties to the one with less left of its main window, then by label.

| Field | Type | Meaning |
| --- | --- | --- |
| `label` | string | the account label |
| `name` | string | its short name, as for a device's account |
| `alias` | string | the name the team gave it with `ai-usage alias`: the newest one any device set, `null` when there is none or it was cleared |
| `subscription` | bool | an account with a quota of its own: every Claude, Codex, Grok, and Antigravity account. Hermes is a tool, not a subscription: what it spends through a login is that login's use, and its other accounts, such as API keys, have no quota |
| `current` | bool | the account is logged in on this device |
| `devices` | list of strings | the devices that saw it, by `name` |
| `plan` | string | the plan from the newest snapshot, by `collected_at`, that has one; `null` when none has |
| `state`, `quota` | | as for a device's account, from the newest reading of each window any device has; percentages are never added. `quota.from` is set when that reading is the linked account's. Snapshots do not say where a reading came from, so another device's refusal is an ordinary reading here |
| `link` | object | `{provider, label}`, as for a device's account; `null` when there is none. This device's accounts use their own link. For another device's account, whose snapshot carries no link, it is the one account on that snapshot of the tool in `quota.from` with the same reading: the same observation time and windows. When none or several match, `label` is `""` |
| `sessions`, `tokens`, `usage` | | summed across devices; the account's own, without what linked accounts spent through it |
| `users` | number | how many devices have tokens on the account since its main window began, or in the last 7 days when it has none, what linked accounts spent through it included |
| `busiest` | string | the `name` of the one of those devices with the most tokens; `null` when there is none |
| `last_active_at` | time | the newest activity on the account on any device, what Hermes spent through it included. A device whose Hermes spent through several logins gives each one its newest activity, since its snapshot does not say which login that went through |
| `per_device` | list | `{device, device_id, current, sessions, tokens, usage, burn, last_active_at}` for each device that has the account, `device` by its `name`; most weighted tokens in `7d` first, then in `90d`, then by `device` |
| `linked_usage` | list | `{provider, label, devices, sessions, tokens}` for each account of another tool that spent through this one on any device, as each device counted it session by session, summed across devices, with the devices it ran on; `[]` when none. These tokens are that account's and are not in `tokens` |
| `burn` | object | the account's own weighted tokens, summed across devices |
| `burn_estimated` | bool | some of `burn` is estimated, from a device whose release sends no weighted tokens |
| `no_reading` | string | why a subscription has no reading of its main window, with what to do, when that is known; `null` otherwise. It is what kept a device the account is logged in to from reading it, as its tool's source says, this device first: the device's name after what is wrong, then what to do, if anything, as in `this codex cannot read its limits on root@srv1: update codex`, `codex's login was refused on root@srv1: run codex login`, `codex timed out on root@srv1 (~/.codex-work)`, which names the folder of a device that asks several, when the account is the one logged in to it, `Claude Code could not read the usage on ann@annbook: run /usage in claude to see why`, or `no credit usage logged yet on ann@annbook`, for Grok. It is in the report's own words, at most 200 bytes, and leaves out what the tool printed. Or every device that holds a Claude account runs a release that reads no Claude quota, as in `leo@leo-air runs v0.3.0: reinstall with install.sh`. For the `unknown` account, the tokens no login was known for, it is where its tool answered that nobody is logged in, as a device that holds them says, such as `not logged in on root@srv1 (~/.claude-work): run claude and log in` |
| `outside` | object | `{points, since}`: the main window rose `points` since `since`, in the last day, while the team spent next to nothing on it, so someone outside the team uses it; `null` otherwise, and when `pool_rise` says it |
| `pool_rise` | object | `{points, since, devices}`: as `outside`, in its place, while the team devices named, of those not `silent`, send this provider's sessions through BB's Account Pooler. Their tokens count for the login of the folder that holds their logs, so the pool's sessions may have filled the window, and whose they were is not known. `null` otherwise |
| `utilization` | list | how full each of a subscription's windows got before each reset; see below. `[]` for an account that is not a subscription, and for one no device read a period of that ended |

A window's `utilization`, the main window first, then the longest. A period is one reset time of the window, give or take 5 minutes, and its percent the fullest reading of it any device read, so a window that ran out stays at 100% when the provider resets it early or takes usage back. A device reads its periods from its samples of the last 90 days and sends them in its snapshot, and the team takes the fullest of each; while `cycles_held_back_by` is not empty, these are this device's alone. A period read only at 0% is left out, as are a window without a reset time, an account that is not known, and Hermes, whose quota is another login's.

| Field | Type | Meaning |
| --- | --- | --- |
| `window` | string | the window's name, as in `quota.windows` |
| `main` | bool | it is the account's main window, the weekly one where it has one |
| `cycles` | list | the window's periods that ended, newest first: those that ended in the last 90 days, and of a window shorter than a day, or of unknown length, the last 12. A period has ended once its reset time has passed, or once a newer period began, as when Codex resets a week early; the period that runs now is not here |
| `out` | number | how many of `cycles` ran out: 100% or more |
| `average` | number | their mean `percent` |

A period:

| Field | Type | Meaning |
| --- | --- | --- |
| `resets_at` | time | when it was to reset. When a newer period began first, this can be later than that, and still to come |
| `percent` | number | its fullest reading, which can pass 100 when a provider reports so |
| `last_read_at` | time | when a device last read it |
| `partial` | bool | it was last read under 100%, more than 6 hours before it ended, or a quarter of a window shorter than a day, as when the laptop slept: it may have ended fuller. It ended at `resets_at`, or when the newer period began, at that period's reset less the window's length |
| `state` | string | the band of `percent`: `out` from 100, `tight` from 85, `ok` from 50, and `under` below |

### matrix

Who spends what: each device against each subscription, and the tokens that have no subscription. A device's Hermes account counts under each login it spent through, with the part of its tokens that went through that login in the last 90 days. Its snapshot does not split its days, or its tokens since a window began, by login, so each login gets that part of them, and so does what it counted through no login. One that spent through no login counts under the login it is linked to on that device, or under no quota when there is none.

| Field | Type | Meaning |
| --- | --- | --- |
| `columns` | list | the subscriptions, grouped by provider, the group with the most weighted tokens in `7d` first, and within it the subscription with the most first; then one column per provider for the tokens with no quota, in the same order. Ties go to `90d`, then to the name; see below |
| `rows` | list | the devices, the most weighted tokens in `7d` first, then in `90d`, then by name; see below |

A column:

| Field | Type | Meaning |
| --- | --- | --- |
| `provider` | string | the provider |
| `label` | string | the subscription's account label; absent in a no-quota column |
| `name` | string | the account's short name, as in the team account's `name`; the provider in a no-quota column |
| `no_quota` | bool | the column holds the provider's tokens that have no subscription, such as Hermes on an API key |
| `state` | string | the subscription's `state`; `unknown` in a no-quota column |
| `percent` | number | how full the subscription's main window is, when that is known and it has not reset since; `null` otherwise |
| `usage` | object | the team's input plus output tokens on it in each period, what Hermes spent through the login included |
| `window_tokens` | number | the team's input plus output tokens since the main window began, what Hermes spent through the login included |
| `burn`, `window_burn` | | the same as weighted tokens |
| `window_start` | time | when the main window began, which `window_tokens` and `window_burn` count from: its `resets_at` less its length; `null` when no main window is known, as in a no-quota column, or with no reading of it, or one that has reset since |

A row:

| Field | Type | Meaning |
| --- | --- | --- |
| `device` | string | the device's `name` |
| `device_id` | string | its id |
| `cells` | list | one per column, in the order of `columns` |
| `usage` | object | the device's tokens over every column, in each period |
| `share` | object | the device's part of the team's tokens over every column, in percent, in each period; see the cell's `share`. The rows' shares add up to 100 |
| `burn`, `burn_share` | | the same as weighted tokens |
| `burn_estimated` | bool | the device's `burn` is estimated, as on its team device |

A cell:

| Field | Type | Meaning |
| --- | --- | --- |
| `usage` | object | the device's input plus output tokens on the column in each period |
| `window_tokens` | number | the device's input plus output tokens since the column's main window began |
| `share` | object | the device's part of the column's tokens, in percent, in each period: `today`, `7d`, `30d`, and `90d`, as in `usage`. It is the cell's `usage` over the column's, so a column's shares add up to 100. A period's is `null` when the team spent nothing on the column in it. A device that spent none has `0`. It says how the tokens split, not how much of the quota the device used |
| `burn`, `window_burn`, `burn_share` | | the same as weighted tokens |

### cost

What the team pays for its subscriptions a month, how much of it the team used over the last 4 weeks, and who used it: a budget, not accounting. Every number is in `currency`, a month, as the price list or a person says; the console's COST section, header, and the matrix's `$` mode draw this object, and `ai-usage cost --json` prints it alone.

A subscription is one account of Claude, Codex, or Grok that the team found on a paid plan, logged in on a device or with a reading of its quota in the last 35 days, or that this device's cost store keeps. An account a device logged out of long ago is no news of a paid plan, and one that ended and dropped out of the store comes back only with a reading of its quota after it dropped. The store keeps a subscription after every device has logged out of it, so that a forgotten one stays in the cost, until a person cancels it or a reading finds it on a free plan, and 30 days after that. Hermes accounts borrow the quota of another login and cost nothing of their own; what they spend counts under the login they spend through. Team, business, enterprise, and education plans have no list price.

| Field | Type | Meaning |
| --- | --- | --- |
| `currency` | string | `USD` |
| `total_usd` | number | the price a month of every subscription whose `state` is not `ended` and that has a price |
| `without_price` | number | how many subscriptions that have not ended have no price, and so are left out of `total_usd` |
| `used_usd` | number | what the team used of the subscriptions whose Used is known, over the last 4 weeks; `null` when none is |
| `used_pct` | number | `used_usd` over the prices of those subscriptions, in percent; `null` when none is known |
| `unused_usd` | number | the rest of their prices; `null` when none is known |
| `used_estimated` | bool | an estimate is among them: a subscription with `used_estimated` |
| `next_charge` | object | the soonest charge a person confirmed: `{provider, account, at, usd}`, `usd` its price, a year's for a yearly subscription, `null` when unknown; `null` when no charge is confirmed |
| `prices` | object | the price list in use: `updated`, the day it was last checked, `YYYY-MM-DD`, and `source`, `built in` or `relay`, which serves a list fixed after the release, used when it was updated later than the built-in one |
| `subscriptions` | list | by provider, in the order of the team's providers, each provider's in the order of their team accounts, those no device has any more after them, and those that ended last; see below |
| `devices` | list | what each device used of the subscriptions that have not ended, `{device, device_id, usd}`, the most first; `usd` is `null` when no price of them is known |
| `questions` | list | what this device asks a person; see below |
| `events` | list | what happened to the subscriptions in the last 30 days, oldest first; see below |

A subscription:

| Field | Type | Meaning |
| --- | --- | --- |
| `provider` | string | `claude`, `codex`, or `grok` |
| `account` | string | its label |
| `name`, `alias` | | as on its team account; one no device has any more goes by its short name |
| `current` | bool | it is logged in on this device |
| `plan` | string | its plan as its tool reports it, the newest any device read: Claude's with its tier, as `max 20x`. One that ended on a free plan has the last plan it was paid for |
| `plan_name` | string | its plan as the price list calls it, as `Ultra`, else as its tool reports it |
| `price_usd` | number | its price a month: a person's typed for its plan, a year's over 12 when it is billed yearly, else the list price of its plan, at the cadence a person gave when the list prices it yearly too; `0` on a free plan; `null` when unknown |
| `price_source` | string | `typed`; `list`; `stale`, the list price, as a person typed one for another plan, `typed_for`; or `unknown` |
| `typed_for` | string | the plan a stale typed price was typed for; `null` otherwise |
| `cadence` | string | `monthly`, or `yearly` when a person said so |
| `renews_at` | time | its next charge, midnight of its day in the time zone of the machine that made the report: the day a person gave, rolled forward each month, the last day of a shorter month, or each year; `null` when nobody gave one |
| `renews_confirmed` | bool | a person gave its charge day; a report says no charge that nobody confirmed |
| `suggested_renewal_day` | number | the day of the month its tool says it began, offered when asking for its charge day; Claude Code's subscription date, on a device logged in to it. `null` otherwise, and once a charge day is confirmed |
| `used_pct` | number | how full its main window got over the last 4 weeks: the mean of 4 weeks, each the fullest period of its main window that reset in it, at most 100, or 0 for a week in which no period reset and the team spent no tokens on it while it watched the subscription. A week with tokens and no period, as a reading missed, is left out, and so is one that began before this device first found the subscription and the team's oldest period of its main window. The main window is the weekly one, else the longest of a day or more; a window shorter than a day, as Claude's 5-hour one, never counts. `null` when no week is known |
| `used_usd` | number | the part of its price the team used: each known week's price, from the plan it had then, times how full it got, averaged. With no week known, an estimate, `used_estimated`: its whole price, split by tokens, or `0` with no tokens either. `null` when its price is unknown |
| `used_estimated` | bool | `used_usd` is an estimate, as no week of its Used is known: its whole price when the team spent tokens on it, else `0`. The console and the app show such a subscription's Used, and what nobody used of it, as unknown, `?`, and only its split by device as an estimate, `~` |
| `unused_usd` | number | its price less `used_usd`; `null` when either is unknown |
| `state` | string | `active`; `idle`, as `idle` in `attention`; `unconfirmed`, when its paid plan was last confirmed over 35 days ago, or no device has had it logged in for 14 days, and nobody said it is still paid in the last 35 days; or `ended`, when a person said it was cancelled, or a reading found it on a free plan. An ended subscription is in no total and shows for 30 days |
| `idle_since`, `unconfirmed_since`, `ended_at` | time | since when it is in its `state`; `null` in another |
| `plan_confirmed_at` | time | the team's newest reading of its quota, which proves its paid plan was live then |
| `first_seen` | time | when this device first found it |
| `last_seen` | time | the newest report of a device that had it logged in |
| `billed_through` | string | `App Store` or `Google Play`, when Claude Code says the subscription is billed there, where its price may differ from the list's; `null` otherwise |
| `consumers` | list | the devices that used it, `{device, device_id, usd, share}`, the most first: `share` is the device's part of its weighted tokens over the last 4 weeks, in percent, what Hermes spent through it on the device included, and `usd` that part of `used_usd`, `null` when its price is unknown |
| `usd_per_m_weighted` | number | its price a month for a million of the team's weighted tokens on it over the last 4 weeks; `null` without a price or tokens |
| `plans` | list | the plans it had, `{at, plan}`, oldest first, each with when a device first read it, up to 12 |

A question is asked of a person only: in the interactive view, on the first run after the guide on a terminal, by the menu bar app, and on the BB plugin's page; never in a scheduled run or in `--json`. A charge day and a price are asked only on a device logged in to the subscription; whether it is still paid, on every device. A person answers with `ai-usage cost`, which the app and the plugin run too. `ai-usage cost skip ACCOUNT KIND` asks that question of the subscription no more on this device, until its plan changes for a charge day or a price, and `ai-usage cost never-ask` asks none.

| Field | Type | Meaning |
| --- | --- | --- |
| `id` | string | the question's id, the same for as long as it stands, and new after a plan change |
| `kind` | string | `renewal`, its next charge, asked when nobody gave one; `price`, its price, asked when the list has none and nobody typed one; or `still_paid`, asked when its `state` is `unconfirmed` |
| `provider`, `account` | string | the subscription |
| `text` | string | the question in words, as `When does codex ann@acme.dev (Pro 200 at $200/mo) charge next?` |
| `suggestion` | string | the answer offered: for a `renewal`, the next date, `YYYY-MM-DD`, on the day its tool says it began, the next one of the month, or of the year when a person said it is billed yearly; `null` when there is none |
| `suggestion_yearly` | string | for a `renewal` with `choices`, the next anniversary of the day its tool says it began, `YYYY-MM-DD`, to offer when a person chooses `yearly`; `null` otherwise. Ask the cadence first, then the date with the suggestion of that cadence; `ai-usage cost set --renews` takes a day of the month only for a monthly subscription |
| `choices` | list of strings | `monthly` and `yearly`, for a `renewal` of a plan the list prices yearly too, as the answer's cadence; for a `price` of a plan read without its tier, as Claude's `max` from a release that does not read it, the list's tiers of it, each its name and price a month, as `Max $100`, whose dollars are the answer's price; `[]` otherwise |

An event:

| Field | Type | Meaning |
| --- | --- | --- |
| `id` | string | the event's id, the same in every report, so that a reader tells it once: it is made of the subscription, the kind, and `at`, so a plan's tier read later does not change it |
| `kind` | string | `new`, a subscription this device found after it began keeping costs; `plan_changed`, a read plan that is not the same plan as the one before, a provider's rename and a tier first read not counted; `price_changed`, the list price of its unchanged plan changed between two lists this device used; `ended`; `charges_soon`, from 3 days before a confirmed charge; or `unconfirmed`, when nobody could say any more that it is still paid |
| `at` | time | when it happened: for `charges_soon`, 3 days before the charge |
| `provider`, `account` | string | the subscription |
| `from`, `to` | string | the plans of a change; `to` is the plan of a `new` subscription, a charge, and a subscription not confirmed, and `from` of one that ended; `null` otherwise |
| `from_usd`, `to_usd` | number | their prices a month; of a `price_changed`, the old and the new list price. `null` when not known |
| `delta_usd` | number | how much a month it changed the cost by: the price of a `new` subscription, or `to_usd` less `from_usd`; `null` when not known |
| `text` | string | the event in words. A `price_changed` says that the new price applies from now on, and the `ai-usage cost set` that keeps the old one; a `charges_soon` says the price, the day, how much of the subscription was used over the last 4 weeks, and for how many days it has been unused, when idle |

## Changes from version 3

- A matrix cell's `share` is an object with a value for each period, the device's part of the column's tokens in it. It was a number, an estimate of how much of the column's main window the device used: its `window_tokens` over the column's, times the column's `percent`, which a reader can still work out from those fields.
- A matrix row has a `share` of the team's tokens in each period.
- `status --json` has the same `schema_version`, and did not change.

## Added within version 4

- `update_error` and `behind_since` on a team device, so that the team can see why a device does not update itself, and for how long it has not. An `error` entry in `attention` for an `old` device whose update check fails, and `at` on the `old` entry. No field changed meaning, so the version stays 4.
- `collector.health`, how the collection, the relay, and the update are doing, and `limits` on a window, which says the window limits the account. A report from an earlier release has neither: read a missing `health` as `[]` and a missing `limits` as `false`, and then only the main windows as limiting. `ai-usage report --from` fills both in for such a report, as this release makes them. No field changed meaning, so the version stays 4.
- `not_updating` on a team device, so that each device the `old` entry in `attention` counts is marked. A report from an earlier release does not have it; `ai-usage report --from` fills it in from `old`, `silent`, `collected_at`, and `behind_since`. No field changed meaning, so the version stays 4.
- `basis` and `pace` on a forecast, which may now follow the last day's readings, the `tight`, `outside`, `no_reading`, and `duplicate` kinds in `attention`, with `device_id` and `limitations` on an entry, `reading_age_seconds` on an `out` entry with an old reading, `at` on an `error` entry, and the `stale` relay status, whose `at`, like `ok`'s, is now the older of the last push and pull. A reader that skips kinds and statuses it does not know reads the rest as before, so the version stays 4.
- Weighted tokens, in v0.4.0: `burn` beside every `usage`, with `burn_days`, `window_burn`, and `burn_share` beside `days`, `window_tokens`, and `share`; `fresh` and `transcript_gaps` on this device's accounts, `fresh` and `active_sessions` on projects, and `covered_since` on a provider. On the team, `estimated`, `held_back_by`, and `estimated_reason`; `burn_estimated` on devices, accounts, and rows; and on a device `last_error_at`, `gap`, `replaced_by`, and `limitations`, and on an account `no_reading` and `outside`. This device's own `burn` counts local periods, as the conventions at the top say. Lists are now ordered by weighted tokens. No field changed meaning, so the version stays 4. A report from an earlier release has no weighted tokens: `ai-usage report --from` gives each object whose `burn` is all zero and `usage` is not its `usage` as `burn`, and its `days`, `share`, and `window_tokens` as `burn_days`, `burn_share`, and `window_burn`, marks the team devices, team accounts, and matrix rows it filled `burn_estimated` and the team `estimated`, with `estimated_reason` saying the report was saved by an earlier release, gives each project its `sessions` as `active_sessions` in every period, and titles this device's PROJECTS and USAGE in tokens in+out.
- Quota cycles, in v0.5.0: `utilization` on a team account, and `cycles_held_back_by` and `cycles_reason` on the team. A report from an earlier release has none: read a missing `utilization` as `[]`, and a missing `cycles_held_back_by` and `cycles_reason` as `[]` and `null`, as `ai-usage report --from` fills them in. No field changed meaning, so the version stays 4.
- `subject` and `text` on every `attention` entry, `note` on a team device, and the `idle` kind in `attention`, so that a reader can show what the console says instead of wording it again. The `unknown` account's `no_reading` now says where nobody is logged in, and what to do. A report from an earlier release has no `subject`, `text`, or `note`, and no `idle` entry; `ai-usage report --from` fills in the first three, with clocks in the time zone it runs in. No field changed meaning, so the version stays 4.
- `stopped` on a forecast, for a run-out time that has passed with nobody on the team spending on the account since. The `over` entry's `text` then says the window would run out then, and the entry has `reading_age_seconds` however old the reading is. `recent` in `basis` is now the readings' gain since the newest one a day old, in place of their least-squares slope: still the last day's pace. A report from an earlier release has no `stopped`; `ai-usage report --from` fills it in. No field changed meaning, so the version stays 4.
- `folders` on a project. A project is now a git repository, with its subfolders and linked worktrees, where each working folder was one; `path` is the project's folder, and `folders` says how many working folders count under it. A report from an earlier release has a project for each working folder and no `folders`: read a missing one as `1`, as `ai-usage report --from` fills it in. Every field keeps its type, and a project's numbers still sum its sessions, so the version stays 4.
- `window_start` on a matrix column, and `device_id` on a team account's `quota`, so that a reader can say since when a window's tokens count, and whether this device or another took a reading, without working them out again. A report from an earlier release has neither: read them as `null`. No field changed meaning, so the version stays 4.
- `today_local` on the team, in v0.7.0: while it is `true`, a team object's `today` is the hours since local midnight instead of the report's UTC day. A report from an earlier release has no `today_local`: read it as `false`, as its `today` counts the UTC day, and `ai-usage report --from` gives it so. Every field keeps its type, and `today` keeps its UTC day wherever `today_local` is `false`, so the version stays 4.
- `name` on the collector and on a team device, in v0.9.0: what the report calls a device, its OS user at its label, as `ann@mira-mbp`, so that the people and bots on one server read as the consumers they are. Every string that names a device, in rows, lists, and words, `replaced_by` and a `duplicate` entry's `message` among them, now says its `name` where it said its label, or `host (user)`. A device is still told apart by its `device` id, and `label` and `os_user` keep the parts. A report from an earlier release has no `name`: `ai-usage report --from` fills it in from `label` and `os_user`, and the rest of such a report names devices as it was saved. No field changed its type, so the version stays 4.
- `method` and `command` in `collector.update`, in v0.8.0, so that a reader says how this copy updates instead of guessing from its path: `homebrew` with the command that upgrades it, or `self` with `null`. A report from an earlier release has neither: read a missing `method` as `self` and `command` as `null`, as `ai-usage report --from` fills them in. `schedule.error` can now be set while `schedule.registered` is `true`, to say another copy of ai-usage should go. No field changed meaning, so the version stays 4.
- `no_reading` on a team account, in v0.9.0, says why for Codex and Grok too, and for a source that failed: a Codex that could not start app-server, answer, or read its limits, a login it refused, a Grok log with no credit usage or no signed-in user, and Claude Code's `/usage` that timed out or could not read the usage, each from a device the account is logged in to. The Grok provider's `error` can now say that its log has no credit usage yet, with `status` `ok`. No field changed meaning, so the version stays 4.

- `pool_rise` on a team account and the `pool_rise` kind in `attention`, in v0.13.3: a window that `outside` would show, while BB's Account Pooler on a team device serves that provider, so it is not said to be used outside the team.

- `pooled` on a team device, in v0.11.0: the providers whose sessions on the device go through BB's Account Pooler, so a reader does not take its accounts as exact; the device's `note` says so too. And `install` in `status --json`, which before any run creates nothing and has `collector` `null` and `sources` `[]`. A report from an earlier release has no `pooled`: read it as `[]`, as `ai-usage report --from` fills it in. No field changed meaning, so the version stays 4.

- Cost, in v0.10.0: `cost`, with what each subscription costs a month, what the team used of it over the last 4 weeks and who used it, its next charge, its state, and the questions this device asks and the events of the last 30 days; the `check` and `cost` kinds in `attention`, with `event` on a `cost` entry; and an `idle` entry's `text` says its price a month. A report from an earlier release has no `cost`: read it as `null`, as `ai-usage report --from` leaves it. No field changed meaning, so the version stays 4.

- `team` and `team_burn` on a project of the report's `projects`, in v0.14.0: the team's other devices that work in the same repository, with their burn in it, and their burn together. A report from an earlier release has neither: read a missing `team` as `[]`. No field changed meaning, so the version stays 4.

## Example

A shortened report from a team of two:

```json
{
  "schema_version": 4,
  "generated_at": "2026-09-01T12:04:00Z",
  "collector": {
    "version": "v1.3.0",
    "device": "d-3f9c2a51b7e04d18a6c90e12",
    "device_label": "ann-mbp",
    "os_user": "ann",
    "name": "ann@ann-mbp",
    "team": "472ghuwcctyuxbtc6zu2ht2mbmnz4pqe",
    "last_run_at": "2026-09-01T12:02:00Z",
    "last_success_at": "2026-09-01T12:02:00Z",
    "last_error": null,
    "last_error_at": null,
    "relay": {
      "url": "https://relay.example.com",
      "last_push_at": "2026-09-01T12:02:00Z",
      "last_pull_at": "2026-09-01T12:02:00Z",
      "pending": false,
      "last_error": null
    },
    "schedule": { "registered": true, "foreground": false, "error": null },
    "update": { "checked_at": "2026-09-01T09:13:00Z", "latest": "v1.3.0", "staged": null, "error": null, "method": "self", "command": null },
    "health": [
      { "item": "collection", "status": "ok", "state": "ok", "at": "2026-09-01T12:02:00Z", "release": null },
      { "item": "relay", "status": "ok", "state": "ok", "at": "2026-09-01T12:02:00Z", "release": null },
      { "item": "update", "status": "ok", "state": "ok", "at": "2026-09-01T09:13:00Z", "release": null }
    ]
  },
  "attention": [
    {
      "kind": "over",
      "subject": "claude ann@example.com",
      "text": "runs out ~Wed 12:00 at this week's pace, 2d before reset",
      "provider": "claude",
      "account": "ann@example.com",
      "name": "ann",
      "at": "2026-09-02T12:00:00Z",
      "resets_at": "2026-09-04T12:00:00Z",
      "percent": 140
    },
    {
      "kind": "old",
      "subject": "1 device on v1.2.3",
      "text": "bo@bo-laptop · latest v1.3.0 · not updated for 19h",
      "devices": ["bo@bo-laptop"],
      "at": "2026-08-31T16:40:00Z",
      "message": "v1.3.0"
    }
  ],
  "providers": [
    {
      "provider": "claude",
      "status": "ok",
      "error": null,
      "homes": ["/Users/ann/.claude"],
      "covered_since": "2026-06-03T09:00:00Z",
      "accounts": [
        {
          "label": "ann@example.com",
          "name": "ann",
          "current": true,
          "home": "/Users/ann/.claude",
          "plan": "max",
          "state": "over",
          "quota": {
            "observed_at": "2026-09-01T12:00:00Z",
            "age_seconds": 240,
            "stale": false,
            "source": "cache",
            "windows": [
              {
                "name": "5h",
                "percent": 42,
                "resets_at": "2026-09-01T14:00:00Z",
                "minutes": 300,
                "main": false,
                "limits": false,
                "observed_at": "2026-09-01T12:00:00Z",
                "stale": false,
                "reset": false,
                "state": "ok",
                "forecast": { "percent": 70, "elapsed": 0.6, "runs_out_at": null }
              },
              {
                "name": "7d",
                "percent": 80,
                "resets_at": "2026-09-04T12:00:00Z",
                "minutes": 10080,
                "main": true,
                "limits": true,
                "observed_at": "2026-09-01T12:00:00Z",
                "stale": false,
                "reset": false,
                "state": "over",
                "forecast": { "percent": 140, "elapsed": 0.5714285714285714, "runs_out_at": "2026-09-02T12:00:00Z" }
              }
            ]
          },
          "link": null,
          "sessions": 12,
          "tokens": { "input": 21000000, "output": 6800000, "cache_read": 610000000, "cache_write": 29000000 },
          "usage": { "today": 2100000, "7d": 25000000, "30d": 27800000, "90d": 27800000 },
          "days": [2100000, 5400000, 3900000, 0, 4200000, 6100000, 3300000, 2800000],
          "burn": { "today": 11500000, "7d": 136900000, "30d": 152250000, "90d": 152250000 },
          "fresh": { "today": 4290000, "7d": 51080000, "30d": 56800000, "90d": 56800000 },
          "burn_days": [11500000, 29573000, 21359000, 0, 23002000, 33407000, 18073000, 15336000],
          "linked_usage": [],
          "last_active_at": "2026-09-01T11:40:00Z",
          "projects": [
            {
              "path": "/Users/ann/src/api",
              "folders": 2,
              "sessions": 3,
              "tokens": { "input": 14000000, "output": 4200000, "cache_read": 480000000, "cache_write": 21000000 },
              "usage": { "today": 1500000, "7d": 16500000, "30d": 18200000, "90d": 18200000 },
              "burn": { "today": 9000000, "7d": 99040000, "30d": 109250000, "90d": 109250000 },
              "fresh": { "today": 3230000, "7d": 35540000, "30d": 39200000, "90d": 39200000 },
              "active_sessions": { "today": 1, "7d": 3, "30d": 3, "90d": 3 },
              "last_active_at": "2026-09-01T11:40:00Z"
            }
          ]
        }
      ]
    },
    { "provider": "codex", "status": "ok", "error": null, "homes": ["/Users/ann/.codex"], "accounts": ["…"] },
    { "provider": "grok", "status": "skipped", "error": null, "homes": [], "accounts": [] },
    { "provider": "antigravity", "status": "skipped", "error": null, "homes": [], "accounts": [] },
    { "provider": "hermes", "status": "skipped", "error": null, "homes": [], "accounts": [] }
  ],
  "projects": [
    {
      "path": "/Users/ann/src/api",
      "folders": 3,
      "sessions": 5,
      "tokens": { "input": 17000000, "output": 5100000, "cache_read": 530000000, "cache_write": 21000000 },
      "usage": { "today": 1500000, "7d": 19800000, "30d": 22100000, "90d": 22100000 },
      "burn": { "today": 9000000, "7d": 111900000, "30d": 124450000, "90d": 124450000 },
      "fresh": { "today": 3230000, "7d": 38840000, "30d": 43100000, "90d": 43100000 },
      "active_sessions": { "today": 1, "7d": 5, "30d": 5, "90d": 5 },
      "providers": ["claude", "codex"],
      "last_active_at": "2026-09-01T11:40:00Z"
    }
  ],
  "team": {
    "pulled_at": "2026-09-01T12:02:00Z",
    "latest_version": "v1.3.0",
    "estimated": false,
    "held_back_by": [],
    "estimated_reason": null,
    "cycles_held_back_by": [],
    "cycles_reason": null,
    "today_local": true,
    "devices": [
      {
        "device": "d-8e41d07c5a2b93f6e1d4c7a0",
        "label": "bo-laptop",
        "os_user": "bo",
        "name": "bo@bo-laptop",
        "this_device": false,
        "collector_version": "v1.2.3",
        "collected_at": "2026-09-01T11:51:00Z",
        "age_seconds": 780,
        "last_success_at": "2026-09-01T11:51:00Z",
        "last_error": null,
        "last_error_at": null,
        "update_error": null,
        "sources": [
          { "provider": "claude", "status": "ok", "error": null },
          { "provider": "codex", "status": "ok", "error": null }
        ],
        "error": null,
        "silent": false,
        "old": true,
        "behind_since": "2026-08-31T16:40:00Z",
        "not_updating": true,
        "usage": { "today": 900000, "7d": 6100000, "30d": 21000000, "90d": 48000000 },
        "burn": { "today": 4280000, "7d": 29000000, "30d": 99860000, "90d": 228200000 },
        "burn_estimated": false,
        "gap": null,
        "replaced_by": null,
        "note": "not updated for 19h · latest v1.3.0",
        "limitations": []
      }
    ],
    "providers": [
      {
        "provider": "claude",
        "accounts": [
          {
            "label": "bo@example.com",
            "name": "bo",
            "alias": null,
            "subscription": true,
            "current": false,
            "devices": ["bo@bo-laptop"],
            "plan": "pro",
            "state": "ok",
            "quota": {
              "observed_at": "2026-09-01T11:51:00Z",
              "age_seconds": 780,
              "stale": false,
              "device": "bo@bo-laptop",
              "device_id": "d-8e41d07c5a2b93f6e1d4c7a0",
              "windows": [
                {
                  "name": "7d",
                  "percent": 40,
                  "resets_at": "2026-09-04T12:00:00Z",
                  "minutes": 10080,
                  "main": true,
                  "limits": true,
                  "observed_at": "2026-09-01T11:51:00Z",
                  "stale": false,
                  "reset": false,
                  "state": "ok",
                  "forecast": { "percent": 70, "elapsed": 0.5705357142857143, "runs_out_at": null }
                }
              ]
            },
            "link": null,
            "sessions": 4,
            "tokens": { "input": 3800000, "output": 1100000, "cache_read": 90000000, "cache_write": 4000000 },
            "usage": { "today": 900000, "7d": 4200000, "30d": 4900000, "90d": 4900000 },
            "users": 1,
            "busiest": "bo@bo-laptop",
            "last_active_at": "2026-09-01T11:50:00Z",
            "per_device": [
              {
                "device": "bo@bo-laptop",
                "device_id": "d-8e41d07c5a2b93f6e1d4c7a0",
                "current": true,
                "sessions": 4,
                "tokens": { "input": 3800000, "output": 1100000, "cache_read": 90000000, "cache_write": 4000000 },
                "usage": { "today": 900000, "7d": 4200000, "30d": 4900000, "90d": 4900000 },
                "burn": { "today": 4280000, "7d": 19970000, "30d": 23300000, "90d": 23300000 },
                "last_active_at": "2026-09-01T11:50:00Z"
              }
            ],
            "linked_usage": [],
            "burn": { "today": 4280000, "7d": 19970000, "30d": 23300000, "90d": 23300000 },
            "burn_estimated": false,
            "no_reading": null,
            "outside": null,
            "pool_rise": null,
            "utilization": [
              {
                "window": "7d",
                "main": true,
                "cycles": [
                  {
                    "resets_at": "2026-08-28T12:00:00Z",
                    "percent": 100,
                    "last_read_at": "2026-08-27T09:15:00Z",
                    "partial": false,
                    "state": "out"
                  },
                  {
                    "resets_at": "2026-08-21T12:00:00Z",
                    "percent": 62,
                    "last_read_at": "2026-08-19T18:40:00Z",
                    "partial": true,
                    "state": "ok"
                  }
                ],
                "out": 1,
                "average": 81
              }
            ]
          }
        ]
      }
    ],
    "matrix": {
      "columns": [
        {
          "provider": "claude",
          "label": "ann@example.com",
          "name": "ann",
          "no_quota": false,
          "state": "over",
          "percent": 80,
          "usage": { "today": 2100000, "7d": 25000000, "30d": 27800000, "90d": 27800000 },
          "window_tokens": 13500000,
          "burn": { "today": 11500000, "7d": 136900000, "30d": 152250000, "90d": 152250000 },
          "window_burn": 73930000,
          "window_start": "2026-08-28T12:00:00Z"
        },
        {
          "provider": "claude",
          "label": "bo@example.com",
          "name": "bo",
          "no_quota": false,
          "state": "ok",
          "percent": 40,
          "usage": { "today": 900000, "7d": 4200000, "30d": 4900000, "90d": 4900000 },
          "window_tokens": 3600000,
          "burn": { "today": 4280000, "7d": 19970000, "30d": 23300000, "90d": 23300000 },
          "window_burn": 17120000,
          "window_start": "2026-08-28T12:00:00Z"
        }
      ],
      "rows": [
        {
          "device": "ann@ann-mbp",
          "device_id": "d-3f9c2a51b7e04d18a6c90e12",
          "cells": [
            {
              "usage": { "today": 2100000, "7d": 25000000, "30d": 27800000, "90d": 27800000 },
              "window_tokens": 13500000,
              "share": { "today": 100, "7d": 100, "30d": 100, "90d": 100 },
              "burn": { "today": 11500000, "7d": 136900000, "30d": 152250000, "90d": 152250000 },
              "window_burn": 73930000,
              "burn_share": { "today": 100, "7d": 100, "30d": 100, "90d": 100 }
            },
            {
              "usage": { "today": 0, "7d": 0, "30d": 0, "90d": 0 },
              "window_tokens": 0,
              "share": { "today": 0, "7d": 0, "30d": 0, "90d": 0 },
              "burn": { "today": 0, "7d": 0, "30d": 0, "90d": 0 },
              "window_burn": 0,
              "burn_share": { "today": 0, "7d": 0, "30d": 0, "90d": 0 }
            }
          ],
          "usage": { "today": 2100000, "7d": 25000000, "30d": 27800000, "90d": 27800000 },
          "share": { "today": 70, "7d": 85.61643835616438, "30d": 85.01529051987767, "90d": 85.01529051987767 },
          "burn": { "today": 11500000, "7d": 136900000, "30d": 152250000, "90d": 152250000 },
          "burn_share": { "today": 72.87705956907478, "7d": 87.26971377414419, "30d": 86.72742808318143, "90d": 86.72742808318143 },
          "burn_estimated": false
        },
        {
          "device": "bo@bo-laptop",
          "device_id": "d-8e41d07c5a2b93f6e1d4c7a0",
          "cells": [
            {
              "usage": { "today": 0, "7d": 0, "30d": 0, "90d": 0 },
              "window_tokens": 0,
              "share": { "today": 0, "7d": 0, "30d": 0, "90d": 0 },
              "burn": { "today": 0, "7d": 0, "30d": 0, "90d": 0 },
              "window_burn": 0,
              "burn_share": { "today": 0, "7d": 0, "30d": 0, "90d": 0 }
            },
            {
              "usage": { "today": 900000, "7d": 4200000, "30d": 4900000, "90d": 4900000 },
              "window_tokens": 3600000,
              "share": { "today": 100, "7d": 100, "30d": 100, "90d": 100 },
              "burn": { "today": 4280000, "7d": 19970000, "30d": 23300000, "90d": 23300000 },
              "window_burn": 17120000,
              "burn_share": { "today": 100, "7d": 100, "30d": 100, "90d": 100 }
            }
          ],
          "usage": { "today": 900000, "7d": 4200000, "30d": 4900000, "90d": 4900000 },
          "share": { "today": 30, "7d": 14.383561643835616, "30d": 14.984709480122325, "90d": 14.984709480122325 },
          "burn": { "today": 4280000, "7d": 19970000, "30d": 23300000, "90d": 23300000 },
          "burn_share": { "today": 27.122940430925222, "7d": 12.730286225855806, "30d": 13.272571916818571, "90d": 13.272571916818571 },
          "burn_estimated": false
        }
      ]
    }
  }
}
```

## status --json

`ai-usage status --json` reads the saved state without collecting. Before any run has saved a state, as on a machine where ai-usage was just installed, it creates nothing: no state folder, no team key, and no device id. It says how ai-usage is installed, with `collector` `null` and `sources` `[]`, so a front end such as an installer can ask before the first run.

| Field | Type | Meaning |
| --- | --- | --- |
| `schema_version` | number | `4` |
| `collector` | object | as in the report; `null` before any run has saved a state |
| `sources` | list | `{provider, status, error, homes}` for each tool, as in the report's `providers` without the accounts; `[]` before any run has saved a state |
| `install` | object | how ai-usage is installed on this device; see below |

`install`:

| Field | Type | Meaning |
| --- | --- | --- |
| `version` | string | this binary's version, as `collector.version` |
| `binary` | string | where this binary is, by the path Homebrew keeps across upgrades, as `/opt/homebrew/opt/ai-usage/bin/ai-usage`, when Homebrew installed it |
| `method` | string | how this copy updates, as `collector.update.method`: `self` or `homebrew` |
| `home` | string | the state folder this binary uses, from `AI_USAGE_HOME` or the default |
| `collected` | bool | a run has collected into `home` |
| `schedule.state` | string | `active`: the system scheduler runs this binary, or the copy Homebrew installed beside it, with `home`. `absent`: no entry. `other`: the entry runs another binary or state folder, which `schedule.program` and `schedule.home` name. `disabled`: the person disabled it. `refused`, `stale`, `unloaded`: macOS launchd refused the agent's last run, still runs an earlier definition, or has not loaded it, as `ai-usage schedule status` says. `foreground`: `ai-usage schedule run` collects into `home`. `unknown`: the scheduler could not be asked, and `schedule.error` says why |
| `schedule.program` | string | the binary the scheduler's entry runs, from the launch agent's plist or the crontab line, whichever binary that is; `null` without an entry, and on Windows, whose task is not read back |
| `schedule.home` | string | the state folder that entry's `--home` names; `null` as `schedule.program` is |
| `schedule.error` | string | why the scheduler could not be asked; `null` otherwise |

A front end that finds an ai-usage, on `PATH` or where the installer puts it, runs `status --json` with it. When `schedule.program` is another binary, that one is the copy that collects: run it, with `AI_USAGE_HOME` set to `schedule.home`, for `report --json`. `collected` `false` means `report --json` fails with `nothing collected yet` until `ai-usage collect --json`, the first run, which also registers the schedule. `ai-usage uninstall` takes ai-usage off the device again, as the README says.

## telemetry status --json

`ai-usage telemetry status --json` says whether [usage stats](../README.md#usage-stats) go to ai-usage's author, for a front end such as the menu bar app, which shows the notice and the switch. It has no `schema_version`: its fields are those of the usage stats client every product of the author's shares, and `notice`.

| Field | Type | Meaning |
| --- | --- | --- |
| `enabled` | bool | usage stats are on, though nothing is sent while `notice` is due |
| `debug` | bool | `AI_USAGE_TELEMETRY=debug`: each event is printed to standard error, not sent |
| `reason` | string | what decided, the first that applies: `no-endpoint` (a build without them), `do-not-track` (`DO_NOT_TRACK`), `env` (`AI_USAGE_TELEMETRY`), `ci`, `test`, `dev-version` (a development build), `state` (`ai-usage telemetry on` or `off`), or `default` (on) |
| `id` | string | the random install id; `null` until the notice has been seen, and after `ai-usage telemetry off` |
| `stateFile` | string | `telemetry.json` in the state folder |
| `endpoint` | string | where events go |
| `notice` | string | the notice to show once, while usage stats are on and nobody has seen it; `null` otherwise. A front end that showed it runs `ai-usage telemetry notice --seen` |

A front end's own runs of ai-usage set `AI_USAGE_CALLER`, as the menu bar app sets it to `app`, and record nothing. Its own events go with `ai-usage telemetry record app_started`, or `ai-usage telemetry record feature_used FEATURE`, which the app uses for `popover`, `team window`, and `settings`.
