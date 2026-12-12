package logs

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/neoromantic/ai-usage/internal/meter"
	"github.com/neoromantic/ai-usage/internal/snapshot"
)

// AntigravityRoots are product directories under ~/.gemini. Gemini CLI's
// own sessions and account settings are unrelated.
var AntigravityRoots = []string{"antigravity-cli", "antigravity-acp", "antigravity"}

type agyState struct {
	Project   string
	Tokens    Tokens
	Hours     meter.Hours
	Models    modelNames
	Steps     map[int64]agyStep
	Bad, Long int
}

type agyStep struct {
	At     time.Time
	Tokens Tokens
	Model  string
}

// Prefer generation metadata. An older conversation may have only a step
// log. Never add that log to the database for the same conversation.
func readAntigravity(home string, since time.Time, cache *LogCache[agyState]) ([]Session, HomeRead) {
	var hr HomeRead
	var sessions []Session
	seen := map[string]bool{}
	dirs := func(root, name string) []os.DirEntry {
		entries, err := os.ReadDir(filepath.Join(home, root, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			hr.Unreadable++
		}
		return entries
	}
	add := func(id string, mod time.Time, g agyState, err error) {
		hr.add(g.Bad, g.Long, err)
		if err != nil || g.Tokens.Zero() {
			return
		}
		seen[id] = true
		sessions = append(sessions, Session{ID: id, Project: g.Project, Tokens: g.Tokens, Hours: g.Hours, Updated: mod.UTC(), models: g.Models})
	}
	for _, root := range AntigravityRoots {
		for _, e := range dirs(root, "conversations") {
			id, ok := strings.CutSuffix(e.Name(), ".db")
			if !ok || id == "" || e.IsDir() || deniedFile(e.Name()) {
				continue
			}
			path := filepath.Join(home, root, "conversations", e.Name())
			info, err := os.Stat(path)
			if err != nil {
				hr.Unreadable++
				continue
			}
			mod := info.ModTime()
			wal, err := os.Stat(path + "-wal")
			if err == nil {
				mod = later2(mod, wal.ModTime())
			} else if !errors.Is(err, os.ErrNotExist) {
				hr.Unreadable++
				continue
			}
			if !freshEnough(mod, since) {
				continue
			}
			g, err := agyDatabase(path, info, wal != nil, cache)
			add(id, mod, g, err)
		}
	}
	for _, root := range AntigravityRoots {
		for _, e := range dirs(root, "brain") {
			if !e.IsDir() || seen[e.Name()] {
				continue
			}
			path := filepath.Join(home, root, "brain", e.Name(), ".system_generated", "logs", "transcript_full.jsonl")
			info, err := os.Stat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				hr.Unreadable++
				continue
			}
			if !freshEnough(info.ModTime(), since) {
				continue
			}
			var g agyState
			_, err = cache.Read(path, info, &g, func(r io.Reader) (int64, error) {
				if g.Steps == nil {
					g.Steps = map[int64]agyStep{}
				}
				long, tail, err := ScanLines(r, maxLineBytes, g.line, true)
				g.Long += long
				return tail, err
			})
			for _, step := range g.Steps {
				g.add(step)
			}
			add(e.Name(), info.ModTime(), g, err)
		}
	}
	return sessions, hr
}

func (g *agyState) add(step agyStep) {
	g.Tokens = g.Tokens.Add(step.Tokens)
	g.Hours.Add(step.At, meter.FromTokens(step.Tokens))
	g.Models.add(step.Model)
}

func (g *agyState) line(line []byte) {
	if !bytes.Contains(line, []byte(`"PLANNER_RESPONSE"`)) {
		return
	}
	var row struct {
		Type, Status, Model string
		Index               *int64 `json:"step_index"`
		Created             string `json:"created_at"`
		Input               int64  `json:"input_tokens"`
		Output              int64  `json:"output_tokens"`
		CacheRead           int64  `json:"cache_read_tokens"`
		CacheWrite          int64  `json:"cache_write_tokens"`
	}
	if json.Unmarshal(line, &row) != nil {
		g.Bad++
		return
	}
	if row.Type != "PLANNER_RESPONSE" || row.Status != "DONE" || row.Index == nil {
		return
	}
	tok := Tokens{Input: row.Input, Output: row.Output, CacheRead: row.CacheRead, CacheWrite: row.CacheWrite}
	if !tok.Zero() {
		g.Steps[*row.Index] = agyStep{At: parseTime(row.Created), Tokens: tok, Model: row.Model}
	}
}

// A live WAL can change without changing the database file. Cache only
// closed databases that stayed unchanged throughout the read.
func agyDatabase(path string, info fs.FileInfo, live bool, cache *LogCache[agyState]) (agyState, error) {
	key := keyOf(info)
	reuse := cache != nil && !live && key.ChangeTime != 0
	if reuse {
		if old, ok := cache.prev[path]; ok && old.Key == key {
			cache.next[path] = old
			return old.State, nil
		}
	}
	var g agyState
	err := readSQLite(path, func(tx *sql.Tx) error {
		g = agyState{}
		return g.generations(tx)
	})
	if reuse && err == nil {
		after, statErr := os.Stat(path)
		if _, walErr := os.Stat(path + "-wal"); statErr == nil && keyOf(after) == key && errors.Is(walErr, os.ErrNotExist) {
			cache.next[path] = logEntry[agyState]{Key: key, State: g}
			cache.dirty = true
		}
	}
	return g, err
}

// Only the metadata columns are selected, never steps.data or message text.
// Timestamps come from planner steps in current databases and from the
// generation itself in older ones.
func (g *agyState) generations(tx *sql.Tx) error {
	cols, err := tableColumns(tx, "gen_metadata")
	if err != nil || len(cols) == 0 {
		return err
	}
	var raw []byte
	if err := tx.QueryRow("SELECT data FROM trajectory_metadata_blob LIMIT 1").Scan(&raw); err == nil {
		folder := fields(fields(raw).b[1])
		if u, err := url.Parse(string(folder.b[1])); err == nil && u.Scheme == "file" && u.Host == "" {
			g.Project = filepath.FromSlash(u.Path)
		}
	}
	byID := map[string]time.Time{}
	byIndex := map[int64]time.Time{}
	steps, err := tableColumns(tx, "steps")
	if err != nil {
		return err
	}
	if steps["metadata"] && steps["step_type"] {
		rows, err := tx.Query("SELECT metadata FROM steps WHERE step_type=15 AND metadata IS NOT NULL")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			m := fields(raw)
			at := fields(m.b[1]).timestamp()
			if at.IsZero() {
				continue
			}
			if id := string(m.b[12]); id != "" {
				byID[id] = at
			}
			if id := string(fields(m.b[9]).b[11]); id != "" {
				byID[id] = at
			}
			if idx := fields(m.b[20]); idx.has(3) {
				byIndex[idx.n[3]] = at
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	rows, err := tx.Query("SELECT idx, data FROM gen_metadata ORDER BY idx")
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var i int64
		if err := rows.Scan(&i, &raw); err != nil {
			return err
		}
		gen := fields(raw)
		chat := fields(gen.b[1])
		usage := fields(chat.b[4])
		if gen.bad || chat.bad || usage.bad {
			g.Bad++
			continue
		}
		// #1 is a model enum. #3 already includes thinking (#9) and
		// visible output (#10). #2 is input excluding cache reads.
		tok := Tokens{Input: usage.n[2], Output: usage.n[3], CacheWrite: usage.n[4], CacheRead: usage.n[5]}
		if !usage.has(3) {
			tok.Output = usage.n[9] + usage.n[10]
		}
		if tok.Zero() {
			continue
		}
		if min(tok.Input, tok.Output, tok.CacheWrite, tok.CacheRead) < 0 || max(tok.Input, tok.Output, tok.CacheWrite, tok.CacheRead) > snapshot.MaxTokenCount {
			g.Bad++
			continue
		}
		id := string(usage.b[11])
		if id != "" {
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		at := firstSet(fields(fields(chat.b[9]).b[4]).timestamp(), byID[string(gen.b[4])], byID[id], byIndex[i])
		g.add(agyStep{At: at, Tokens: tok, Model: cmp.Or(string(chat.b[19]), string(chat.b[21]))})
	}
	return rows.Err()
}

// A shallow view of the protobuf fields used above. Byte fields point into
// one SQLite row and never enter the cache.
type agyFields struct {
	b       [22][]byte
	n       [11]int64
	present uint16
	bad     bool
}

func fields(raw []byte) (f agyFields) {
	for len(raw) > 0 {
		k, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			f.bad = true
			return
		}
		raw = raw[n:]
		switch {
		case typ == protowire.BytesType && k < protowire.Number(len(f.b)):
			f.b[k], n = protowire.ConsumeBytes(raw)
		case typ == protowire.VarintType && k < protowire.Number(len(f.n)):
			v, m := protowire.ConsumeVarint(raw)
			f.n[k], n = int64(v), m
			f.present |= 1 << k
		default:
			n = protowire.ConsumeFieldValue(k, typ, raw)
		}
		if n < 0 {
			f.bad = true
			return
		}
		raw = raw[n:]
	}
	return
}

func (f agyFields) has(k int) bool { return f.present&(1<<k) != 0 }
func (f agyFields) timestamp() time.Time {
	if f.bad || f.n[1] <= 0 || f.n[1] > 253402300799 {
		return time.Time{}
	}
	return time.Unix(f.n[1], f.n[2]).UTC()
}
