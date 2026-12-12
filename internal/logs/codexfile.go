package logs

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"io/fs"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/neoromantic/ai-usage/internal/meter"
)

// A codexState is one rollout before matching replays. The (total, last)
// pairs and their hours are needed even for a thread without a fork yet:
// a new file can replay any prefix of it on a later run.
type codexState struct {
	Models              modelNames
	ID, Parent, Project string
	HaveMeta, Pooled    bool
	Links               []string
	Start               time.Time
	Source              string
	ReplayAt            time.Time
	Events              []codexCount
	Unrepeated          []codexRecord
	// Leave the last response pending even at EOF. The token_count
	// that repeats it may arrive after the collector has exited.
	Pending   *codexRecord
	Limits    map[string]*Limits
	Bad, Long int
}

// Everything else depends on which files are present in this run.
type codexFile struct {
	codexState
	path, home  string
	mirrors     []string
	updated     time.Time
	fresh, root bool
	own         Tokens
	hours       meter.Hours
}

type codexReader struct {
	cache   *LogCache[codexState]
	decoder *zstd.Decoder
}

var codexParsed atomic.Int64

// poolProvider is the model provider BB names in the config of the Codex
// app-server it routes through its Account Pooler's hub, which picks one of
// several accounts for each request. The rollout says so, but not which
// account answered.
const poolProvider = "bb-account-pool"

// codexRecord is one response's usage from a token_usage_record line.
type codexRecord struct {
	Response string
	Usage    codexUsage
	Hour     int64
}

func (r *codexReader) parse(path string, info fs.FileInfo) (*codexFile, error) {
	f := &codexFile{path: path}
	n, err := r.cache.Read(path, info, &f.codexState, func(in io.Reader) (int64, error) {
		compressed := strings.HasSuffix(path, ".zst")
		if compressed {
			var err error
			if r.decoder == nil {
				r.decoder, err = zstd.NewReader(in, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
			} else {
				err = r.decoder.Reset(in)
			}
			if err != nil {
				return 0, err
			}
			in = r.decoder
		}
		long, tail, err := ScanLines(in, maxLineBytes, f.line, true)
		f.Long += long
		if compressed {
			// Codex materializes the plain file again before appending.
			tail = -1
		}
		return tail, err
	})
	codexParsed.Add(n)
	// Settle only the copy for this read, leaving the cache pending.
	f.settle(nil)
	return f, err
}

func (f *codexFile) line(line []byte) {
	if !bytes.Contains(line, []byte(`"token_`)) && !bytes.Contains(line, []byte(`"session_meta"`)) && !bytes.Contains(line, []byte(`"turn_context"`)) {
		return
	}
	var row codexLine
	if json.Unmarshal(line, &row) != nil {
		f.Bad++
		return
	}
	switch {
	case row.Type == "session_meta":
		if !f.HaveMeta {
			f.HaveMeta = true
			f.meta(row)
		}
	case row.Type == "turn_context":
		f.Models.add(row.Payload.Model)
	case row.Type == "token_usage_record":
		f.record(row)
	case row.Payload.Type == "token_count":
		f.count(row)
	}
}

func (f *codexFile) meta(row codexLine) {
	p := row.Payload
	f.ID = cmp.Or(p.ID, p.SessionID)
	f.Project = strings.TrimSpace(p.Cwd)
	f.Pooled = p.ModelProvider == poolProvider
	f.Parent = cmp.Or(spawnParent(p.Source), p.ParentThreadID)
	// session_id names the root thread of a sub-agent.
	if f.Parent == "" && p.SessionID != "" && p.SessionID != f.ID {
		f.Parent = p.SessionID
	}
	for _, id := range []string{f.Parent, p.SessionID, p.ForkedFromID, historyThread(p.HistoryBase)} {
		if id != "" && id != f.ID {
			f.Links = append(f.Links, id)
		}
	}
	if t := parseTime(p.Timestamp); !t.IsZero() {
		f.Start = t
	} else if t := parseTime(row.Timestamp); !t.IsZero() {
		f.Start = t
	}
	if p.ForkedFromID != "" && p.ForkedFromID != f.ID {
		f.Source, f.ReplayAt = p.ForkedFromID, f.Start
	}
}

// forkReplayGap is the longest pause between two lines of the history a
// fork replays as it starts. Codex writes the replay in one burst, hundreds
// of requests within milliseconds, and no request of the fork's own is
// answered that fast.
const forkReplayGap = time.Second

// replayed reports whether a line written at at is part of the history the
// fork replays as it starts: a line from before the fork began, or one of
// the burst written as it began. The first line after a pause ends the
// replay.
func (f *codexFile) replayed(at time.Time) bool {
	switch {
	case f.Source == "":
		return false
	case !at.IsZero() && at.Before(f.Start):
		return true
	case f.ReplayAt.IsZero():
		return false
	case at.IsZero() || at.Sub(f.ReplayAt) < forkReplayGap:
		if at.After(f.ReplayAt) {
			f.ReplayAt = at
		}
		return true
	}
	f.ReplayAt = time.Time{}
	return false
}

func (f *codexFile) count(row codexLine) {
	at := parseTime(row.Timestamp)
	if f.Start.IsZero() {
		f.Start = at
	}
	// A replayed line's rate limits are the source's, read long before.
	replay := f.replayed(at)
	if bucket, l := row.Payload.RateLimits.reading(at); l != nil && !replay {
		if f.Limits == nil {
			f.Limits = map[string]*Limits{}
		}
		// later keeps its first argument on a tie, so a newer line read at
		// the same time wins.
		f.Limits[bucket] = later(l, f.Limits[bucket])
	}
	info := row.Payload.Info
	if info == nil || info.Total == nil {
		return
	}
	ev := codexEvent{Total: *info.Total}
	if info.Last != nil {
		ev.Last, ev.HasLast = *info.Last, true
	}
	f.settle(&ev)
	// A notification that repeats the previous line adds nothing; skip storing it.
	if n := len(f.Events); n > 0 && f.Events[n-1].Event == ev {
		return
	}
	f.Events = append(f.Events, codexCount{Event: ev, Hour: HourOf(at), Replay: replay})
}

// record holds a response's usage until the next token_count shows whether it
// repeats it. A fork replays its parent's records under the parent's thread
// id; the parent's file counts those.
func (f *codexFile) record(row codexLine) {
	p := row.Payload
	if p.Usage == nil || p.ResponseID == "" || (p.ThreadID != "" && f.ID != "" && p.ThreadID != f.ID) {
		return
	}
	f.settle(nil)
	f.Models.add(p.Model)
	f.Pending = &codexRecord{Response: p.ResponseID, Usage: *p.Usage, Hour: HourOf(parseTime(row.Timestamp))}
}

// settle keeps the pending record unless ev, the next token_count, repeats
// it as its last usage. A token_count without last usage counts by its total,
// which already holds the record's request.
func (f *codexFile) settle(ev *codexEvent) {
	if f.Pending == nil {
		return
	}
	if ev == nil || (ev.HasLast && ev.Last != f.Pending.Usage) {
		f.Unrepeated = append(f.Unrepeated, *f.Pending)
	}
	f.Pending = nil
}

// codexCount is one token_count line and when it was written. replay marks
// one of the history a fork replayed as it started, which counts only as a
// match for its source's own lines.
type codexCount struct {
	Event  codexEvent
	Hour   int64
	Replay bool
}

// codexEvent is what one token_count line counts. It is also the key that
// matches a repeated or replayed request, which a replay writes at another
// time.
type codexEvent struct {
	Total   codexUsage
	Last    codexUsage
	HasLast bool
}

type codexUsage struct {
	Input      int64 `json:"input_tokens"`
	Cached     int64 `json:"cached_input_tokens"`
	Output     int64 `json:"output_tokens"`
	Reasoning  int64 `json:"reasoning_output_tokens"`
	CacheWrite int64 `json:"cache_write_input_tokens"`
	Total      int64 `json:"total_tokens"`
}

// since is the growth from prev, for lines without last usage. A lower input
// total is a counter reset, and the new count starts from zero.
func (u codexUsage) since(prev codexUsage) codexUsage {
	if u.Input < prev.Input {
		return u
	}
	return codexUsage{
		Input:      max(u.Input-prev.Input, 0),
		Cached:     max(u.Cached-prev.Cached, 0),
		Output:     max(u.Output-prev.Output, 0),
		CacheWrite: max(u.CacheWrite-prev.CacheWrite, 0),
	}
}

func (u codexUsage) tokens() Tokens {
	input := max(u.Input-u.Cached, 0)
	return Tokens{Input: input, Output: u.Output, CacheRead: u.Cached, CacheWrite: u.CacheWrite}
}

func spawnParent(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return ""
	}
	var src struct {
		Subagent json.RawMessage `json:"subagent"`
	}
	if json.Unmarshal(raw, &src) != nil {
		return ""
	}
	var sub struct {
		ThreadSpawn *struct {
			ParentThreadID string `json:"parent_thread_id"`
		} `json:"thread_spawn"`
	}
	// subagent is an object for spawned threads and a plain string for others.
	if json.Unmarshal(src.Subagent, &sub) != nil || sub.ThreadSpawn == nil {
		return ""
	}
	return sub.ThreadSpawn.ParentThreadID
}

func historyThread(raw json.RawMessage) string {
	var hb struct {
		ThreadID string `json:"thread_id"`
	}
	if len(bytes.TrimSpace(raw)) == 0 || json.Unmarshal(raw, &hb) != nil {
		return ""
	}
	return hb.ThreadID
}

var codexNameRe = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// codexNameID is the thread id at the end of a rollout file name.
func codexNameID(name string) string {
	return codexNameRe.FindString(strings.TrimSuffix(name, ".jsonl"))
}

// Timestamps and ids stay strings so one odd value does not reject the line.
type codexLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type           string          `json:"type"`
		ID             string          `json:"id"`
		SessionID      string          `json:"session_id"`
		Timestamp      string          `json:"timestamp"`
		Cwd            string          `json:"cwd"`
		Source         json.RawMessage `json:"source"`
		ParentThreadID string          `json:"parent_thread_id"`
		ForkedFromID   string          `json:"forked_from_id"`
		HistoryBase    json.RawMessage `json:"history_base"`
		ThreadID       string          `json:"thread_id"`
		ResponseID     string          `json:"response_id"`
		Usage          *codexUsage     `json:"usage"`
		Info           *struct {
			Total *codexUsage `json:"total_token_usage"`
			Last  *codexUsage `json:"last_token_usage"`
		} `json:"info"`
		RateLimits *codexLogLimits `json:"rate_limits"`
		// ModelProvider names the model provider the thread asks, from
		// Codex's config: "openai", or poolProvider.
		ModelProvider string `json:"model_provider"`
		Model         string `json:"model"`
	} `json:"payload"`
}
