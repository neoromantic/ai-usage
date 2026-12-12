package probe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/neoromantic/ai-usage/internal/snapshot"
)

func TestAntigravityUsage(t *testing.T) {
	report := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[
		{"name":"Gemini Models","buckets":[
			{"window":"weekly","remaining_fraction":0.86,"reset_time":"2026-09-28T15:00:00Z"},
			{"window":"5h","remaining_fraction":1},
			{"window":"daily","remaining_amount":400},
			{"window":"5h","remaining_fraction":0.3,"disabled":true}]},
		{"name":"Other","buckets":[{"window":"5h","remaining_fraction":0},{"window":"weekly","remaining_fraction":null}]}
	]}}}`
	env, record := fakeEnv(t, "quota-cli", "PROBE_HELP=  usage    Show account quota usage", "PROBE_REPORT="+report)
	home := filepath.Join(env.HomeDir, ".gemini")
	if err := os.MkdirAll(filepath.Join(home, "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}
	r, err := Antigravity(t.Context(), env, home)
	want := Reading{Quota: &Quota{At: testNow, Source: "harness", Windows: []snapshot.Window{
		{Name: "7d Gemini Models", Percent: 14, Minutes: 10080, ResetsAt: ts("2026-09-28T15:00:00Z")},
		{Name: "5h Gemini Models", Percent: 0, Minutes: 300},
		{Name: "5h Other", Percent: 100, Minutes: 300},
	}}}
	if err != nil || !reflect.DeepEqual(r, want) {
		t.Fatalf("quota=%+v, account=%q, error=%v", r.Quota, r.Account, err)
	}
	runs := readRuns(t, record)
	if len(runs) != 2 || runs[1].Name != "agy" || !slices.Equal(runs[1].Args, []string{"usage", "--json"}) || runs[1].Env["AGY_CLI_DISABLE_AUTO_UPDATE"] != "true" || runs[1].Env["PATH"] != "" || runs[1].Env["BROWSER"] != os.DevNull {
		t.Fatalf("ran %+v", runs)
	}
}

func TestUsageDoesNotSendPromptsToOlderCLIs(t *testing.T) {
	for _, name := range []string{"agy", "grok"} {
		env, record := fakeEnv(t, "quota-cli", "PROBE_HELP=usage    Show session token counts")
		if name == "agy" {
			env.Environ = append(env.Environ, "PROBE_HELP=  --help    Show help")
		}
		err := env.usageJSON(t.Context(), name, nil, &struct{}{})
		if !errors.Is(err, ErrNoQuota) || len(readRuns(t, record)) != 1 {
			t.Fatalf("ran unsupported usage for %s: %v", name, err)
		}
	}
}

func TestGrokPlanAndBillingCache(t *testing.T) {
	home := grokHome(t, map[string][]string{"unified.jsonl": {authLine("2026-09-22T08:00:00Z", 12, "user-a"), billLine("2026-09-22T08:05:00Z", 12, 22, weekly)}})
	writeFile(t, filepath.Join(home, "leader.sock.daemon"), "")
	cache := t.TempDir()
	env, record := fakeEnv(t, "quota-cli", "GROK_LEADER_SOCKET=/other", "PROBE_HELP= usage  Print your plan's usage limit", "PROBE_REPORT="+`{"status":"ok","plan":"Plus","period":"weekly","usedPercent":0,"resetsAt":"2026-09-24T12:00:00Z"}`)
	r, err := Grok(t.Context(), env.Run(t.Context(), cache), home)
	if err != nil || r.Account != "user-a" || r.Plan != "Plus" || r.Quota == nil || r.Quota.Source != "harness" || !reflect.DeepEqual(r.Quota.Windows, []snapshot.Window{{Name: "7d credits", Minutes: 10080, ResetsAt: ts("2026-09-24T12:00:00Z")}}) {
		t.Fatalf("plan=%+v quota=%+v err=%v", r, r.Quota, err)
	}
	if runs := readRuns(t, record); len(runs) != 2 || runs[1].Env["GROK_HOME"] != home || runs[1].Env["GROK_LEADER_SOCKET"] != "" {
		t.Fatalf("ran %+v", runs)
	}
	env.Environ = append(env.Environ, "PROBE_REPORT="+`{"status":"ok","usedPercent":null}`)
	r, err = Grok(t.Context(), env.Run(t.Context(), cache), home)
	if err != nil || r.Quota == nil || r.Quota.Source != "log" || r.Quota.Windows[0].Percent != 22 || !r.Quota.At.Equal(*ts("2026-09-22T08:05:00Z")) {
		t.Fatalf("log=%+v err=%v", r.Quota, err)
	}
	f, err := os.OpenFile(filepath.Join(home, "logs", "unified.jsonl"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(authLine("2026-09-22T09:00:00Z", 13, "user-b") + "\n"); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Grok(t.Context(), env.Run(t.Context(), cache), home)
	if !errors.Is(err, ErrNoQuota) || r.Account != "user-b" || r.Quota != nil {
		t.Fatalf("another user's quota: %+v %v", r, err)
	}
}

func TestEachHomeIdentifiesItselfButSharesOneLiveQuotaPerAccountPerRun(t *testing.T) {
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			env, record := fakeEnv(t, provider+"-ok", "PROBE_USAGE=shows", "PROBE_VERSION=2.1.341")
			homes := []string{t.TempDir(), t.TempDir()}
			for _, h := range homes {
				if provider == "claude" {
					writeFile(t, filepath.Join(h, ".claude.json"), `{"oauthAccount":{"accountUuid":"acct-1","organizationUuid":"org-1","emailAddress":"dev@example.com"}}`)
				}
			}
			ctx := context.Background()
			for range 2 {
				runEnv := env.Run(ctx, "")
				var wg sync.WaitGroup
				for _, home := range homes {
					wg.Go(func() {
						var r Reading
						var err error
						if provider == "claude" {
							r, err = Claude(ctx, runEnv, home, "", testNow)
						} else {
							r, err = Codex(ctx, runEnv, home)
						}
						if err != nil || r.Quota == nil || r.Account != "dev@example.com" {
							t.Errorf("%s: %+v %v", provider, r, err)
						}
					})
				}
				wg.Wait()
			}
			var login, usage int
			for _, l := range recordLines(t, record) {
				if strings.Contains(l, `"account/read"`) || strings.Contains(l, `"auth","status"`) {
					login++
				}
				if strings.Contains(l, `"account/rateLimits/read"`) || strings.Contains(l, `"-p"`) {
					usage++
				}
			}
			if login != 4 || usage != 2 {
				t.Fatalf("%d identities, %d quotas", login, usage)
			}
		})
	}
}
