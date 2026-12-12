// Package probe asks an installed harness who is logged in and how full its
// quota windows are.
//
// It runs only one-shot commands that print identity or quota, and reads only
// files where the harness already cached that answer, and in Claude Code's
// settings, whether they turn off the traffic its usage read needs. It never
// opens a credential file, never starts a conversation, and never runs a
// login, logout, or token-refresh command. Claude Code, asked for the usage of a
// home used in the last hour, renews its own expired login on the way, as
// any of its sessions does.
package probe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/neoromantic/ai-usage/internal/snapshot"
)

// Reading is what a harness reported. An empty Account means it did not say.
// A nil Quota means there is no reading; nothing is invented.
type Reading struct {
	Account string
	Plan    string
	Quota   *Quota
	// Billing is who bills the subscription, as Claude Code's
	// billingType names it, and SubscribedAt when its config says the
	// subscription began, zero when it does not say. Neither leaves this
	// device.
	Billing      string
	SubscribedAt time.Time
}

// Quota is a set of windows observed at one moment.
type Quota struct {
	At      time.Time
	Source  string // "harness", "cache", "log", or "rejection"
	Windows []snapshot.Window
}

// ErrNotLoggedIn is the error of a harness that answered that nobody is
// logged in. It is not used for a harness that did not answer, whether it
// timed out, is missing, or printed something unreadable. collect tells the
// two apart with errors.Is: the first ends the current login, the second
// keeps it.
var ErrNotLoggedIn = errors.New("not logged in")

func notLoggedIn(harness string) error { return fmt.Errorf("%s: %w", harness, ErrNotLoggedIn) }

// ErrNoQuota is the error of a harness that answered who is logged in but
// cannot give a new quota reading for a reason of its own: the one installed
// is too old to read or cache the usage, its settings turn off the traffic
// the read needs, or, for Grok, its log has no credit usage yet. Its tokens
// are read all the same, so collect keeps it apart from a failure with
// errors.Is. It is never joined with another problem.
var ErrNoQuota = errors.New("no quota reading")

// NoQuotaError is an ErrNoQuota with its reason in Msg, and the harness it
// is about, where known: its binary, version, and install kind, such as
// "Homebrew". collect compares that version with the one the home's
// sessions ran, to say which install to update.
type NoQuotaError struct {
	Msg, Path, Version, Kind string
}

func (e *NoQuotaError) Error() string { return e.Msg }

func (e *NoQuotaError) Is(target error) bool { return target == ErrNoQuota }

// joinErrors joins a probe's problems into one error whose message is the
// messages in order, separated by "; ", and whose chain keeps each of them,
// so errors.Is still finds ErrNotLoggedIn among them.
func joinErrors(errs []error) error {
	switch len(errs) {
	case 0:
		return nil
	case 1:
		return errs[0]
	}
	return joinedErrors(errs)
}

type joinedErrors []error

func (j joinedErrors) Error() string {
	msgs := make([]string, len(j))
	for i, err := range j {
		msgs[i] = err.Error()
	}
	return strings.Join(msgs, "; ")
}

func (j joinedErrors) Unwrap() []error { return j }

// Env is how probes reach the outside world. Tests replace it. A zero
// Command, LookPath, Environ, Now or Timeout means the real thing.
type Env struct {
	run *run
	// Command builds a command. It defaults to exec.CommandContext.
	Command func(ctx context.Context, name string, args ...string) *exec.Cmd
	// LookPath finds a harness binary.
	LookPath func(string) (string, error)
	// Environ is the environment passed to harness commands.
	Environ []string
	// HomeDir is the OS user's home, used to tell a default harness home.
	HomeDir string
	// SystemBinDirs are tried after PATH and the per-user install places.
	// DefaultEnv fills them; a test's Env leaves them empty so a harness
	// installed on the machine running it stays out of reach.
	SystemBinDirs []string
	// AppDirs are where desktop apps are installed, such as /Applications
	// on macOS, for a harness an app bundles. DefaultEnv fills them; a
	// test's Env leaves them empty.
	AppDirs []string
	// ClaudeManaged are the files where an organization sets Claude Code's
	// settings for the whole machine, each with a managed-settings.d
	// folder beside it. DefaultEnv fills them; a test's Env leaves them
	// empty.
	ClaudeManaged []string
	Now           func() time.Time
	Timeout       time.Duration
	// rateTimeout bounds Codex's rateLimits/read, which asks OpenAI, apart
	// from Timeout's start of the conversation, and retryDelay is the pause
	// before its one retry. Zero means 15s and a second. Tests shorten them.
	rateTimeout, retryDelay time.Duration
}

// DefaultEnv is the real environment.
func DefaultEnv() Env {
	home, _ := os.UserHomeDir()
	return Env{
		Environ:       os.Environ(),
		HomeDir:       home,
		SystemBinDirs: systemBinDirs(),
		AppDirs:       appDirs(),
		ClaudeManaged: claudeManaged(runtime.GOOS),
	}
}

// DefaultHome is the home a harness uses when nothing names another, such as
// ~/.codex, or "" when the user's home is unknown.
func DefaultHome(userHome, provider string) string {
	if userHome == "" {
		return ""
	}
	if provider == "antigravity" {
		return filepath.Join(userHome, ".gemini")
	}
	return filepath.Join(userHome, "."+provider)
}

func (e Env) now() time.Time {
	if e.Now == nil {
		return time.Now().UTC()
	}
	return e.Now().UTC()
}

// command builds a harness command. It starts in the user's home, as it does
// under the system scheduler, because Claude Code applies the settings of the
// project it starts in, and those can point it at another provider and so
// another account. It runs in a process group of its own, so that a timeout
// also stops whatever a wrapper script started. Its environment is
// harnessEnv's for set, with PATH as pathFor extends it.
func (e Env) command(ctx context.Context, bin string, set []string, args ...string) *exec.Cmd {
	var cmd *exec.Cmd
	if e.Command == nil {
		cmd = exec.CommandContext(ctx, bin, args...)
	} else {
		cmd = e.Command(ctx, bin, args...)
	}
	cmd.Dir = e.HomeDir
	ownGroup(cmd)
	cmd.Env = e.pathFor(e.harnessEnv(set...), bin)
	// A child the CLI leaves behind can hold stdout open after the kill.
	cmd.WaitDelay = time.Second
	return cmd
}

func (e Env) timeout() time.Duration {
	if e.Timeout <= 0 {
		return 20 * time.Second
	}
	return e.Timeout
}

func (e Env) rateLimitTimeout() time.Duration {
	if e.rateTimeout <= 0 {
		return 15 * time.Second
	}
	return e.rateTimeout
}

func (e Env) rateRetryDelay() time.Duration {
	if e.retryDelay <= 0 {
		return time.Second
	}
	return e.retryDelay
}

// environ is the environment harness commands start from. A nil Environ
// means this process's environment, as it does for exec.Cmd.
func (e Env) environ() []string {
	if e.Environ == nil {
		return os.Environ()
	}
	return e.Environ
}

// getenv is the last value environ gives key.
func (e Env) getenv(key string) string {
	value := ""
	for _, kv := range e.environ() {
		if name, v, ok := strings.Cut(kv, "="); ok && sameEnvName(name, key) {
			value = v
		}
	}
	return value
}

// harnessEnv returns environ without the Account Pooler's routes, and with
// each variable named in set removed, then added with its value, in order,
// where that value is not empty. set holds pairs of a name and its value.
func (e Env) harnessEnv(set ...string) []string {
	pool := e.poolVars()
	out := slices.DeleteFunc(slices.Clone(e.environ()), func(kv string) bool {
		name, _, ok := strings.Cut(kv, "=")
		for i := 0; ok && i < len(set); i += 2 {
			if sameEnvName(name, set[i]) {
				return true
			}
		}
		return ok && slices.ContainsFunc(pool, func(p string) bool { return sameEnvName(name, p) })
	})
	for i := 0; i < len(set); i += 2 {
		if set[i+1] != "" {
			out = append(out, set[i]+"="+set[i+1])
		}
	}
	return out
}

// pathFor returns env with PATH extended by bin's folder and the shared
// install places it lacks. An npm install of a harness is a script that runs
// `env node`, and node sits beside it or in a shared place, which the system
// scheduler's short PATH can miss. Folders already on PATH keep their order,
// so the harness finds the node its user's shell would.
func (e Env) pathFor(env []string, bin string) []string {
	key, value, at := "PATH", "", -1
	for i, kv := range env {
		if name, v, ok := strings.Cut(kv, "="); ok && sameEnvName(name, "PATH") {
			key, value, at = name, v, i
		}
	}
	dirs := filepath.SplitList(value)
	for _, d := range append([]string{filepath.Dir(bin)}, e.SystemBinDirs...) {
		if d != "" && d != "." && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	out := slices.Clone(env)
	joined := key + "=" + strings.Join(dirs, string(filepath.ListSeparator))
	if at < 0 {
		return append(out, joined)
	}
	out[at] = joined
	return out
}

// sameEnvName compares variable names the way the OS does. Windows ignores
// case, so a stale Claude_Config_Dir would otherwise survive.
func sameEnvName(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// claudeManaged are the files where an organization manages Claude Code's
// settings on goos. On Windows, Claude Code reads its own path, whatever
// %ProgramFiles% says.
func claudeManaged(goos string) []string {
	switch goos {
	case "darwin":
		return []string{"/Library/Application Support/ClaudeCode/managed-settings.json"}
	case "windows":
		return []string{`C:\Program Files\ClaudeCode\managed-settings.json`}
	}
	return []string{"/etc/claude-code/managed-settings.json"}
}

func parseTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}
