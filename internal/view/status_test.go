package view

import (
	"strings"
	"testing"
	"time"

	"github.com/neoromantic/ai-usage/internal/state"
)

// TestStatusUpdateLine: a release installed by hand that is newer than the
// last update check saw is the newest release, not an older one.
func TestStatusUpdateLine(t *testing.T) {
	for _, tc := range []struct{ latest, want string }{
		{"v1.2.3", "v1.2.3 is the newest release"},
		{"v1.2.0", "v1.2.3 is the newest release"},
		{"v1.4.0", "newest release v1.4.0"},
	} {
		st := emptyState()
		st.Update = state.Update{Latest: tc.latest}
		f := newFixture(t, st)
		status := StatusText(Build(f.in), "", Options{Width: 100, Loc: time.UTC})
		if !strings.Contains(status, tc.want) {
			t.Fatalf("latest %s: status lacks %q:\n%s", tc.latest, tc.want, status)
		}
	}
}

func TestCollectorSection(t *testing.T) {
	st := emptyState()
	st.LastError, st.LastErrorAt = "claude: 2 malformed lines", now.Add(-time.Hour)
	st.Relay = state.Relay{LastPushAt: now.Add(-20 * time.Minute), LastPullAt: now.Add(-20 * time.Minute), Pending: true, LastError: "relay unreachable: refused"}
	st.Schedule = state.Schedule{Registered: false, Error: "crontab: permission denied"}
	st.Update = state.Update{Latest: "v1.3.0", Installed: "v1.3.0"}
	st.Sources["grok"] = state.Source{Status: "skipped"}
	st.Sources["claude"] = state.Source{Status: "partial", Error: "2 malformed lines"}
	f := newFixture(t, st)
	r := Build(f.in)
	c := r.Collector
	if c.Team != f.key.Fingerprint() || c.Device != "d-this-device" || c.Version != "v1.2.3" || !c.Relay.Pending {
		t.Fatalf("collector = %+v", c)
	}
	if c.Update.Staged == nil || *c.Update.Staged != "v1.3.0" {
		t.Fatalf("staged = %v", c.Update.Staged)
	}
	// This device is on an older release than the one its check saw, and a
	// harness of it and its relay fail.
	if len(r.Attention) != 3 || r.Attention[0].Kind != AttentionError || r.Attention[0].Message != "claude: 2 malformed lines" ||
		r.Attention[1].Kind != AttentionError || r.Attention[1].Message != "relay unreachable: refused" || r.Attention[2].Kind != AttentionOld {
		t.Fatalf("attention = %+v", r.Attention)
	}
	status := StatusText(r, "", Options{Width: 80, Loc: time.UTC})
	if want := "\n✕ 3 problems: relay failing, not scheduled, claude partial\n"; !strings.Contains(status, want) {
		t.Fatalf("status lacks %q:\n%s", want, status)
	}

	// An error saved without its time says no time, not "never".
	f.in.State.LastErrorAt = time.Time{}
	if status := StatusText(Build(f.in), "", Options{Width: 80, Loc: time.UTC}); !strings.Contains(status, "\nlast error      claude: 2 malformed lines\n") {
		t.Fatalf("an error without its time:\n%s", status)
	}
	f.in.State.LastErrorAt = now.Add(-time.Hour)

	// After `schedule remove`, status still says how to register again.
	saved := f.in.State.Schedule.Error
	f.in.State.Schedule.Error = "removed by `ai-usage schedule remove`"
	if status := StatusText(Build(f.in), "", Options{Width: 80, Loc: time.UTC}); !strings.Contains(status, "register: ai-usage schedule install") {
		t.Fatalf("status after schedule remove lacks the register hint:\n%s", status)
	}
	f.in.State.Schedule.Error = saved

	// Once the new version runs, the staged note goes away.
	f.in.Version = "v1.3.0"
	if r := Build(f.in); r.Collector.Update.Staged != nil {
		t.Fatalf("staged after it ran: %v", r.Collector.Update.Staged)
	}
}

// The report says how this copy updates: by itself, or by brew, with the
// command that runs it.
func TestUpdateMethod(t *testing.T) {
	st := emptyState()
	st.Update = state.Update{Latest: "v1.4.0"}
	f := newFixture(t, st)
	r := Build(f.in)
	if u := r.Collector.Update; u.Method != MethodSelf || u.Command != nil {
		t.Fatalf("a copy that updates itself: method %q, command %v", u.Method, u.Command)
	}
	if status := StatusText(r, "", Options{Width: 100, Loc: time.UTC}); !strings.Contains(status, "newest release v1.4.0") || strings.Contains(status, "brew") {
		t.Fatalf("status of a copy that updates itself:\n%s", status)
	}

	f.in.Homebrew, f.in.BrewCommand = true, "brew upgrade neoromantic/tap/ai-usage"
	r = Build(f.in)
	if u := r.Collector.Update; u.Method != MethodHomebrew || u.Command == nil || *u.Command != f.in.BrewCommand {
		t.Fatalf("a Homebrew copy: method %q, command %v", u.Method, u.Command)
	}
	status := StatusText(r, "", Options{Width: 120, Loc: time.UTC})
	if want := "v1.4.0 is out; run brew upgrade neoromantic/tap/ai-usage or ai-usage update"; !strings.Contains(status, want) {
		t.Fatalf("status lacks %q:\n%s", want, status)
	}
	// Root gets no command: Homebrew installs are per-user.
	f.in.BrewCommand = ""
	if u := Build(f.in).Collector.Update; u.Method != MethodHomebrew || u.Command != nil {
		t.Fatalf("a Homebrew copy run as root: method %q, command %v", u.Method, u.Command)
	}
}

// A schedule that runs although another copy of ai-usage is installed says
// to remove that copy.
func TestStatusScheduleOfTwoCopies(t *testing.T) {
	st := emptyState()
	msg := "another ai-usage at /Users/ann/.local/bin/ai-usage also runs; remove it: rm /Users/ann/.local/bin/ai-usage"
	st.Schedule = state.Schedule{Registered: true, Error: msg}
	status := StatusText(Build(newFixture(t, st).in), "", Options{Width: 160, Loc: time.UTC})
	if !strings.Contains(status, "registered with the system scheduler") || !strings.Contains(status, msg) || strings.Contains(status, "register: ") {
		t.Fatalf("status:\n%s", status)
	}
}
