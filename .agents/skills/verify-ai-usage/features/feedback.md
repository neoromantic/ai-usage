# Feedback

## Sub-features

- `cmd/ai-usage/feedback.go`: `ai-usage feedback [--category KIND] [--contact HOW] [--agent] MESSAGE|-` posts one JSON message to the receiver, `{product, message, source, category?, version?, contact?}`, with an `Idempotency-Key` UUID, and prints the receipt id from a 2xx `{"id": …}`
- busy: a 429 is tried once, says `Not sent yet` with when, from `Retry-After`, and keeps the key
- limits: the message at most 4000 UTF-16 code units after trimming, the contact 200, checked before sending
- retries: up to three tries with the same key after a network error, 408, or 5xx; a message that got no receipt keeps its key in `feedback.json` in the state folder, by the hash of what was sent, so running the same command again is the same submission
- failures: a refusal (another 4xx) exits 1 with `feedback not sent` and forgets the key; a network error, a timeout, 408, 5xx, or a 2xx without an id exits 1 with `Delivery unconfirmed` and the key the same command sends again; never a receipt
- `ai-usage feedback agent status` shows whether agents may send; `feedback agent` alone is a usage error
- agents: `--agent` labels the message as the agent's own observation, without `thanks`, `frustration`, or `--contact`; it is printed as a draft until the person runs `ai-usage feedback agent on` at a terminal and types yes; `ai-usage feedback agent off` stops it
- a feedback run records no usage stats: `feedback` is not in `statsCommands`

## How to get to it (user POV)

`ai-usage help` (FEEDBACK), the README's Feedback section, and its mention
in JSON for agents.

## Driving it

Never send test messages to the real receiver. Point a build at a local
one, with a made-up home:

```sh
go build -ldflags "-X main.feedbackEndpoint=http://127.0.0.1:28750/api/feedback" -o /tmp/au ./cmd/ai-usage
export AI_USAGE_HOME=/tmp/au-home AI_USAGE_NO_SCHEDULE=1
/tmp/au feedback --category friction "no date filter in report"
```

## Proof

`TestFeedback*` in `cmd/ai-usage`, against a local receiver that keeps one
message per key.
