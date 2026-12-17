package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// receiver is a feedback receiver that keeps one message per
// Idempotency-Key, and answers with the codes it is given first.
type receiver struct {
	mu    sync.Mutex
	codes []int
	tries []string // the key of each request
	kept  map[string]feedbackPayload
}

func newReceiver(t *testing.T, codes ...int) *receiver {
	t.Helper()
	r := &receiver{codes: codes, kept: map[string]feedbackPayload{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		key := req.Header.Get("Idempotency-Key")
		r.tries = append(r.tries, key)
		if req.Method != http.MethodPost || req.Header.Get("Content-Type") != "application/json" {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		if len(r.codes) > 0 {
			code := r.codes[0]
			r.codes = r.codes[1:]
			if code != http.StatusOK {
				if code == http.StatusTooManyRequests {
					w.Header().Set("Retry-After", "600")
				}
				w.WriteHeader(code)
				io.WriteString(w, `{"error":"message is too long"}`)
				return
			}
		}
		var p feedbackPayload
		b, _ := io.ReadAll(req.Body)
		if err := json.Unmarshal(b, &p); err != nil {
			http.Error(w, `{"error":"not json"}`, http.StatusBadRequest)
			return
		}
		r.kept[key] = p
		io.WriteString(w, `{"id":"fb_`+key[:8]+`"}`)
	}))
	t.Cleanup(srv.Close)
	endpoint, wait := feedbackEndpoint, feedbackWait
	feedbackEndpoint, feedbackWait = srv.URL, 0
	t.Cleanup(func() { feedbackEndpoint, feedbackWait = endpoint, wait })
	return r
}

func (r *receiver) state() ([]string, map[string]feedbackPayload) {
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := map[string]feedbackPayload{}
	for k, v := range r.kept {
		kept[k] = v
	}
	return append([]string(nil), r.tries...), kept
}

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TestFeedbackSends: a person's message reaches the receiver with the
// product, the version, and what they typed, and nothing more; the receipt
// is printed. A release posts to the receiver's canonical address, which
// answers without a redirect.
func TestFeedbackSends(t *testing.T) {
	if feedbackEndpoint != "https://www.sergeybaus.com/api/feedback" {
		t.Fatalf("feedbackEndpoint = %q", feedbackEndpoint)
	}
	hermetic(t)
	d := newDevice(t)
	rcv := newReceiver(t)

	out := d.ok("feedback", "--category", "friction", "I wanted one week's report but found no date filter, so I exported everything and filtered it myself.")
	tries, kept := rcv.state()
	if len(tries) != 1 || !uuidV4.MatchString(tries[0]) {
		t.Fatalf("tries = %q", tries)
	}
	want := feedbackPayload{Product: "ai-usage", Source: "human", Category: "friction", Version: "devel",
		Message: "I wanted one week's report but found no date filter, so I exported everything and filtered it myself."}
	if kept[tries[0]] != want {
		t.Errorf("kept %+v, want %+v", kept[tries[0]], want)
	}
	if out != "Sent to ai-usage's maintainer. Receipt: fb_"+tries[0][:8]+"\n" {
		t.Errorf("printed %q", out)
	}

	d.ok("feedback", "thanks,", "it", "just", "works", "--contact", "ann@acme.dev")
	d.run("Read from\nstandard input.\n", "feedback", "--category=thanks", "-")
	tries, kept = rcv.state()
	if len(kept) != 3 {
		t.Fatalf("kept %d messages", len(kept))
	}
	if p := kept[tries[1]]; p.Message != "thanks, it just works" || p.Category != "" || p.Contact != "ann@acme.dev" {
		t.Errorf("second message %+v", p)
	}
	if p := kept[tries[2]]; p.Message != "Read from\nstandard input." || p.Category != "thanks" || p.Contact != "" {
		t.Errorf("third message %+v", p)
	}
}

// TestFeedbackRetries: a failed try is sent again with the same key, a run
// that gave up says it sent nothing, and the same message sent again later
// keeps its key, so the receiver keeps it once.
func TestFeedbackRetries(t *testing.T) {
	hermetic(t)
	d := newDevice(t)
	rcv := newReceiver(t, 503, 503, 503, 500)
	msg := []string{"feedback", "--category", "bug", "status said the schedule was off after an update"}

	r := d.run("", msg...)
	if r.code != 1 || r.stdout != "" || !strings.HasPrefix(r.stderr, "Delivery unconfirmed: the receiver answered 503.") || !strings.Contains(r.stderr, "Run the same command again") {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	out := d.ok(msg...)
	tries, kept := rcv.state()
	if len(tries) != 5 || len(kept) != 1 {
		t.Fatalf("tries %q, kept %d", tries, len(kept))
	}
	for _, k := range tries {
		if k != tries[0] {
			t.Fatalf("keys differ: %q", tries)
		}
	}
	if !strings.HasPrefix(out, "Sent to ai-usage's maintainer. Receipt: ") {
		t.Errorf("printed %q", out)
	}

	// Once it has a receipt, the same words are a new message.
	d.ok(msg...)
	if tries, kept = rcv.state(); len(kept) != 2 || tries[5] == tries[0] {
		t.Errorf("tries %q, kept %d", tries, len(kept))
	}
}

// TestFeedbackFailures: a refusal says the message was not sent and forgets
// its key. An answer without a receipt, or no answer, says delivery is
// unconfirmed and keeps the key, which the same command sends again. Neither
// prints a receipt.
func TestFeedbackFailures(t *testing.T) {
	hermetic(t)
	d := newDevice(t)
	rcv := newReceiver(t, 413)
	r := d.run("", "feedback", "too long")
	if r.code != 1 || r.stdout != "" || r.stderr != "ai-usage: feedback not sent: the receiver refused it (413): message is too long\n" {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	d.ok("feedback", "too long")
	if tries, _ := rcv.state(); len(tries) != 2 || tries[1] == tries[0] {
		t.Errorf("a refused message kept its key: %q", tries)
	}

	var keys []string
	noID := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		keys = append(keys, req.Header.Get("Idempotency-Key"))
		io.WriteString(w, `{}`)
	}))
	defer noID.Close()
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	for _, c := range []struct{ url, why string }{
		{noID.URL, "Delivery unconfirmed: the receiver answered 200 without a receipt."},
		{down.URL, "Delivery unconfirmed: Post "},
	} {
		feedbackEndpoint = c.url
		r = d.run("", "feedback", "hello")
		if r.code != 1 || r.stdout != "" || !strings.HasPrefix(r.stderr, c.why) {
			t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
		}
	}
	if len(keys) != 3 || keys[1] != keys[0] || keys[2] != keys[0] || !strings.Contains(r.stderr, "same key, "+keys[0]+",") {
		t.Fatalf("keys %q, stderr %s", keys, r.stderr)
	}
	rcv = newReceiver(t)
	d.ok("feedback", "hello")
	if tries, kept := rcv.state(); kept[keys[0]].Message != "hello" {
		t.Errorf("the retry went with another key: %q", tries)
	}

	// Busy: one try, nothing kept, and the same key once it may be sent.
	rcv = newReceiver(t, 429)
	r = d.run("", "feedback", "busy now")
	if r.code != 1 || r.stdout != "" || !strings.HasPrefix(r.stderr, "Not sent yet: the receiver is busy. Run the same command again, with the same words, in 10 minutes") {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	d.ok("feedback", "busy now")
	if tries, kept := rcv.state(); len(tries) != 2 || tries[1] != tries[0] || len(kept) != 1 {
		t.Errorf("busy: tries %q, kept %d", tries, len(kept))
	}

	for _, args := range [][]string{
		{"feedback", strings.Repeat("🙂", 2001)},
		{"feedback", "--contact", strings.Repeat("a", 201), "hi"},
		{"feedback"},
		{"feedback", "  "},
		{"feedback", "--category", "praise", "hi"},
		{"feedback", "--agent", "--category", "frustration", "the person is annoyed"},
		{"feedback", "--agent", "--contact", "ann@acme.dev", "no date filter"},
		{"feedback", "--verbose", "hi"},
		{"feedback", "agent"},
	} {
		if r := d.run("", args...); r.code != 2 {
			t.Errorf("%q: exit %d\nstderr: %s", args, r.code, r.stderr)
		}
	}
}

// TestFeedbackAgents: an agent's own observation is a draft until the
// person, at a terminal, lets agents send; then it goes labeled as the
// agent's, until the person turns it off.
func TestFeedbackAgents(t *testing.T) {
	hermetic(t)
	d := newDevice(t)
	rcv := newReceiver(t)
	terminal := stdinTerminal
	t.Cleanup(func() { stdinTerminal = terminal })
	msg := []string{"feedback", "--agent", "--category", "friction", "help lists no date filter for the report; I filtered the JSON myself"}

	out := d.ok(msg...)
	if !strings.HasPrefix(out, "Draft, not sent:") || !strings.Contains(out, "  friction: help lists no date filter") {
		t.Errorf("draft %q", out)
	}
	if out := d.ok("feedback", "agent", "status"); !strings.HasPrefix(out, "Agents only draft") {
		t.Errorf("status before on: %q", out)
	}
	if r := d.run("yes\n", "feedback", "agent", "on"); r.code != 1 || !strings.Contains(r.stderr, "only the person turns this on") {
		t.Errorf("agent on without a terminal: exit %d, %s", r.code, r.stderr)
	}
	stdinTerminal = func(io.Reader) bool { return true }
	if r := d.run("no\n", "feedback", "agent", "on"); r.code != 0 || !strings.Contains(r.stdout, "Nothing changed.") {
		t.Errorf("declined: %+v", r)
	}
	if tries, _ := rcv.state(); len(tries) != 0 {
		t.Fatalf("sent before it was allowed: %q", tries)
	}

	if r := d.run("yes\n", "feedback", "agent", "on"); r.code != 0 || !strings.Contains(r.stdout, "Agents may send") {
		t.Fatalf("allowed: %+v", r)
	}
	if out := d.ok("feedback", "agent", "status"); !strings.HasPrefix(out, "Agents may send") {
		t.Errorf("status %q", out)
	}
	d.ok(msg...)
	tries, kept := rcv.state()
	if p := kept[tries[0]]; len(tries) != 1 || p.Source != "agent" || p.Category != "friction" || p.Contact != "" {
		t.Errorf("tries %q, kept %+v", tries, p)
	}

	d.ok("feedback", "agent", "off")
	if out := d.ok(msg...); !strings.HasPrefix(out, "Draft, not sent:") {
		t.Errorf("after off: %q", out)
	}
	if tries, _ := rcv.state(); len(tries) != 1 {
		t.Errorf("sent after off: %q", tries)
	}
}
