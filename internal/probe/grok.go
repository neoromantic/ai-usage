package probe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/neoromantic/ai-usage/internal/logs"
	"github.com/neoromantic/ai-usage/internal/snapshot"
)

// Grok's daemon can report the current plan. The log still names the
// account and holds the last dated reading when the daemon is unavailable.
func Grok(ctx context.Context, env Env, home string) (Reading, error) {
	var dir string
	if env.run != nil {
		dir = env.run.cacheDir
	}
	r, err := grokLog(home, dir)
	if r.Account == "" {
		return r, err
	}
	if runtime.GOOS != "windows" {
		_, daemonErr := os.Stat(filepath.Join(home, "leader.sock.daemon"))
		_, leaderErr := os.Stat(filepath.Join(home, "leader.sock"))
		if daemonErr != nil && leaderErr != nil {
			return r, err
		}
	}
	fresh, readErr := env.readQuota("grok:"+r.Account, func() (Reading, error) {
		var reply struct {
			Status, Plan, Period, ResetsAt string
			UsedPercent                    *float64
			PartialFailure                 any
		}
		set := []string{"GROK_HOME", home, "GROK_LEADER_SOCKET", ""}
		if e := env.usageJSON(ctx, "grok", set, &reply); e != nil {
			return Reading{}, e
		}
		if reply.Status != "ok" || reply.PartialFailure != nil || reply.UsedPercent == nil || *reply.UsedPercent < 0 {
			return Reading{}, &NoQuotaError{Msg: "grok reported no plan percentage"}
		}
		w := snapshot.Window{Name: "credits", Percent: *reply.UsedPercent, ResetsAt: parseTime(reply.ResetsAt)}
		switch strings.ToLower(reply.Period) {
		case "weekly":
			w.Name, w.Minutes = "7d credits", 10080
		case "monthly":
			w.Name = "month credits"
		}
		return Reading{Account: r.Account, Plan: reply.Plan, Quota: &Quota{At: env.now(), Source: "harness", Windows: []snapshot.Window{w}}}, nil
	})
	if readErr == nil {
		return fresh, nil
	}
	if r.Quota == nil {
		return r, readErr
	}
	return r, nil
}

func grokLog(home, dir string) (Reading, error) {
	files, _ := filepath.Glob(filepath.Join(home, "logs", "unified*.jsonl"))
	if len(files) == 0 {
		return Reading{}, errors.New("grok log not found; account unknown")
	}
	key := sha256.Sum256([]byte(home))
	cache := logs.LoadLogCache[grokScan](dir, fmt.Sprintf("grok-billing-%x", key[:8]), 1)

	var st grokScan
	var readErr error
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			readErr = err
			continue
		}
		var part grokScan
		_, err = cache.Read(f, info, &part, func(r io.Reader) (int64, error) {
			_, tail, err := logs.ScanLines(r, maxGrokLine, part.add, true)
			return tail, err
		})
		if err != nil {
			readErr = err
			continue
		}
		st.Auths = append(st.Auths, part.Auths...)
		st.Billings = append(st.Billings, part.Billings...)
	}
	_ = cache.Save()
	r := Reading{Account: st.newestUser(func(grokAuth) bool { return true })}
	if r.Account == "" {
		if readErr != nil {
			return r, errors.New("grok log: " + shortErr(readErr))
		}
		return r, errors.New("grok log names no signed-in user; account unknown")
	}
	b := st.billingFor(r.Account)
	if b == nil {
		return r, &NoQuotaError{Msg: GrokNoCredits}
	}
	r.Plan, r.Quota = b.Plan, b.Quota
	return r, nil
}

// GrokNoCredits is why a Grok user has no quota reading: its log has no
// credit usage for the user yet.
const GrokNoCredits = "grok has logged no credit usage yet"

type grokAuth struct {
	At   time.Time
	PID  int
	User string
}

type grokBilling struct {
	PID   int
	Plan  string
	Quota *Quota
}

// grokScan keeps both kinds of line from every file and pairs them only
// after all files are read, so rotated files can come in any order.
type grokScan struct {
	Auths    []grokAuth
	Billings []*grokBilling
}

type grokLogLine struct {
	TS  time.Time       `json:"ts"`
	PID int             `json:"pid"`
	Msg string          `json:"msg"`
	Ctx json.RawMessage `json:"ctx"`
}

// maxGrokLine bounds the lines kept. The two kinds decoded are far shorter;
// a longer line is read squeezed, or skipped when it is still longer, instead
// of ending the scan before the newest ones.
const maxGrokLine = 1 << 20

func (s *grokScan) add(line []byte) {
	isUser := bytes.Contains(line, []byte(`"auth init user_info check"`))
	isBilling := bytes.Contains(line, []byte(`"billing: fetched credits config"`))
	if !isUser && !isBilling {
		return
	}
	var row grokLogLine
	if json.Unmarshal(line, &row) != nil {
		return
	}
	switch row.Msg {
	case "auth init user_info check":
		var c struct {
			UserID string `json:"user_id"`
		}
		if json.Unmarshal(row.Ctx, &c) != nil || c.UserID == "" {
			return
		}
		s.Auths = append(s.Auths, grokAuth{At: row.TS.UTC(), PID: row.PID, User: c.UserID})
	case "billing: fetched credits config":
		if b := grokBillingLine(row); b != nil {
			s.Billings = append(s.Billings, b)
		}
	}
}

// newestUser is the user of the newest sign-in line that keep accepts.
func (s *grokScan) newestUser(keep func(grokAuth) bool) string {
	var best *grokAuth
	for i := range s.Auths {
		if a := &s.Auths[i]; keep(*a) && (best == nil || !a.At.Before(best.At)) {
			best = a
		}
	}
	if best == nil {
		return ""
	}
	return best.User
}

// billingFor is the newest billing line not known to belong to someone else.
// Another user's process can refresh billing after this user signed in; its
// line must not hide this user's older one. A line whose process has no
// sign-in left in the log is taken as this user's.
func (s *grokScan) billingFor(user string) *grokBilling {
	var best *grokBilling
	for _, b := range s.Billings {
		if owner := s.ownerOf(b); owner != "" && owner != user {
			continue
		}
		if best == nil || !b.Quota.At.Before(best.Quota.At) {
			best = b
		}
	}
	return best
}

// ownerOf is the user the same process signed in as last before the billing
// line. PIDs are reused, so a sign-in after the line does not count.
func (s *grokScan) ownerOf(b *grokBilling) string {
	return s.newestUser(func(a grokAuth) bool {
		return a.PID == b.PID && !a.At.After(b.Quota.At)
	})
}

func grokBillingLine(row grokLogLine) *grokBilling {
	var c struct {
		Config struct {
			CreditUsagePercent *float64 `json:"creditUsagePercent"`
			CurrentPeriod      *struct {
				Type  string `json:"type"`
				Start string `json:"start"`
				End   string `json:"end"`
			} `json:"currentPeriod"`
			BillingPeriodStart string `json:"billingPeriodStart"`
			BillingPeriodEnd   string `json:"billingPeriodEnd"`
		} `json:"config"`
		SubscriptionTier string `json:"subscriptionTier"`
	}
	if json.Unmarshal(row.Ctx, &c) != nil || c.Config.CreditUsagePercent == nil || row.TS.IsZero() {
		return nil
	}
	start, end := c.Config.BillingPeriodStart, c.Config.BillingPeriodEnd
	kind := ""
	if p := c.Config.CurrentPeriod; p != nil {
		start, end, kind = p.Start, p.End, p.Type
	}
	w := snapshot.Window{Percent: *c.Config.CreditUsagePercent, ResetsAt: parseTime(end)}
	if s, e := parseTime(start), w.ResetsAt; s != nil && e != nil && e.After(*s) {
		w.Minutes = int(e.Sub(*s).Round(time.Hour).Minutes())
	}
	switch {
	case strings.Contains(kind, "WEEKLY"):
		w.Name = "7d credits"
	case strings.Contains(kind, "MONTHLY"):
		w.Name = "month credits"
	case w.Minutes > 0:
		w.Name = snapshot.DurationName(w.Minutes) + " credits"
	default:
		w.Name = "credits"
	}
	return &grokBilling{
		PID:   row.PID,
		Plan:  c.SubscriptionTier,
		Quota: &Quota{At: row.TS.UTC(), Source: "log", Windows: []snapshot.Window{w}},
	}
}
