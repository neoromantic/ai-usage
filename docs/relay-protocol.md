# Relay protocol, version 1

This document specifies how ai-usage collectors publish usage snapshots to a relay and read their team back. It is meant to be enough to write a relay or a client in another language. The Go code in this repository is the reference implementation: `internal/team` holds keys, sealing, and signatures; `internal/snapshot` the document; `relay/` the HTTP API, the store, and the client. How to run the reference relay is in [relay.md](relay.md).

The key words MUST, MUST NOT, SHOULD, SHOULD NOT, and MAY are to be read as described in RFC 2119 and RFC 8174 when they appear in capitals.

Contents:

1. [Roles](#1-roles)
2. [Encodings](#2-encodings)
3. [Team key](#3-team-key)
4. [Sealed strings](#4-sealed-strings), and [projects](#41-projects)
5. [Signatures](#5-signatures)
6. [HTTP API](#6-http-api)
7. [Snapshot document](#7-snapshot-document)
8. [Storage](#8-storage)
9. [Rate limits](#9-rate-limits)
10. [Readers](#10-readers)
11. [Compatibility](#11-compatibility)
12. [Security notes](#12-security-notes)
13. [Test vectors](#13-test-vectors)

## 1. Roles

| Role | What it does |
| --- | --- |
| collector | builds a snapshot of its device, seals the private strings in it, signs it, and sends it with `PUT` |
| relay | checks each snapshot and keeps the latest one per device; returns all of a team's snapshots to a signed read |
| reader | reads the team with a signed `GET`, verifies every snapshot, and opens the sealed strings |

The reference `ai-usage` binary is both a collector and a reader: each run publishes its own snapshot, then reads the team. A scheduled run reads it only when its last read is 20 minutes old, which is every other run.

Every member of a team holds the same private key. The relay never holds it. The relay sees the public key, the signatures, the plain fields of each snapshot, and the IP addresses that connect. It cannot read sealed strings, and it cannot forge or change a snapshot without readers noticing. It can withhold or delete a snapshot, or keep serving an older one.

A device is one collector with its own state: one device id, one snapshot.

## 2. Encodings

| Name | Definition | Used for |
| --- | --- | --- |
| base64url | RFC 4648 §5 alphabet (`A–Z a–z 0–9 - _`), without `=` padding | keys, signatures, sealed strings, bodies in the team read |
| base32 | RFC 4648 §6 alphabet, without padding, in lowercase | the team fingerprint |
| Unix time | seconds since 1970-01-01T00:00:00Z, as a decimal integer | `X-Aiu-Time` |

Encoders MUST NOT add padding. The reference decoders reject padded input.

## 3. Team key

A team is one Ed25519 key pair (RFC 8032).

### 3.1 Private key

The private key is a 32-byte seed read from a cryptographically secure random source. Everything else derives from it: the Ed25519 key pair by RFC 8032 key generation (the 32-byte private key of RFC 8032 §5.1.5 is the seed), and the seal key (§4).

Whoever holds the seed can read the team's snapshots and publish into the team. It cannot be revoked; to shut someone out, a team makes a new key and moves to it.

### 3.2 Exported form

The seed is exchanged as one line:

```
aiu-team-1:<base64url(seed)>
```

That is `aiu-team-1:` followed by 43 characters. To import a key, an implementation:

1. removes leading and trailing characters that are Unicode white space (Go's `unicode.IsSpace`), U+FEFF (byte order mark), or U+200B (zero width space);
2. requires the result to start with `aiu-team-1:`;
3. decodes the rest as base64url and requires exactly 32 bytes.

Implementations SHOULD trim the same characters. Windows PowerShell puts a byte order mark in front of text it pipes to a program.

### 3.3 Public key and fingerprint

The public key is the 32-byte Ed25519 public key. It travels in `X-Aiu-Key` as base64url, 43 characters.

The fingerprint names the team in URLs and in every snapshot. It is not secret:

```
fingerprint = lowercase(base32(SHA-256(public key)[0:20]))
```

It is 32 characters and matches `^[a-z2-7]{32}$`.

## 4. Sealed strings

Strings that name a person, a machine, or a path are sealed with a key only the team has.

```
seal_key = HKDF-SHA256(IKM = seed, salt = none, info = "ai-usage seal v1", L = 32)
```

HKDF is RFC 5869. With no salt, HKDF-Extract uses 32 zero bytes. The info string is ASCII, without a terminator.

To seal a non-empty plaintext `P`, its UTF-8 bytes:

1. Take a fresh 12-byte nonce from a secure random source. A nonce MUST NOT be reused with the same key.
2. Encrypt with AES-256-GCM: key `seal_key`, that nonce, plaintext `P`, and as additional authenticated data the 32 ASCII bytes of the team fingerprint. The tag is 16 bytes.
3. The sealed string is `base64url(nonce || ciphertext || tag)`.

The empty string seals to the empty string. Nothing is encrypted, and an optional sealed field is then left out (§7.1).

A sealed string for an `n`-byte plaintext is `ceil(4 × (28 + n) / 3)` characters long. A snapshot allows at most 512 characters, so a plaintext MUST be at most 356 bytes. The reference collector shortens longer text to 300 bytes, keeping the end and putting `…` in front. A Cost's `data` (§7.4) is JSON and is never shortened: the reference collector leaves out an entry whose data would be longer.

To open a sealed string, decode it, take the first 12 bytes as the nonce, and decrypt the rest with the same additional data. A reader that cannot open a string SHOULD show a placeholder rather than drop the document; the reference reader shows `(unreadable)`.

The relay cannot tell a sealed string from any other base64url text. It checks only the characters and the length.

### 4.1 Projects

From v0.14.0 a project's usage (§7.4) is sealed with a key of its repository's, so that only the team's devices that work in the same repository can open it:

```
project_key = HKDF-SHA256(IKM = seed, salt = none, info = "ai-usage project v1\n" || repository id, L = 32)
```

The info string is ASCII `ai-usage project v1`, a line feed (0x0A), and the repository id in UTF-8. A project is sealed as a sealed string is, with `project_key` in place of `seal_key` and the same additional data, the team fingerprint. A project whose repository has no id is not sent.

The repository id is made from the url of the repository's remote `origin`, as git's config names it:

1. A url `scheme://[user@]host[:port]/path` gives its host and path; one of the scheme `file` gives none.
2. A url without `://` is `[user@]host:path`, as scp writes it, when it has a colon, no `/` or `\` before it, and a host of 2 characters or more; any other is a local folder's, and gives none.
3. The host is lowercase, without a trailing dot, and an IPv6 address without its brackets. The path is lowercase, without a query or a fragment, without the slashes it starts and ends with, and without a trailing `.git` and the slashes before it.
4. The id is the host, `/`, and the path; a url with no host or no path gives none.

So `git@github.com:acme/api.git`, `https://github.com/acme/api`, and `ssh://git@github.com:22/Acme/API` are the id `github.com/acme/api`.

A reader opens each project of another device's snapshot with the key of each repository it works in itself. A project that opens with none of them, another repository's or one a release before v0.14.0 sealed with the team key, it MUST leave unread, and MUST NOT show it, nor a placeholder for it.

## 5. Signatures

Signatures are Ed25519 (RFC 8032, pure, not prehashed), 64 bytes, sent in `X-Aiu-Signature` as base64url, 86 characters. Each request signs one of these messages:

| Request | Message |
| --- | --- |
| `PUT` a snapshot | `ai-usage snapshot v1` `\n` then the request body, byte for byte |
| `GET` the team | `ai-usage request v1` `\n` `GET` `\n` *team* `\n` `\n` *time* |
| `DELETE` a device | `ai-usage request v1` `\n` `DELETE` `\n` *team* `\n` *device* `\n` *time* |

`\n` is the single byte 0x0A. *team* is the fingerprint, *device* the device id, and *time* the value of `X-Aiu-Time` in decimal without sign or leading zeros. The device part of a team read is empty, so its message has two newlines in a row. The messages name the method, team, and device rather than the URL, so a proxy that rewrites the path does not break a signature.

The reference relay parses `X-Aiu-Time` as a signed decimal integer and builds the message from the parsed number. Clients MUST send the plain form, such as `1760000000`.

A relay MUST reject a signed `GET` or `DELETE` whose time is more than 300 seconds before or after its own clock. Exactly 300 seconds is accepted. A `PUT` carries no time; the snapshot inside it has `collected_at` (§7.3), and replays are handled in §8.2.

## 6. HTTP API

### 6.1 Base URL

A relay is named by a base URL: `http` or `https`, a host, and an optional path, with no query, no fragment, and no trailing slash. Clients append `/v1/…` to it. With the base `https://relay.example.com/aiu`, the health check is `https://relay.example.com/aiu/v1/health`.

Clients SHOULD use `https`. Over plain HTTP, snapshots are still sealed and signed, but anyone on the path sees the team fingerprint, the device ids, and the plain fields.

### 6.2 Common rules

- Every response SHOULD carry `Cache-Control: no-store`, except the price list's (§6.8). The reference relay sends it on every other response.
- A JSON response has `Content-Type: application/json`. Its body is one JSON object; the reference relay ends it with a newline.
- An error is `{"error": "<text>"}`. The text is for people. Clients MUST act on the status code, not the text.
- `{team}` MUST match the fingerprint shape and `{device}` the device id shape (§7.3). A relay answers `404` to any other value.
- A path the relay does not serve is `404`, and a served path with another method is `405`. The reference relay answers these in plain text, not JSON. It serves `HEAD` wherever it serves `GET`; a signed `HEAD` is signed as the `GET` it stands for, with `GET` in the message.

### 6.3 Headers

| Header | Sent with | Value |
| --- | --- | --- |
| `X-Aiu-Key` | `PUT`, `GET` team, `DELETE` | the team's public key in base64url; its fingerprint MUST equal `{team}` |
| `X-Aiu-Signature` | `PUT`, `GET` team, `DELETE` | the signature of the message in §5, in base64url |
| `X-Aiu-Time` | `GET` team, `DELETE` | the Unix time in seconds that the signature covers |
| `Content-Type` | `PUT` | `application/json`; the relay ignores it |

### 6.4 `GET /v1/health`

Unsigned. Answers `200`:

```json
{"ok":true,"snapshot_version":1}
```

`snapshot_version` is the document version the relay accepts.

### 6.5 `PUT /v1/teams/{team}/devices/{device}`

Stores the device's snapshot. The body is a snapshot document (§7) of at most 65536 bytes, signed as in §5. The reference relay checks in this order and answers the first failure:

1. the per-IP request limit (`429`), counted for every request the relay routes;
2. the shapes of `{team}` and `{device}` (`404`);
3. `X-Aiu-Key`: present, 32 bytes, and its fingerprint equal to `{team}` (`403`);
4. the body: read within 30 seconds (`400`) and at most 65536 bytes (`413`);
5. the signature over `ai-usage snapshot v1\n` and the body (`401`);
6. the document: strict decoding, every rule of §7, and `collected_at` at most 10 minutes ahead of the relay's clock (`422`);
7. `team` and `device` in the document equal to `{team}` and `{device}` (`422`);
8. the team's write limit (`429`);
9. the rules for replacing the stored snapshot (§8.2): the device cap (`403`), `409`, and for a new device the new-team and new-device limits (`429`).

On success it answers `200`:

```json
{"stored":true}
```

It gives the same answer when the body equals the stored one byte for byte, without writing anything.

### 6.6 `GET /v1/teams/{team}`

Reads every live snapshot of the team. Signed as in §5, with an empty device. Answers `200`:

```json
{"devices":[{"device":"d-000102030405060708090a0b","body":"eyJ2Ijox…","sig":"JeCd6_i3…","since":"2026-09-01T08:15:00Z"}]}
```

| Member | Value |
| --- | --- |
| `devices` | one entry per live record, in no particular order; `[]` when the team has none |
| `device` | the device id the record is stored under |
| `body` | the stored snapshot, byte for byte as it was sent, in base64url |
| `sig` | the signature it was sent with, in base64url |
| `since` | the record's *since* (§8.1), in UTC, in the form of §7.1 rule 8; absent from a relay before v0.4.0. A reader uses it to tell a device that was forgotten from one whose record expired (§8.3): the record lives `min(max(now − since, 7 days), 90 days)` after its last write. It is not signed, so a reader MUST NOT trust it for more than that |

Every entry is 4/3 the size of its snapshot plus about 200 bytes, about 88 KB for a full 64 KB snapshot, so a full team of 50 devices is about 4.4 MB. Clients MUST accept a response of at least 5 MB; the reference client reads up to 8 MiB.

### 6.7 `DELETE /v1/teams/{team}/devices/{device}`

Removes one device's snapshot. Signed as in §5. Answers `200` whether or not a snapshot was stored:

```json
{"deleted":true}
```

### 6.8 `GET /v1/prices`

Unsigned, and needs no store. Answers `200` with the price list built into the relay, with `Cache-Control: public, max-age=3600`:

```json
{"v":1,"updated":"2026-10-22","currency":"USD","plans":[{"provider":"claude","plan":"pro","name":"Pro","usd":20,"annual_usd":200,"source":"https://claude.com/pricing"}]}
```

| Member | Value |
| --- | --- |
| `v` | `1`, the list's version. A reader ignores a list of another version |
| `updated` | the day the prices were last checked, `YYYY-MM-DD` |
| `currency` | `USD` |
| `plans` | one entry per plan with a list price |
| `provider` | a provider of §7.2 other than `hermes` |
| `plan` | the plan as the provider's tool reports it, a plain string (§7.2). A reader matches it by a key: lower case, `+` as `plus`, and only letters and digits, so `X Premium+` and `XPremiumPlus` are one plan |
| `name` | how the plan is called, when not as `plan`: a plain string (§7.2) |
| `usd` | the price a month, billed monthly, from 0 to 100000 |
| `annual_usd` | the price a year, when the plan is billed yearly too, from 0 to 100000 |
| `was` | the ids the provider used for the same plan before, each a plain string (§7.2) whose key is not empty |
| `source` | where the price was checked; readers ignore it |

A reader ignores members it does not know, and plans of a provider it does not know. A plan of a known provider that breaks a rule of the table, such as a `plan` or `name` that is not a plain string or a price out of range, makes the reference collector ignore the whole list and keep the one it has: a list editor keeps every plan within these rules, as the oldest collector still running checks them. The reference collector asks for the list at most once a day, keeps it, and uses whichever of its built-in list and the relay's has the later `updated`, so a relay on an older release cannot take prices back. A relay before v0.10.0 answers `404`, and a collector then uses its built-in list. The reference Vercel function serves the list even when it has no store. The list holds nothing of any team.

### 6.9 Status codes

| Status | Requests | Meaning |
| --- | --- | --- |
| `200` | all | success |
| `400` | `PUT` | the body could not be read; the reference relay allows 30 seconds for it |
| `401` | `PUT`, `GET` team, `DELETE` | the signature does not verify, or `X-Aiu-Time` is missing, is not a number, or is more than 300 seconds from the relay's clock |
| `403` | `PUT`, `GET` team, `DELETE` | `X-Aiu-Key` is missing, is malformed, or does not match `{team}`; or the team already has the most devices allowed and this device is not among them |
| `404` | all | `{team}` or `{device}` is not a valid id, or the relay does not serve the path |
| `405` | all | the relay serves the path, but not with this method |
| `409` | `PUT` | the stored snapshot for this device has a later `collected_at` |
| `413` | `PUT` | the body is larger than 65536 bytes |
| `422` | `PUT` | the body is not a valid snapshot in canonical form, or it names another team or device |
| `429` | all | a rate limit; `Retry-After` gives the seconds until the window ends |
| `503` | all but `GET /v1/prices` | the store is unavailable; the reference Vercel function also answers `503` with `{"error":"relay store not configured"}` to every other request when it has no store |

A `409` means the relay holds a newer snapshot for this device id: the device's clock went back, or another machine uses the same id. The reference collector reports it and still reads the team. After any other error it keeps its newest snapshot pending, sends it on a later run, and skips the team read for that run. A snapshot holds running totals, so the newest one also covers the runs that could not reach the relay.

## 7. Snapshot document

A snapshot is a JSON object that describes one device. Numbers, provider names, plan names, and window names are plain, so the relay can check the shape. Names of people, machines, and paths are sealed.

### 7.1 Canonical form

The body MUST be in exactly the form Go's `encoding/json` writes the reference types. The reference relay decodes the body strictly, validates it, encodes the result again, and answers `422` unless the two are equal byte for byte. The form is:

1. No white space outside strings, no trailing newline, no byte order mark.
2. Members in exactly the order of the tables in §7.3 and §7.4, each at most once, with names in the exact case shown.
3. A member marked *omitted when empty* is left out when it has its empty value: `""`, `0`, no time, or no entries. It is never written as `""`, `0`, `null`, or `[]`.
4. Every other member is always present. Required arrays are `[]` when empty, never `null`.
5. Strings contain no escapes. Every character a field allows is printable ASCII other than `"` and `\`, so none is needed.
6. Integers in plain decimal: no `+`, no leading zeros, no fraction, no exponent.
7. `percent`, the only non-integer, is the shortest decimal that reads back as the same IEEE 754 double, formatted as ECMAScript's `Number::toString` does: `41`, `78.5`, `33.333333333333336`, and the exponent form only below 0.000001, such as `1e-7`. JavaScript's `JSON.stringify` writes numbers this way.
8. Times in RFC 3339 as Go's `time.RFC3339Nano` layout writes them: seconds always; a fraction only when it is not zero, with trailing zeros removed, up to 9 digits; `Z` for a zero offset, `+hh:mm` or `-hh:mm` otherwise. `2025-10-09T08:50:00Z` and `2025-10-09T08:50:00.5Z` are canonical; `2025-10-09T08:50:00.500Z` and `2025-10-09T08:50:00+00:00` are not.

Collectors SHOULD write times in UTC with `Z`. The reference relay also accepts another offset in the form above. JavaScript's `Date.prototype.toISOString` always writes three fraction digits, which is canonical only when the milliseconds do not end in 0.

The rule exists because the relay stores the signed bytes, not what it parsed. Go's decoder matches member names without regard to case and lets a repeated member overwrite an earlier one, so any other body could carry text the validator never saw.

A relay implementation MAY skip the canonical-form check. It MUST still verify the signature, check that the document names the team and device of the path, enforce the 65536-byte limit, reject members it does not know, and check every rule in §7.2 to §7.4, so that nothing but snapshots reaches its store.

### 7.2 Value types

| Type | JSON | Rule |
| --- | --- | --- |
| sealed | string | a sealed string (§4): `^[A-Za-z0-9_-]+$`, at most 512 characters |
| plain | string | `^[A-Za-z0-9 ._:+()/-]*$`, at most 40 bytes |
| provider | string | one of `claude`, `codex`, `grok`, `antigravity`, `hermes` |
| time | string | RFC 3339, in the form of §7.1 rule 8 |
| session count | integer | 0 to 16777216 (2^24) |
| token count | integer | 0 to 1125899906842624 (2^50) |

Every integer the document allows fits exactly in an IEEE 754 double, so readers in JavaScript lose nothing.

### 7.3 Document

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `v` | integer | required | `1`, the document version |
| `team` | string | required | the team fingerprint, `^[a-z2-7]{32}$`; MUST equal `{team}` |
| `device` | string | required | the device id, `^[a-z0-9][a-z0-9-]{7,63}$`; MUST equal `{device}`. The reference collector uses `d-` and 24 random hex digits, fixed for its state folder |
| `device_label` | sealed | required | the name the device goes by in the team: one set with `ai-usage name set` or `AI_USAGE_NAME`, else the host name |
| `os_user` | sealed | required | the OS user the collector runs as; a report names the device by it at its `device_label`, as `ann@mira-mbp` |
| `collector_version` | plain | required, not empty | the collector's version, such as `v1.4.2`, or `devel` for a build from source (`dev` before v0.4.0) |
| `collected_at` | time | required | when the snapshot was built. MUST NOT be `0001-01-01T00:00:00Z`; the relay rejects a time more than 10 minutes ahead of its clock |
| `last_success_at` | time | required | the last collection that succeeded; `0001-01-01T00:00:00Z` when none has |
| `last_error` | sealed | omitted when empty | the error of the last collection that failed, on one line. While the device's last release check failed and no newer release waits for its next run, the reference collector ends it with one more line: `update: ` and why, without IP addresses, in at most 160 bytes, so that the team can see why the device does not update itself. Only that line starts with a line break (`\n`), and a reader splits the text at the last `\nupdate: `. Shortened as §4 says, the text keeps its end, so that line stays whole. An older collector sends only the error, and an older reference reader shows the line break as a space. The member is the same, so readers of any version keep the snapshot |
| `last_error_at` | time | omitted when empty | when the collection that failed with `last_error` ran. MUST come only with `last_error`, MUST NOT be `0001-01-01T00:00:00Z`, and MUST NOT be more than 5 minutes after `collected_at`. Added in v0.4.0; see §11 for when a collector sends it |
| `accounts` | array of Account | required | at most 24 |
| `sources` | array of Source | required | at most 12 |
| `aliases` | array of Alias | omitted when empty | at most 48: the short names this device gave accounts, newest first. The newest one for an account, from any device in the team, names it everywhere |
| `costs` | array of Cost | omitted when empty | at most 24: what people typed on this device of what the team's subscriptions cost, newest first. Added in v0.10.0; see §11 |
| `pooled` | array of provider | omitted when empty | providers, each named once: the device's sessions of each go through BB's Account Pooler, which serves each request from one of several accounts, so the device cannot say which account spent its tokens. Added in v0.11.0; see §11 |

The body as a whole MUST be at most 65536 bytes. The reference collector fits the document as the release before each member did, oldest first. Without `cycles`, the hours, `costs`, and any account's projects past its 12 largest, it drops projects, then the oldest `days` down to 7 per account, then accounts until it fits. It then puts back the `cycles` of the accounts it kept, and drops them one at a time until the document fits: the oldest of the window with the most in the account with the most. It then puts back the hours, and drops both hour arrays of the account with the most hours while the document is too big. It then puts back the projects past the 12th of each account that kept 12, and drops the smallest of the account with the most while the document is too big. Last it puts back `costs`, and while the document is too big drops projects, then the oldest entries: no account goes for them. `pooled` goes back with the hours, and is never dropped.

### 7.4 Nested objects

**Account**: one login on one provider, as seen from this device and OS user.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `provider` | provider | required | |
| `label` | sealed | required | the account's name, such as an email address |
| `current` | boolean | required | whether it is logged in on this device now |
| `plan` | plain | omitted when empty | the plan name |
| `quota_at` | time | omitted when empty | when the windows were read; required when `windows` is not empty |
| `quota_from` | provider | omitted when empty | the provider whose account the windows belong to, when this account is assumed to bill through it (Hermes on a Codex login). MUST differ from `provider`, and MUST come only with windows |
| `windows` | array of Window | required | at most 8 |
| `sessions` | session count | required | sessions in the collector's ledger, which keeps 90 days in the reference collector |
| `tokens` | Tokens | required | tokens of those sessions |
| `last_active_at` | time | omitted when empty | the account's last activity on this device |
| `projects` | array of Project | required | at most 128, the largest first; at most 12 before v0.14.0, and from a collector before v0.14.0 (§11). From v0.14.0 only the projects whose repository has an id (§4.1) |
| `linked` | array of Linked | omitted when empty | at most 4 |
| `days` | array of token count | omitted when empty | at most 90: the account's input plus output tokens on this device per UTC day, cache left out, newest first. The first entry is the UTC day of `collected_at`, the next the day before, and so on. Trailing zeros are left out; zeros between days are written as `0` |
| `burn_days` | array of token count | omitted when empty | at most 90: the account's weighted tokens on this device per UTC day, laid out as `days` is. A weighted token weighs each kind of token by what the provider's API charges for it against input, as [json-schema.md](json-schema.md) lists. Added in v0.4.0; see §11 |
| `hours` | array of token count | omitted when empty | at most 48: the account's input plus output tokens on this device per UTC hour, cache left out, newest first. The first entry is the UTC hour of `collected_at`, the next the hour before, and so on. Trailing zeros are left out; zeros between hours are written as `0`. With it, a reader counts the device's today from its own local midnight. Added in v0.7.0; see §11 |
| `burn_hours` | array of token count | omitted when empty | at most 48: the account's weighted tokens on this device per UTC hour, laid out as `hours` is. Added in v0.7.0; see §11 |
| `recent` | array of Recent | omitted when empty | at most 8: the account's input plus output tokens on this device since each window of its reading began, for the windows whose start is known and which had not reset when the snapshot was taken |
| `cycles` | array of Cycle | omitted when empty | at most 64: the periods of the account's quota windows this device read, each with its fullest reading. Added in v0.5.0; see §11 |

**Window**: one quota window as the tool reported it.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `name` | plain | required, not empty | such as `5h`, `7d`, or `opus 7d` |
| `percent` | number | required | percent used, 0 to 1000; it may pass 100 |
| `resets_at` | time | omitted when empty | when the window resets |
| `minutes` | integer | omitted when 0 | the window's length, at most 89280 (62 days) |

**Project**: usage in one project. From v0.14.0 a project is a repository, its usage is in `path`, sealed with the repository's key (§4.1), and `sessions` and `tokens` are 0. Before, it was a working directory, its path sealed with the team key, with its counts in plain text.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `path` | sealed | required | from v0.14.0 a ProjectUsage as JSON, sealed with the repository's key; before, the directory |
| `sessions` | session count | required | 0 from v0.14.0 |
| `tokens` | Tokens | required | all 0 from v0.14.0 |

**ProjectUsage**: the account's use of the project on the device, the JSON that a project's `path` seals from v0.14.0, with short member names to keep it small. Members are omitted when 0 or empty. A reader ignores a member it does not know.

| Member | Type | Meaning |
| --- | --- | --- |
| `d` | array of token count | at most 7: the weighted tokens per UTC day, laid out as `burn_days` is |
| `m` | token count | the weighted tokens in the 30 UTC days up to the day of `collected_at` |
| `q` | token count | the weighted tokens in the 90 UTC days up to the day of `collected_at` |
| `s` | session count | the sessions with tokens in those 90 days |
| `a` | integer | when the project was last active, in Unix seconds |

**Linked**: what an account of another provider on this device spent through this account, and is assumed to have billed to it, such as Hermes on this Codex login. It is counted in the other account's tokens, not in this account's.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `provider` | provider | required | MUST differ from the account's `provider` |
| `label` | sealed | required | the other account's name |
| `sessions` | session count | required | |
| `tokens` | Tokens | required | |

**Recent**: an account's tokens on this device since one quota window began.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `window` | plain | required, not empty | the window's `name` |
| `start` | time | required | when the window's current period began: its `resets_at` minus its length. MUST NOT be `0001-01-01T00:00:00Z` |
| `tokens` | token count | required | input plus output tokens since `start`, cache left out |
| `burn` | token count | omitted when 0 | weighted tokens since `start`, as `burn_days` weighs them. Added in v0.4.0; see §11 |

**Cycle**: one period of a quota window, from one reset to the next, with the fullest reading of it this device took. The reference collector finds them in its samples of the last 90 days. A period is one `resets_at`, give or take 5 minutes, since a provider's reset time wobbles and one read from a log is rounded; a drop within it, as when a provider resets a full window early or takes usage back, does not lower it. It sends every period of a window a day long or longer, the newest 12 of a shorter one, and none read only at 0%, of a window without a reset time, of an account it does not know, or of a provider whose quota is another account's (`quota_from`). They are ordered by `window`, then newest first. A reader takes the fullest of each period across the team's documents.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `window` | plain | required, not empty | the window's `name` |
| `resets_at` | time | required | when the period was to reset. MUST NOT be `0001-01-01T00:00:00Z` |
| `percent` | number | required | its fullest reading, 0 to 1000 |
| `last_read_at` | time | required | when this device last read it. MUST NOT be `0001-01-01T00:00:00Z` or after `resets_at` |

**Alias**: a short name for an account, set on one device for the whole team.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `provider` | provider | required | the account's provider |
| `label` | sealed | required | the account's label |
| `name` | sealed | omitted when empty | the name. Without it the entry clears the name: a clearing newer than a name set on another device outranks it |
| `at` | time | required | when the name was set or cleared. MUST NOT be `0001-01-01T00:00:00Z` |

The relay cannot see a sealed name, so it cannot check it. The reference collector sets names of at most 12 display columns, with no spaces or invisible characters. Any member of the team can seal anything, so a reader SHOULD check an opened name the same way.

**Cost**: what people typed on one device of one subscription's cost. Only typed answers travel; what a tool reads of a plan is in the account's plain `plan` and its quota readings, which every reader has.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `provider` | provider | required | the subscription's provider. The reference collector sends none of `hermes` |
| `label` | sealed | required | the account's label |
| `data` | sealed | required | the answers, as compact JSON of at most 356 bytes |
| `at` | time | required | when the newest of the answers was given. MUST NOT be `0001-01-01T00:00:00Z` |

`data` opens to a JSON object with short keys. Each answer has its own time, in Unix seconds, and an answer cleared on this device is `null` with its time, so that the clearing outranks an older answer of another device:

| Key | Value |
| --- | --- |
| `p` | the price of each charge in USD, a number from 0 to 100000: a year's when `c` is `y`; or `null` |
| `pl` | the plan the price was typed for, a plain string; on another plan the price is stale and not used |
| `pt` | when `p` was given |
| `c` | how the subscription is billed: `m` monthly or `y` yearly; or `null` |
| `ct` | when `c` was given |
| `r` | a day the subscription charges, `YYYY-MM-DD`, from which the reader counts on by month or year; or `null` |
| `rt` | when `r` was given |
| `x` | when a person said the subscription was cancelled, a time of §7.2 |
| `ok` | when a person said it is still paid, a time of §7.2. Of `x` and `ok`, the later stands |

For each subscription and each answer, a reader takes the one with the latest time across the team's documents, and of two given at once, the one of the smaller device id. The relay cannot see `data`, and any member of the team can seal anything, so a reader MUST read it leniently and check each answer on its own: it leaves out an answer that is not of the form above, or is dated more than 10 minutes after the document's `collected_at`, and keeps the rest. A reader ignores keys it does not know, so a later release adds answers without a new member.

**Source**: the health of one tool's reader on this device.

| Member | Type | Presence | Rule and meaning |
| --- | --- | --- | --- |
| `provider` | provider | required | |
| `status` | string | required | one of `ok`, `partial`, `error`, `skipped` |
| `error` | sealed | omitted when empty | the reader's error |

**Tokens**: counts a tool's logs already recorded. All four members are always present.

| Member | Type | Meaning |
| --- | --- | --- |
| `input` | token count | input tokens, not counting cache reads |
| `output` | token count | output tokens |
| `cache_read` | token count | tokens read from the cache |
| `cache_write` | token count | tokens written to the cache |

The relay does not check that providers or accounts are unique, or that the counts add up.

### 7.5 Example

A snapshot signed with the test key of §13, as a release before v0.14.0 sends it: its project is a directory sealed with the team key. Its sealed strings use the fixed nonces 12 × `01`, 12 × `02`, 12 × `03`, and 12 × `04`, in document order, so that the example can be reproduced. A real collector MUST use random nonces. Indented for reading:

```json
{
  "v": 1,
  "team": "kzdvvj2umnduyauf35o36k6kw462mujv",
  "device": "d-000102030405060708090a0b",
  "device_label": "AQEBAQEBAQEBAQEBP5kbN5fasitxl9v4Xe9ioihsTqSGEvQ",
  "os_user": "AgICAgICAgICAgICd91O1uRndQ00ItS5z7aTyprSFA",
  "collector_version": "v1.4.2",
  "collected_at": "2025-10-09T08:50:00Z",
  "last_success_at": "2025-10-09T08:50:00Z",
  "accounts": [
    {
      "provider": "codex",
      "label": "AwMDAwMDAwMDAwMDSWbUxyIYwLxNem8GfO1ERleExJJSLs74N5wYzIE81w",
      "current": true,
      "plan": "plus",
      "quota_at": "2025-10-09T08:49:00Z",
      "windows": [
        {
          "name": "5h",
          "percent": 41,
          "resets_at": "2025-10-09T11:00:00Z",
          "minutes": 300
        },
        {
          "name": "7d",
          "percent": 78.5,
          "resets_at": "2025-10-11T15:00:00Z",
          "minutes": 10080
        }
      ],
      "sessions": 369,
      "tokens": {
        "input": 552000000,
        "output": 51100000,
        "cache_read": 16800000000,
        "cache_write": 0
      },
      "last_active_at": "2025-10-09T08:41:07Z",
      "projects": [
        {
          "path": "BAQEBAQEBAQEBAQEimfg7XVTY5QtTS7RChUlsXeXWFuDHpTBGypCDNK507A",
          "sessions": 212,
          "tokens": {
            "input": 301000000,
            "output": 28000000,
            "cache_read": 9600000000,
            "cache_write": 0
          }
        }
      ]
    }
  ],
  "sources": [
    {
      "provider": "claude",
      "status": "skipped"
    },
    {
      "provider": "codex",
      "status": "ok"
    }
  ]
}
```

The body as sent, 1066 bytes:

```
{"v":1,"team":"kzdvvj2umnduyauf35o36k6kw462mujv","device":"d-000102030405060708090a0b","device_label":"AQEBAQEBAQEBAQEBP5kbN5fasitxl9v4Xe9ioihsTqSGEvQ","os_user":"AgICAgICAgICAgICd91O1uRndQ00ItS5z7aTyprSFA","collector_version":"v1.4.2","collected_at":"2025-10-09T08:50:00Z","last_success_at":"2025-10-09T08:50:00Z","accounts":[{"provider":"codex","label":"AwMDAwMDAwMDAwMDSWbUxyIYwLxNem8GfO1ERleExJJSLs74N5wYzIE81w","current":true,"plan":"plus","quota_at":"2025-10-09T08:49:00Z","windows":[{"name":"5h","percent":41,"resets_at":"2025-10-09T11:00:00Z","minutes":300},{"name":"7d","percent":78.5,"resets_at":"2025-10-11T15:00:00Z","minutes":10080}],"sessions":369,"tokens":{"input":552000000,"output":51100000,"cache_read":16800000000,"cache_write":0},"last_active_at":"2025-10-09T08:41:07Z","projects":[{"path":"BAQEBAQEBAQEBAQEimfg7XVTY5QtTS7RChUlsXeXWFuDHpTBGypCDNK507A","sessions":212,"tokens":{"input":301000000,"output":28000000,"cache_read":9600000000,"cache_write":0}}]}],"sources":[{"provider":"claude","status":"skipped"},{"provider":"codex","status":"ok"}]}
```

Its `X-Aiu-Signature`:

```
JeCd6_i3EjJs6R0_pbvL3jAGaq7qcl7dKZYI1z73bgkCW_7lQcSRoYLzep6UH5IGFiKFmZUx3Ceh-Z3L5-95Bg
```

The sealed strings open to `sam-air`, `sam`, `sam@example.com`, and `~/src/garden/app`.

## 8. Storage

### 8.1 Records

A relay keeps at most one record per team and device. A record holds:

- the body, byte for byte as it was sent;
- its signature;
- *since*, when the relay first stored this device. It is kept when the record is replaced.

### 8.2 The latest snapshot per device

When a valid `PUT` arrives:

- With no live record for the device, the relay stores a new one with *since* set to now. Before that it checks the device cap and the new-team and new-device limits (§9).
- With a live record whose body equals the new body byte for byte, it answers `200` and writes nothing.
- With a live record whose `collected_at` is later than the new `collected_at`, compared as instants, it answers `409` and keeps the record. So `collected_at` never goes backwards for a device while its record lives.
- Otherwise, with the new `collected_at` equal or later, it replaces the record and keeps its *since*.

Once a record expires or is deleted, the next valid snapshot for the device is accepted whatever its time, and counts as a new device.

The reference relay counts the team's devices and then writes, which is not atomic. First writes from new devices racing each other can pass the cap by a few. Its team read still lists at most the cap, the devices with the earliest *since*, so that the read fits in one response. A device past them is turned away with `403` and its record deleted: at once after its first write when it can tell, else at its next write, which checks whenever the team is over the cap. When a first write cannot tell, because the store failed, the relay deletes the record and answers `503`.

### 8.3 Lifetime

The reference relay keeps a record, after each write, for as long as its device has been writing, but at least 7 days and at most 90:

```
ttl = min(max(now − since, 7 days), 90 days)
```

A `PUT` of an identical body writes nothing and does not extend it. A key made only to fill the store leaves its snapshots for a week, and a device that reported for a month and then went quiet is kept for a month.

A relay SHOULD keep records at least 7 days after their last write. Readers MUST NOT count on any record being there.

## 9. Rate limits

A relay SHOULD limit requests, and SHOULD answer `429` with `Retry-After` in seconds. The reference limits, from `DefaultLimits` in `relay/limits.go`:

| Limit | Value | Counted |
| --- | --- | --- |
| devices per team | 50 | live records, checked on a new device's first write, and on every write while the team is over the cap |
| requests per IP address | 2000 an hour | every request the relay routes, before any other check; IPv6 per /64 |
| writes per team | 1000 an hour | `PUT`s that pass the signature and document checks |
| new teams per IP address | 5 a day | first writes to a team with no live record; IPv6 per /48 |
| new devices per IP address | 100 a day | first writes of a device, in any team; IPv6 per /48 |

Windows are fixed and aligned to Unix time: an hour starts on the hour, and a day at 00:00 UTC. [relay.md](relay.md#limits) explains how these limits were chosen.

## 10. Readers

For each entry of a team read, a reader MUST:

1. decode `body` and `sig` from base64url;
2. verify `sig` over `ai-usage snapshot v1\n` and the body with the team's own public key;
3. decode the body strictly and check the rules of §7.2 to §7.4 (the reference reader skips only the check that `collected_at` is not in the future);
4. check that the document's `team` is its own fingerprint and its `device` is the entry's `device`.

A reader MUST drop an entry that fails any of these. When the relay lists a device more than once, a reader MUST keep only the entry with the latest `collected_at`, so that a device's tokens are not counted twice. The reference reader counts dropped entries and reports them. It also uses its own fresh snapshot in place of the relay's copy of its own device.

From a single read a reader cannot tell that the relay withheld a snapshot, deleted one, or served an older one.

## 11. Compatibility

The document version `v`, the `/v1` paths, and the signed-message prefixes are all version 1. A relay answers `422` to any other `v`.

A relay rejects a member it does not know with `422`, and the reference reader drops a document it cannot decode strictly. New members are therefore optional and omitted when empty, and they reach a team in this order:

1. The relay is updated to accept the new member.
2. Collectors start sending it.

A collector that sends a member its relay does not know gets `422`. The reference collector then keeps the snapshot pending and does not read the team either, so the device sees only itself until the relay is updated. A reader older than the member drops documents that carry it, so those devices drop out of its team view until it is updated too. A document without the member stays valid everywhere.

The members v0.4.0 added, `last_error_at`, `burn_days`, and Recent's `burn`, are sent only where every reader of the team reads them. The reference collector sends them when its last team read is of this team, at most 3 hours old, and every other device it found, or still remembers, runs v0.4.0 or later; a development build counts as new, except one that reports `dev`, as builds from source before v0.4.0 did, and one whose version has a suffix after a release before v0.4.0, such as `v0.0.0-local`. It remembers a device the read no longer finds for up to 90 days after its last report, so a laptop on an older release that sleeps for a week still holds the members back when it wakes. A device gone before the relay would have let its record expire, as `since` (§6.6) tells, was deleted, and is forgotten at once; `ai-usage team forget-device` forgets one on this device. From v0.10.2 the reference collector does not wait for a device that has reported on the same older release for 3 days or more since a read first found it there while a newer release was out: that device drops the documents with the new members until it updates. A device that stopped reporting still holds them back. This holds for every gate below. Otherwise it sends the document without them, and its team estimates their values from `days` and `recent`. When its relay answers `422` to a document with them, it sends the document without them in the same run and does not send them again for 24 hours.

`cycles`, added in v0.5.0, takes the same gate, with v0.5.0 in place of v0.4.0: the reference collector sends it only when every other device it found, or still remembers, runs v0.5.0 or later, and the gate for v0.4.0's members is open too. Otherwise it sends the document without `cycles`, and the team's readers show their own device's periods alone. When its relay answers `422` to a document with `cycles`, it sends the document without them, with v0.4.0's members when their gate is open, in the same run, and does not send `cycles` again for 24 hours. A relay before v0.5.0 answers so; the reference relay accepts `cycles` from v0.5.0, so it is deployed before collectors on v0.5.0.

`hours` and `burn_hours`, added in v0.7.0, take the same gate, with v0.7.0 in place of v0.5.0: the reference collector sends them only when every other device it found, or still remembers, runs v0.7.0 or later. Otherwise it sends the document without them, and the team's readers count today as the report's UTC day. When its relay answers `422` to a document with them, it sends the document without them, with `cycles` and v0.4.0's members when their gates are open, in the same run, and does not send the hours again for 24 hours. A relay before v0.7.0 answers so; the reference relay accepts them from v0.7.0, so it is deployed before collectors on v0.7.0. When the document is over the size limit, the reference collector fits it as a release before v0.7.0 does, then drops both hour arrays of the account with the most hours, as many accounts as it takes: a reader uses an account's hours only whole, and its `days` otherwise.

`costs`, added in v0.10.0, takes the same gate, with v0.10.0 in place of v0.7.0: the reference collector sends it only when every other device it found, or still remembers, runs v0.10.0 or later. Otherwise it sends the document without `costs`, and what people typed on a device counts on that device alone until the gate opens. When its relay answers `422` to a document with them, it sends the document without them, with the hours and older members when their gates are open, in the same run, and does not send `costs` again for 24 hours. A relay before v0.10.0 answers so; the reference relay accepts `costs` from v0.10.0, so it is deployed before collectors on v0.10.0.

The reference collector includes `antigravity` only when every device it sees or remembers supports that provider (v0.15.0 or later). If the relay answers `422`, it sends the other providers in the same run and waits 24 hours before trying Antigravity again. This leaves the local report intact. Model names from local logs stay off the wire.

More than 12 projects an account, accepted from v0.14.0, take the same gate, with v0.14.0 in place of v0.11.0: the reference collector sends them only when every other device it found, or still remembers, runs v0.14.0 or later. Otherwise it sends each account's 12 largest. When its relay answers `422` to a document with more, it sends the document with 12, with `pooled` and older members when their gates are open, in the same run, and does not send more again for 24 hours. A relay before v0.14.0 answers so; the reference relay accepts up to 128 from v0.14.0, so it is deployed before collectors on v0.14.0. Projects sealed with their repository's key (§4.1) need no gate: a reader before v0.14.0 shows no other device's projects.

`pooled`, added in v0.11.0, takes the same gate, with v0.11.0 in place of v0.10.0. Otherwise the reference collector sends the document without it, and only its own report says the device goes through the pool. When its relay answers `422` to a document with it, it sends the document without it, with `costs` and older members when their gates are open, in the same run, and does not send `pooled` again for 24 hours. The reference relay accepts it from v0.11.0, so it is deployed before collectors on v0.11.0.

One case remains: a device the team has never seen, installed with a release before v0.4.0, can read documents with the new members on its first run. It drops them, as any older reader drops a document it cannot decode, until it updates itself, within its next run, or the others' next team read closes the gate, within about half an hour. The same holds for a new device on a release before v0.5.0 and `cycles`, on one before v0.7.0 and the hours, on one before v0.10.0 and `costs`, and on one before v0.11.0 and `pooled`. The installer always installs the newest release.

## 12. Security notes

- The relay's operator sees the team fingerprint, device ids, the public key, every plain field, and the IP addresses that connect. The reference relay keeps IP addresses in rate-limit counters for up to a day; in memory, as `ai-usage relay serve` runs without KV, an expired counter is dropped within an hour after, at the next request. A function instance also remembers, in memory, the addresses it saw go over a limit, each until a minute after its window ends, at the next request.
- A captured `PUT` can be sent again. While the record lives, an identical body changes nothing and an older one gets `409`. After the record expires or is deleted, a replayed old snapshot is accepted until the device's next write.
- A captured `GET` or `DELETE` stays valid for 300 seconds either side of its time, for the same team and device. A replayed `DELETE` removes the device until its next write.
- The additional data of a sealed string binds it to the team, not to a field. Any member of the team can move a sealed string between fields; the relay cannot, since documents are signed.
- Nonces are 96 random bits, taken fresh for every sealed string.
- A project's key (§4.1) needs the team key and the repository's address. A member of the team who guesses the address of a repository another device works in, such as a public one, opens that device's use of it. The relay's operator, without the team key, opens none, but sees how many projects each account sends and how long each sealed string is.
- `costs` hold the prices, cadences, and charge days people typed, sealed. The plain `plan` names the plan, and with it the price list's price, as it already does for Codex and Grok, and for Claude from v0.10.0, which writes its tier, as `max 20x`.

## 13. Test vectors

These vectors come from a fixed, published seed. The key is made up; never use it for a real team. Every value was produced by the reference implementation and checked with the Python `cryptography` package.

| Item | Value |
| --- | --- |
| seed (hex) | `000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f` |
| exported key | `aiu-team-1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8` |
| public key (hex) | `03a107bff3ce10be1d70dd18e74bc09967e4d6309ba50d5f1ddc8664125531b8` |
| public key (base64url), `X-Aiu-Key` | `A6EHv_POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg` |
| SHA-256 of the public key (hex) | `56475aa75463474c0285df5dbf2bcab73da651358839e9b77481b2eab107708c` |
| fingerprint | `kzdvvj2umnduyauf35o36k6kw462mujv` |
| seal key (hex) | `4d5309a98ca65d2a801b1025424ec2b1e7aacd870a061e1b82e49653e2eae8e3` |

Sealing `sam` with the nonce `000102030405060708090a0b`:

| Item | Value |
| --- | --- |
| nonce, ciphertext, tag (hex) | `000102030405060708090a0b` `6095a9` `041f2830abdf7c875333db498f1ef5e9` |
| sealed string | `AAECAwQFBgcICQoLYJWpBB8oMKvffIdTM9tJjx716Q` |

Opening that string with the same key gives `sam`. Opening it with other additional data fails.

A team read at `X-Aiu-Time: 1760000000`. The message, with `\n` for 0x0A:

```
ai-usage request v1\nGET\nkzdvvj2umnduyauf35o36k6kw462mujv\n\n1760000000
```

In hex:

```
61692d757361676520726571756573742076310a4745540a6b7a6476766a32756d6e64757961756633356f33366b366b773436326d756a760a0a31373630303030303030
```

Its `X-Aiu-Signature`:

```
-wmRgGEME2TU3wuXzjaoYRX-KSjcB5f1kShasgxwWmYrb1f4zFRE1SLcXaPtHQb32D_uAtEVKpyR9tbEmyOsBA
```

A delete of the device `d-000102030405060708090a0b` at the same time signs:

```
ai-usage request v1\nDELETE\nkzdvvj2umnduyauf35o36k6kw462mujv\nd-000102030405060708090a0b\n1760000000
```

with the signature:

```
HfmtjWSA5WBJTx3wSB0uYgTpxOBASmFC-gYwqO1mo51nmZf2jCgz7DMlbkbRdtT4vqu11NRsfpG29WCqMuPRCQ
```

Sealing the ProjectUsage `{"d":[1200000],"q":1200000,"s":1}` for the repository id `github.com/acme/api` with the nonce `000102030405060708090a0b`:

| Item | Value |
| --- | --- |
| project key (hex) | `d5fd4904f7ea19a81c4a9a31b7559818c43e6b5580861458eb9ddaee1f4dfc82` |
| nonce, ciphertext, tag (hex) | `000102030405060708090a0b` `5840e2ced68b0b5255709a5ca2501368f0d18fc60d172b49f9b514b4526139efd0` `4b77bfdd7c2e101fab806b14c75371cb` |
| sealed string | `AAECAwQFBgcICQoLWEDiztaLC1JVcJpcolATaPDRj8YNFytJ-bUUtFJhOe_QS3e_3XwuEB-rgGsUx1Nxyw` |

Opening that string with the seal key, or with the key of any other repository id, fails.

The snapshot in §7.5 and its signature complete the set. A relay whose clock reads 1760000000 accepts that snapshot with `200`, and then answers the team read above with it.
