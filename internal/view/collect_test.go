package view

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/neoromantic/ai-usage/internal/collect"
	"github.com/neoromantic/ai-usage/internal/logs"
	"github.com/neoromantic/ai-usage/internal/probe"
	"github.com/neoromantic/ai-usage/internal/snapshot"
	"github.com/neoromantic/ai-usage/internal/state"
)

// Two independent ledgers see the same files, clock and account changes.
// One parses every log in full on every run, the other uses the normal cache.
func TestCollectCachedAndFullReportsAgree(t *testing.T) {
	home := t.TempDir()
	at := now
	account := "first"
	o := collect.Options{Dir: state.Dir(t.TempDir()), Version: "v1.2.3", UserHome: home, Hostname: "tablet", OSUser: "ann",
		Now: func() time.Time { return at }, Getenv: func(string) string { return "" },
		Probe:   probe.Env{Environ: []string{}, LookPath: func(string) (string, error) { return "", exec.ErrNotFound }},
		PoolUse: func(context.Context) map[string]time.Time { return nil },
		Ask: func(_ context.Context, p, h string, _ time.Time) (probe.Reading, error) {
			if p == "antigravity" {
				return probe.Reading{Quota: &probe.Quota{At: at, Source: "harness", Windows: []snapshot.Window{win("7d Gemini", 42, at.Add(24*time.Hour))}}}, nil
			}
			return probe.Reading{Account: account}, nil
		}}
	full := o
	full.Dir = state.Dir(t.TempDir())
	full.ReadLogs = logs.ReadHomes
	run := func(opts collect.Options) Report {
		t.Helper()
		res, err := collect.Run(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if res.State.LastError != "" {
			t.Fatal(res.State.LastError)
		}
		return Build(Input{Config: res.Config, State: res.State, Key: res.Key, Doc: res.Doc, Team: res.Team, Folders: res.Repos.Folders, Repos: res.Repos.IDs, Version: o.Version, Now: at, Loc: time.UTC, Hostname: o.Hostname, OSUser: o.OSUser})
	}
	check := func(input, output, second int64) {
		t.Helper()
		got, want := run(o), run(full)
		if !reflect.DeepEqual(got.Providers, want.Providers) || !reflect.DeepEqual(got.Projects, want.Projects) {
			t.Fatalf("%v: cached providers %+v, full %+v", at, got.Providers, want.Providers)
		}
		a := findAccount(t, got, "codex", "first")
		if a.Tokens != (snapshot.Tokens{Input: input, Output: output}) || a.Quota == nil || a.Quota.Windows[0].Percent != 35 {
			t.Fatalf("%v: first account %+v", at, a)
		}
		if account == "second" {
			b := findAccount(t, got, "codex", "second")
			if b.Tokens != (snapshot.Tokens{Input: second, Output: second / 10}) || b.Quota != nil {
				t.Fatalf("second account: %+v", b)
			}
		}
		agy := findAccount(t, got, "antigravity", collect.UnknownAccount)
		if agy.Tokens != (snapshot.Tokens{Input: 9, Output: 4, CacheRead: 31}) || agy.Quota == nil || agy.Quota.Windows[0].Percent != 42 || agy.Plan != nil {
			t.Fatalf("Antigravity: %+v", agy)
		}
		for _, p := range got.Providers {
			if p.Provider == "codex" && !reflect.DeepEqual(p.Models, []string{"gpt-test"}) {
				t.Fatalf("models=%q", p.Models)
			}
		}
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".gemini", "antigravity-cli", "brain", "thread", ".system_generated", "logs", "transcript_full.jsonl"),
		`{"type":"PLANNER_RESPONSE","status":"DONE","step_index":1,"model":"flash","created_at":"2026-09-01T11:00:00Z","input_tokens":9,"output_tokens":4,"cache_read_tokens":31}`+"\n")
	const id = "019a0000-0000-7000-8000-000000000001"
	name := "rollout-" + id + ".jsonl"
	file := filepath.Join(home, ".codex", "sessions", name)
	const meta = `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"/work/example"}}
{"type":"turn_context","payload":{"model":"gpt-test"}}
{"type":"event_msg","timestamp":"2026-09-01T11:01:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":35,"window_minutes":300}}}}
`
	event := func(t time.Time, total, last int) string {
		return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"output_tokens":%d},"last_token_usage":{"input_tokens":%d,"output_tokens":%d}}}}`+"\n", t.Format(time.RFC3339), total, total/10, last, last/10)
	}
	old := event(now.Add(-state.Retention+2*time.Hour), 10, 10)
	start := meta + old + event(now.Add(-time.Hour), 110, 100)
	write(file, start)
	check(110, 11, 0)
	at = at.Add(15 * time.Minute)
	check(110, 11, 0)
	inc := event(at, 140, 30)
	appendPart := func(part string) {
		t.Helper()
		f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.WriteString(part); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		if err = os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	appendPart(inc[:55])
	at = at.Add(15 * time.Minute)
	check(110, 11, 0)
	appendPart(inc[55:])
	at = at.Add(15 * time.Minute)
	check(140, 14, 0)
	archive := filepath.Join(home, ".codex", "archived_sessions", name)
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(file, archive); err != nil {
		t.Fatal(err)
	}
	file = archive
	at = at.Add(15 * time.Minute)
	check(140, 14, 0)
	write(file, start)
	at = at.Add(15 * time.Minute)
	check(110, 11, 0)
	write(file+".new", meta+old+event(now.Add(-time.Hour), 210, 200))
	if err := os.Rename(file+".new", file); err != nil {
		t.Fatal(err)
	}
	at = at.Add(15 * time.Minute)
	check(210, 21, 0)
	account = "second"
	at = at.Add(15 * time.Minute)
	check(210, 21, 0)
	appendPart(event(at, 260, 50))
	at = at.Add(15 * time.Minute)
	check(210, 21, 50)
	at = now.Add(3 * time.Hour)
	check(210, 21, 50)
	at = at.Add(15 * time.Minute)
	check(200, 20, 50)
}
