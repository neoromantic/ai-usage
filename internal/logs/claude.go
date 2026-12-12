package logs

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/neoromantic/ai-usage/internal/meter"
	"github.com/neoromantic/ai-usage/internal/snapshot"
)

const claudeCacheVersion = 3

var claudeParsed atomic.Int64

// claudeFiles parses the session files in <home>/projects, for countClaude.
// Streaming snapshots that share a message id count once, as the last snapshot.
// Files anywhere under <session>/subagents roll into that session, and so does
// a top-level sidechain file that names another session.
// Anthropic reports input_tokens without cache reads, so no adjustment is needed.
func claudeFiles(home string, since time.Time, cache *LogCache[claudeState]) ([]*claudeFile, HomeRead) {
	root, err := resolveDir(filepath.Join(home, "projects"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, HomeRead{}
	}
	if err != nil {
		return nil, HomeRead{Err: err}
	}
	projEntries, err := os.ReadDir(root)
	if err != nil {
		return nil, HomeRead{Err: err}
	}

	var out HomeRead
	var files []*claudeFile
	read := func(path, id, parent string, info fs.FileInfo) {
		f := &claudeFile{path: path, sess: Session{ID: id, ParentID: parent}}
		n, err := cache.Read(path, info, &f.claudeState, func(r io.Reader) (int64, error) {
			long, tail, err := ScanLines(r, maxLineBytes, newClaudeParse(f).line, true)
			f.Long += long
			return tail, err
		})
		claudeParsed.Add(n)
		f.done()
		f.sess.Updated = f.updated(info.ModTime())
		f.sess.Home = home
		out.add(f.Bad, f.Long, err)
		files = append(files, f)
	}
	for _, proj := range projEntries {
		if !proj.IsDir() {
			continue
		}
		dir := filepath.Join(root, proj.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			out.Unreadable++
			continue
		}
		for _, ent := range entries {
			name := ent.Name()
			if ent.IsDir() || !strings.HasSuffix(name, ".jsonl") || deniedFile(name) {
				continue
			}
			info, err := ent.Info()
			if err != nil {
				out.Unreadable++
				continue
			}
			if !freshEnough(info.ModTime(), since) {
				continue
			}
			id := strings.TrimSuffix(name, ".jsonl")
			read(filepath.Join(dir, name), id, "", info)
			walkLogs(filepath.Join(dir, id, "subagents"), &out.Unreadable, isJSONL, func(file, rel string, info fs.FileInfo) {
				read(file, id+"/"+rel, id, info)
			})
		}
	}
	return files, out
}

// countClaude sums each file's messages, from one home or several. A resumed
// or forked session copies earlier messages into its own file, so a message
// with a request id counts once, in the session that started first, whichever
// home holds it. Files that share a session id (one session under two project
// directories or in two homes) become one session, and a message both hold
// counts once. A refused request belongs to the session its message counts
// in, and so does the hour of the message. A session is raised to the usage
// Claude Code tracked for it, when that is more, in the hour it tracked it.
func countClaude(files []*claudeFile) []Session {
	copied := claimMessages(files)
	rows := make([]Session, len(files))
	for i, f := range files {
		rows[i] = f.sess
	}
	out := addTracked(mergeByID(rows, addCopy), files, copied)
	addFamilies(out, files)
	return out
}

// claimMessages adds each file's messages to its session, taking the files in
// the order they start, and skips a message an earlier file already claimed.
// It returns the sessions whose files repeat another session's messages.
func claimMessages(files []*claudeFile) (copied map[string]bool) {
	order := slices.Clone(files)
	slices.SortStableFunc(order, func(x, y *claudeFile) int {
		// A copy that kept the original times still names the original
		// session in its lines; the original keeps the messages.
		if x.Start.Equal(y.Start) && x.Native != y.Native {
			if x.Native {
				return -1
			}
			return 1
		}
		return cmp.Or(x.Start.Compare(y.Start), cmp.Compare(x.path, y.path))
	})
	// claimed names the session each message counts in. A session whose file
	// repeats another session's messages is a copy of that session.
	claimed := map[string]string{}
	copied = map[string]bool{}
	for _, f := range order {
		for _, m := range f.Msgs {
			if key := m.key(f.sess.ID); key != "" {
				if owner, ok := claimed[key]; ok {
					if owner != f.root() {
						copied[f.root()] = true
					}
					continue
				}
				claimed[key] = f.root()
			}
			f.sess.Tokens = f.sess.Tokens.Add(m.Use.Tokens())
			f.sess.Hours.Add(m.At, m.Use)
			if m.Null {
				f.nulls++
			}
			if m.Rejected != nil {
				f.sess.Rejected = AddRejected(f.sess.Rejected, m.Rejected)
			}
		}
	}
	return copied
}

// addTracked raises each session, field by field, to the usage Claude Code
// tracked for it. The tracker also counts calls that never become transcript
// messages, such as compaction and titles, and it covers the session's
// sub-agents, so their rows count toward what the session already has. A
// fork's tracker starts from its parent's, so a session that copies another's
// messages keeps its message count. What the tracker has beyond the messages
// is the session's Side, spent in the hour of the tracker's line: it is not
// spread over hours whose messages the transcript already counts in full.
func addTracked(out []Session, files []*claudeFile, copied map[string]bool) []Session {
	tracked := map[string]Tokens{}
	at := map[string]time.Time{}
	for _, f := range files {
		if f.Tracks && !copied[f.sess.ID] {
			// One session under two project directories: the larger of each field.
			t := tracked[f.sess.ID]
			tracked[f.sess.ID] = t.Add(f.Tracked.Growth(t))
			if f.TrackedAt.After(at[f.sess.ID]) {
				at[f.sess.ID] = f.TrackedAt
			}
		}
	}
	if len(tracked) == 0 {
		return out
	}
	counted := map[string]Tokens{}
	for _, s := range out {
		root := cmp.Or(s.ParentID, s.ID)
		counted[root] = counted[root].Add(s.Tokens)
	}
	for i, s := range out {
		if t, ok := tracked[s.ID]; ok && s.ParentID == "" {
			side := t.Growth(counted[s.ID])
			out[i].Tokens = s.Tokens.Add(side)
			out[i].Side = side
			out[i].Hours.Add(cmp.Or(at[s.ID], s.Updated), meter.FromTokens(side))
		}
	}
	return out
}

// addFamilies gives each session the null replies of the files rollup adds
// to it, and the version of the newest message among them: rollup keeps the
// root's own fields and not its sub-agents'. It finds each root as rollup
// does.
func addFamilies(out []Session, files []*claudeFile) {
	at := map[string]int{}
	for i, s := range out {
		if s.ID != "" {
			at[s.ID] = i
		}
	}
	root := func(i int) int {
		seen := map[int]bool{}
		for !seen[i] {
			seen[i] = true
			j, ok := at[out[i].ParentID]
			if out[i].ParentID == "" || !ok || j == i {
				return i
			}
			i = j
		}
		return i
	}
	newest := make([]time.Time, len(out))
	for _, f := range files {
		i, ok := at[f.sess.ID]
		if !ok {
			continue
		}
		r := root(i)
		out[r].Nulls += f.nulls
		if f.Last.After(newest[r]) || (f.Last.Equal(newest[r]) && f.Version > out[r].Version) {
			newest[r], out[r].Version = f.Last, f.Version
		}
	}
}

type claudeFile struct {
	path string
	sess Session
	claudeState
	// nulls is how many of the file's counted messages are null replies.
	nulls int
}

// claudeState is what a file's lines have told its parse so far. The parse
// cache keeps it, so the next run parses only the lines written since.
type claudeState struct {
	Models modelNames
	// Project is the first working directory the lines name, and Start the
	// first time.
	Project string
	Start   time.Time
	// Native is a file whose first line naming a session names the one the
	// file is for. Named is set once a line has named one.
	Native, Named bool
	// SidechainOf is the session the first sidechain line names.
	SidechainOf string
	Msgs        []claudeMsg
	// Anon counts the messages with neither an id nor a line uuid, Bad the
	// lines that were malformed, and Long those too long to read even
	// squeezed.
	Anon, Bad, Long int
	// Last is the newest message's time, and Version the Claude Code version
	// that message recorded.
	Last    time.Time
	Version string
	// Tracked is the session's usage from its last cost-state line, which
	// Claude Code writes when it exits, and Tracks says there was one.
	// TrackedAt is when: the line's own time, or else that of the newest
	// message before it.
	Tracked   Tokens
	Tracks    bool
	TrackedAt time.Time
}

// updated is when the file's session was last active: the newest time its
// usage records, else mod, when the file was written. A file without usage,
// such as a workflow journal, dates nothing.
func (f *claudeFile) updated(mod time.Time) time.Time {
	switch {
	case f.TrackedAt.After(f.Last):
		return f.TrackedAt
	case !f.Last.IsZero():
		return f.Last
	case len(f.Msgs) > 0 || f.Tracks:
		return mod.UTC()
	}
	return time.Time{}
}

// root is the session this file's usage rolls into.
func (f *claudeFile) root() string { return cmp.Or(f.sess.ParentID, f.sess.ID) }

// claudeMsg is one message of a file. Its fields are exported for the parse
// cache.
type claudeMsg struct {
	ID      string
	Request string
	// Anon is a message with neither an id nor a line uuid; it cannot be matched.
	Anon bool
	Use  meter.Use
	// At is when the message's last snapshot was written.
	At time.Time
	// Null is a reply whose last snapshot has no stop reason and next to no
	// output: the stream ended before Claude Code wrote the final count.
	Null bool
	// Rejected is set on a request Claude refused because a window was full.
	Rejected *Limits
}

// key matches the message across files: by its request id when it has one,
// otherwise by its id within the session. An anon message without a request
// id has no key.
func (m claudeMsg) key(session string) string {
	switch {
	case m.Request != "":
		return "r\x00" + m.ID + "\x00" + m.Request
	case !m.Anon:
		return "s\x00" + session + "\x00" + m.ID
	}
	return ""
}

// newClaudeParse goes on parsing f, whose state holds what its earlier lines
// told.
func newClaudeParse(f *claudeFile) *claudeParse {
	p := &claudeParse{
		f:      f,
		id:     f.sess.ID,
		parent: f.sess.ParentID,
		// Sub-agent lines carry their parent's session id.
		own:   cmp.Or(f.sess.ParentID, f.sess.ID),
		index: make(map[string]int, len(f.Msgs)),
	}
	for i, m := range f.Msgs {
		p.index[m.ID] = i
	}
	return p
}

// done fills in the session fields the file's lines decide.
func (f *claudeFile) done() *claudeFile {
	f.sess.Project = f.Project
	f.sess.models = f.Models
	// Older Claude Code wrote sub-agent transcripts beside the session they belong to.
	if f.sess.ParentID == "" && f.SidechainOf != "" && f.SidechainOf != f.sess.ID {
		f.sess.ParentID = f.SidechainOf
	}
	return f
}

type claudeParse struct {
	f               *claudeFile
	id, parent, own string
	index           map[string]int
}

var (
	usageKey = []byte(`"usage"`)
	costKey  = []byte(`"cost-state"`)
	cwdKey   = []byte(`"cwd"`)
)

// line decodes a line that can hold usage or a cost-state, and, until the
// file's header is known, a line naming the working directory. Most lines
// are prompts and tool results, and skipping them undecoded is most of the
// parse's speed.
func (p *claudeParse) line(line []byte) {
	if bytes.Contains(line, usageKey) || bytes.Contains(line, costKey) || (!p.headed() && bytes.Contains(line, cwdKey)) {
		p.decode(line)
	}
}

// headed is set once the lines have given the file's project, first time,
// and session, which the header takes from the first line to give each.
func (p *claudeParse) headed() bool {
	return p.f.Project != "" && p.f.Named && !p.f.Start.IsZero()
}

func (p *claudeParse) decode(line []byte) {
	var row claudeLine
	if json.Unmarshal(line, &row) != nil {
		p.f.Bad++
		return
	}
	if row.Type == "cost-state" {
		p.costState(row)
		return
	}
	p.header(row)
	if row.Type != "assistant" || row.Message == nil || row.Message.Usage == nil {
		return
	}
	p.message(row)
}

func (p *claudeParse) costState(row claudeLine) {
	if p.parent == "" && row.SessionID == p.id {
		for model := range row.ModelUsage {
			p.f.Models.add(model)
		}
		p.f.Tracked, p.f.Tracks = row.tracked(), true
		p.f.TrackedAt = cmp.Or(parseTime(row.Timestamp), p.f.Last)
	}
}

func (p *claudeParse) header(row claudeLine) {
	if row.Cwd != "" && p.f.Project == "" {
		p.f.Project = strings.TrimSpace(row.Cwd)
	}
	if p.f.Start.IsZero() {
		p.f.Start = parseTime(row.Timestamp)
	}
	if !p.f.Named && row.SessionID != "" {
		p.f.Named = true
		p.f.Native = row.SessionID == p.own
	}
	if row.IsSidechain && row.SessionID != "" && p.f.SidechainOf == "" {
		p.f.SidechainOf = row.SessionID
	}
}

func (p *claudeParse) message(row claudeLine) {
	msgID := cmp.Or(row.Message.ID, row.UUID)
	named := msgID != ""
	if !named {
		p.f.Anon++
		msgID = fmt.Sprintf("\x00anon-%d", p.f.Anon)
	}
	p.f.Models.add(row.Message.Model)
	u := row.Message.Usage
	at := parseTime(row.Timestamp)
	m := claudeMsg{
		ID:      msgID,
		Request: row.RequestID,
		Anon:    !named,
		Use: meter.Use{
			Input:      u.InputTokens,
			Output:     u.OutputTokens,
			CacheRead:  u.CacheReadInputTokens,
			CacheWrite: u.CacheCreationInputTokens,
		},
		At:       at,
		Null:     string(row.Message.StopReason) == "null" && u.OutputTokens < nullOutput,
		Rejected: claudeRejected(row.QuotaLimits, at),
	}
	if c := u.CacheCreation; c != nil {
		m.Use.CacheWrite1h = min(max(c.Ephemeral1h, 0), m.Use.CacheWrite)
	}
	if !at.Before(p.f.Last) {
		p.f.Last, p.f.Version = at, row.Version
	}
	i, ok := p.index[msgID]
	if !ok {
		p.index[msgID] = len(p.f.Msgs)
		p.f.Msgs = append(p.f.Msgs, m)
		return
	}
	if m.Request == "" {
		m.Request = p.f.Msgs[i].Request
	}
	if m.At.IsZero() {
		m.At = p.f.Msgs[i].At
	}
	p.f.Msgs[i] = m
}

// nullOutput is the output under which a reply without a stop reason is
// taken as cut short. A reply's first snapshot counts a few tokens of output
// before its stop reason is known; ending on one means the final snapshot,
// with the full count, was never written.
const nullOutput = 20

type claudeLine struct {
	Type        string `json:"type"`
	Version     string `json:"version"`
	Cwd         string `json:"cwd"`
	UUID        string `json:"uuid"`
	RequestID   string `json:"requestId"`
	SessionID   string `json:"sessionId"`
	IsSidechain bool   `json:"isSidechain"`
	Timestamp   string `json:"timestamp"`
	Message     *struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		// StopReason stays raw to tell null from a missing field.
		StopReason json.RawMessage `json:"stop_reason"`
		Usage      *struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			// CacheCreation splits the cache writes by how long they are kept.
			CacheCreation *struct {
				Ephemeral5m int64 `json:"ephemeral_5m_input_tokens"`
				Ephemeral1h int64 `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
	// ModelUsage is on cost-state lines: the session's usage so far, per model.
	ModelUsage map[string]struct {
		InputTokens              int64 `json:"inputTokens"`
		OutputTokens             int64 `json:"outputTokens"`
		CacheReadInputTokens     int64 `json:"cacheReadInputTokens"`
		CacheCreationInputTokens int64 `json:"cacheCreationInputTokens"`
	} `json:"modelUsage"`
	// QuotaLimits is on the message of a request Claude answered with a rate
	// limit. It stays raw so an odd value does not reject the line.
	QuotaLimits json.RawMessage `json:"quotaLimits"`
}

// ClaudeWindows are the windows Claude names by key, in its usage cache and
// in the limit it names when it refuses a request, in the order they show.
var ClaudeWindows = []struct {
	Key, Name string
	Minutes   int
}{
	{"five_hour", "5h", 300},
	{"seven_day", "7d", 10080},
	{"seven_day_opus", "7d Opus", 10080},
	{"seven_day_sonnet", "7d Sonnet", 10080},
}

// claudeRejected is the reading a refused request gives: at the time of the
// refusal, the window it names was full, and it stays full until it resets.
// A limit that was not rejected, a window not in ClaudeWindows, or a refusal
// without its times gives none.
func claudeRejected(raw json.RawMessage, at time.Time) *Limits {
	if len(raw) == 0 || at.IsZero() {
		return nil
	}
	var q struct {
		Status        string  `json:"status"`
		RateLimitType string  `json:"rateLimitType"`
		ResetsAt      float64 `json:"resetsAt"`
	}
	if json.Unmarshal(raw, &q) != nil || q.Status != "rejected" || q.ResetsAt <= 0 {
		return nil
	}
	for _, w := range ClaudeWindows {
		if w.Key == q.RateLimitType {
			reset := time.Unix(int64(q.ResetsAt), 0).UTC()
			return &Limits{ObservedAt: at, Windows: []snapshot.Window{{Name: w.Name, Percent: 100, ResetsAt: &reset, Minutes: w.Minutes}}}
		}
	}
	return nil
}

// tracked adds up a cost-state line across models. Model names there differ
// from the ones on messages, so only the totals compare.
func (row claudeLine) tracked() Tokens {
	var t Tokens
	for _, u := range row.ModelUsage {
		t = t.Add(Tokens{Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CacheReadInputTokens, CacheWrite: u.CacheCreationInputTokens})
	}
	return t
}
