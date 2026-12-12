package probe

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/neoromantic/ai-usage/internal/snapshot"
)

// Older CLIs may treat an unknown subcommand as a prompt. Check the
// advertised command before invoking it. Never send conversational input,
// pass a print flag, or include the command's output in an error.
func (e Env) usageJSON(ctx context.Context, name string, set []string, result any) error {
	bin, ok := e.find(name)
	if !ok {
		return &NoQuotaError{Msg: name + " binary not found"}
	}
	ctx, cancel := context.WithTimeout(ctx, e.timeout())
	defer cancel()
	cmd := e.command(ctx, bin, set, "--help")
	var help firstBytes
	cmd.Stdout, cmd.Stderr = &help, &help
	supported := false
	if cmd.Run() == nil {
		for line := range strings.Lines(help.String()) {
			fields := strings.Fields(line)
			if len(fields) > 1 && fields[0] == "usage" && (name != "grok" || strings.Contains(line, "plan")) {
				supported = true
				break
			}
		}
	}
	if !supported {
		return &NoQuotaError{Msg: name + " does not advertise plan usage"}
	}
	cmd = e.command(ctx, bin, set, "usage", "--json")
	if name == "agy" {
		// agy is a standalone binary. A signed-out probe must not find
		// open or xdg-open and launch an interactive browser login.
		cmd.Env = append(cmd.Env, "PATH=", "BROWSER="+os.DevNull)
	}
	var out firstBytes
	cmd.Stdout = &out
	if cmd.Run() != nil || json.Unmarshal(out.head, result) != nil {
		return errors.New(name + " usage: no readable quota")
	}
	return nil
}

// Antigravity reports remaining fractions for groups of models. Neither
// remaining credits alone nor the zero turn counts in the envelope say
// anything about the percentage used. The command gives no account name.
func Antigravity(ctx context.Context, env Env, home string) (Reading, error) {
	if !samePath(home, DefaultHome(env.HomeDir, "antigravity")) {
		return Reading{}, &NoQuotaError{Msg: "agy reports only its default home's quota"}
	}
	if info, err := os.Stat(filepath.Join(home, "antigravity-cli")); err != nil || !info.IsDir() {
		return Reading{}, &NoQuotaError{Msg: "agy CLI home not found"}
	}
	var reply struct {
		Status  string
		Command struct {
			Name string
			Data struct {
				Groups []struct {
					Name    string
					Buckets []struct {
						Window    string
						Disabled  bool
						Remaining *float64 `json:"remaining_fraction"`
						Reset     string   `json:"reset_time"`
					}
				}
			}
		}
	}
	if err := env.usageJSON(ctx, "agy", []string{"AGY_CLI_DISABLE_AUTO_UPDATE", "true"}, &reply); err != nil {
		return Reading{}, err
	}
	if reply.Status != "SUCCESS" || reply.Command.Name != "usage" {
		return Reading{}, errors.New("agy usage: no quota report")
	}
	var windows []snapshot.Window
	for _, group := range reply.Command.Data.Groups {
		for _, bucket := range group.Buckets {
			f := bucket.Remaining
			if bucket.Disabled || f == nil || *f < 0 || *f > 1 {
				continue
			}
			w := snapshot.Window{Name: bucket.Window, Percent: math.Round((1-*f)*1e8) / 1e6, ResetsAt: parseTime(bucket.Reset)}
			switch bucket.Window {
			case "weekly":
				w.Name, w.Minutes = "7d", 10080
			case "5h":
				w.Minutes = 300
			}
			w.Name = snapshot.PlainLabel(strings.TrimSpace(w.Name + " " + group.Name))
			if w.Name != "" {
				windows = append(windows, w)
			}
		}
	}
	if len(windows) == 0 {
		return Reading{}, &NoQuotaError{Msg: "agy reported no quota percentages"}
	}
	return Reading{Quota: &Quota{At: env.now(), Source: "harness", Windows: windows}}, nil
}
