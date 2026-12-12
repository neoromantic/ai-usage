// Package logs reads token counts the harnesses already wrote to disk.
//
// It reads session logs, the Hermes session table, Antigravity generation
// and step metadata, and the account ids in Codex's thread table. It never
// writes to a harness home. Prompts, tool arguments and message text never
// enter the saved state. A Reader may keep what it
// parsed of the logs in a cache of its own, outside every home.
package logs

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/neoromantic/ai-usage/internal/meter"
	"github.com/neoromantic/ai-usage/internal/snapshot"
)

// Tokens is the shared counter type.
type Tokens = snapshot.Tokens

// Session is one root session after sub-agents are rolled in.
type Session struct {
	models   modelNames
	ID       string
	ParentID string
	Project  string
	Tokens   Tokens
	// Updated is the newest activity the log shows.
	Updated time.Time
	// Account is set only when the log itself names the account (Hermes).
	Account string
	// Parts splits Tokens by the account the log names for each part, when
	// it names one per part (Hermes: the billing provider of each model call,
	// sub-agent, and auxiliary task). The parts add up to Tokens.
	Parts map[string]Tokens
	// Home is the home the session was read from. A session kept in more
	// than one home is in the home of the copy that was written last, or of
	// the larger copy where the logs cannot say.
	Home string
	// Homes lists every home holding the session's log, Home first, when
	// one file is linked into several homes (Orca links each Codex rollout
	// into every account's home). The file does not say which of them ran it.
	Homes []string
	// Limits is the newest main quota reading the session's log recorded,
	// which is the quota of the account that served it (Codex).
	Limits *Limits
	// Rejected holds, for each window, the newest request of the session
	// that was refused because that window was full, as a reading of that
	// window alone at 100% (Claude). A weekly window refused before a 5h
	// one stays full after the 5h one resets.
	Rejected []*Limits
	// Hours is the session's tokens, of every kind, by the UTC hour they
	// were spent in, keyed by HourOf. A reader fills it from the times its
	// log records for each use. ReadHomes then makes each kind add up to
	// Tokens: what the log does not place in time is spread over the hours
	// it does place, in their proportion. It stays nil when the log records
	// no times at all, and the ledger then places growth at the run that saw
	// it.
	Hours meter.Hours
	// Side is what Claude Code's own count of a session's usage has beyond
	// its transcript: calls that never become messages, such as compaction
	// and titles (Claude).
	Side Tokens
	// Nulls is how many of the session's replies end without a final token
	// count, their usage cut short when the stream stopped (Claude).
	Nulls int
	// Version is the harness version the session's newest message recorded
	// (Claude Code).
	Version string
	// CreatorAccount is the account the harness's own thread table says
	// created the session (Codex's creator_account_id).
	CreatorAccount string
	// Pooled is a session BB's Account Pooler served, or one with a part it
	// served: its log says so, but not which account answered (Codex).
	Pooled bool
	// Folded lists the ids of the sessions this read finds inside this
	// session's family, which an earlier read may have taken as roots of
	// their own, so the ledger can move what it kept for them here (Codex,
	// Hermes).
	Folded []string
}

// HourOf is the key of the UTC hour t falls in.
func HourOf(t time.Time) int64 { return t.Unix() / 3600 }

// HourStart is when the hour with key h begins.
func HourStart(h int64) time.Time { return time.Unix(h*3600, 0).UTC() }

// fitHours makes each kind of a session's hours add up to its tokens. What
// no time was recorded for is spread over the timed hours in their
// proportion, so a resumed session does not move it all to its newest day.
// Claude's side calls are not among it: the reader places them in the hour
// Claude Code tracked them. The session's counts do not say which cache
// writes are kept for an hour, so the hours keep theirs.
func fitHours(s *Session) {
	if s.Hours == nil {
		return
	}
	total := meter.FromTokens(s.Tokens)
	total.CacheWrite1h = s.Hours.Sum().CacheWrite1h
	s.Hours.ScaleTo(total, HourOf(s.Updated))
}

type modelNames []string

func (m *modelNames) add(name string) {
	name = strings.TrimSpace(name)
	if name != "" && name != "<synthetic>" && name != "unknown" && !slices.Contains(*m, name) {
		*m = append(*m, name)
	}
}

// Result is a read.
type Result struct {
	// Models names the models the local logs identify. It never goes to the relay.
	Models   []string
	Sessions []Session
	// Homes is how each home's read went.
	Homes map[string]HomeRead
}

// HomeRead is one home's part of a read. Malformed, TooLong, and Unreadable
// make a source partial.
type HomeRead struct {
	// Err is set when the home could not be read. Sessions read before the
	// error are still in the result.
	Err        error
	Malformed  int
	Incomplete int
	// TooLong counts the lines skipped for being too long to read even
	// squeezed, which may have held usage.
	TooLong    int
	Unreadable int
	// Limits is the newest quota this home's logs recorded. A home belongs
	// to whoever is logged in there, so limits are never mixed across homes.
	Limits *Limits
	// AccountID is the account the harness's own thread table says creates
	// the home's newest sessions (Codex's creator_account_id).
	AccountID string
}

// add counts one file's read: its malformed lines, the lines too long to
// read, and the file as unreadable when err is set.
func (r *HomeRead) add(malformed, long int, err error) {
	r.Malformed += malformed
	r.TooLong += long
	if err != nil {
		r.Unreadable++
	}
}

// Limits is a quota reading found in a log.
type Limits struct {
	ObservedAt time.Time
	Plan       string
	Windows    []snapshot.Window
}

// ReadHomes reads every home of one provider as one set of logs, so that a
// session kept in two homes counts once, and a sub-agent, fork, or resumed
// copy in one home of a session in another does not count the parent's usage
// again. Each session is tagged with its Home. Files older than since are
// skipped, and sub-agent sessions are rolled into their parents.
func ReadHomes(provider string, homes []string, since time.Time) Result {
	return Reader{}.ReadHomes(provider, homes, since)
}

// Reader reads logs. The zero Reader parses every log in full.
type Reader struct {
	// CacheDir, when set, keeps what a read parsed of each log, so
	// the next read skips a log that has not changed and parses only the
	// lines added to one that grew. One read at a time may use it.
	CacheDir string
}

// ReadHomes is the package's ReadHomes, with r's cache.
func (r Reader) ReadHomes(provider string, homes []string, since time.Time) Result {
	res := Result{Homes: map[string]HomeRead{}}
	var raw []Session
	switch provider {
	case "claude":
		cache := LoadLogCache[claudeState](r.CacheDir, "claude", claudeCacheVersion)
		var files []*claudeFile
		failed := false
		// Homes that share one projects folder, through a symlink, read it
		// once, from the first of them, which holds its sessions, and each
		// read as that one did. Read again, a session growing meanwhile would
		// go to the home read last.
		readBy := map[string]string{}
		for _, h := range homes {
			if root, err := resolveDir(filepath.Join(h, "projects")); err == nil {
				if first, ok := readBy[root]; ok {
					res.Homes[h] = res.Homes[first]
					continue
				}
				readBy[root] = h
			}
			fs, hr := claudeFiles(h, since, cache)
			files = append(files, fs...)
			res.Homes[h] = hr
			failed = failed || hr.Err != nil
		}
		// A home that could not be read would drop its logs from the cache,
		// so it stays as it was. It only saves time: one that cannot be
		// written is no error.
		if !failed {
			_ = cache.Save()
		}
		raw = countClaude(files)
	case "codex":
		raw = readCodexHomes(homes, since, res.Homes, r.CacheDir)
	case "grok", "antigravity", "hermes":
		read := readHermes
		switch provider {
		case "grok":
			cache := LoadLogCache[grokState](r.CacheDir, "grok", 1)
			defer cache.Save()
			read = func(h string, since time.Time) ([]Session, HomeRead) { return readGrok(h, since, cache) }
		case "antigravity":
			cache := LoadLogCache[agyState](r.CacheDir, "antigravity", 1)
			defer cache.Save()
			read = func(h string, since time.Time) ([]Session, HomeRead) { return readAntigravity(h, since, cache) }
		}
		for _, h := range homes {
			sessions, hr := read(h, since)
			for i := range sessions {
				sessions[i].Home = h
			}
			raw = append(raw, sessions...)
			res.Homes[h] = hr
		}
	default:
		for _, h := range homes {
			res.Homes[h] = HomeRead{Err: fmt.Errorf("unknown provider %s", provider)}
		}
	}
	var models modelNames
	for i := range raw {
		for _, name := range raw[i].models {
			models.add(name)
		}
		raw[i].models = nil
	}
	slices.Sort(models)
	res.Models = models
	res.Sessions = rollup(dedupeSessions(raw))
	for i := range res.Sessions {
		s := &res.Sessions[i]
		fitHours(s)
		// A gateway session, from Telegram and the like, has no working
		// directory. Its Hermes home says which agent it was.
		if provider == "hermes" && s.Project == UnknownProject && s.Home != "" {
			s.Project = s.Home
		}
	}
	return res
}
