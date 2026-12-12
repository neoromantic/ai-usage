package logs

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/neoromantic/ai-usage/internal/meter"
)

// Grok persists a ledger in usage.json. Older sessions only have
// turn_completed updates. Never add the two or the ledger's running total.
func readGrok(home string, since time.Time, cache *LogCache[grokState]) ([]Session, HomeRead) {
	root, err := resolveDir(filepath.Join(home, "sessions"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, HomeRead{}
	}
	if err != nil {
		return nil, HomeRead{Err: err}
	}

	type files struct {
		summary, usage, updates fs.FileInfo
		mod                     time.Time
	}
	found := map[string]*files{}
	var out []Session
	var hr HomeRead
	keep := func(rel string) bool {
		name := path.Base(rel)
		return strings.Count(rel, "/") == 2 && (name == "summary.json" || name == "usage.json" || name == "updates.jsonl")
	}
	walkLogs(root, &hr.Unreadable, keep, func(file, _ string, info fs.FileInfo) {
		dir := filepath.Dir(file)
		slot := found[dir]
		if slot == nil {
			slot = &files{}
			found[dir] = slot
		}
		if info.ModTime().After(slot.mod) {
			slot.mod = info.ModTime()
		}
		switch info.Name() {
		case "summary.json":
			slot.summary = info
		case "usage.json":
			slot.usage = info
		case "updates.jsonl":
			slot.updates = info
		}
	})

	for _, dir := range slices.Sorted(maps.Keys(found)) {
		slot := found[dir]
		if !freshEnough(slot.mod, since) {
			continue
		}
		read := func(info fs.FileInfo) (g grokState) {
			if info != nil {
				_, err := cache.Read(filepath.Join(dir, info.Name()), info, &g, func(r io.Reader) (int64, error) {
					return g.read(info.Name(), r)
				})
				hr.add(g.Bad, g.Long, err)
			}
			return g
		}
		summary, usage := read(slot.summary), read(slot.usage)
		if len(usage.Turns) == 0 {
			usage = read(slot.updates)
		}
		sess := Session{
			ID:      cmp.Or(summary.ID, usage.ID, filepath.Base(dir)),
			Project: cmp.Or(summary.Project, decodeGrokPath(filepath.Base(filepath.Dir(dir)))),
			Updated: slot.mod.UTC(),
		}
		for _, turn := range usage.Turns {
			// Grok copies the parent's ledger, including completion times.
			if turn.At.Before(summary.Forked) {
				continue
			}
			sess.Tokens = sess.Tokens.Add(turn.Tokens)
			sess.Hours.Add(turn.At, meter.FromTokens(turn.Tokens))
			for _, model := range turn.Models {
				sess.models.add(model)
			}
			if turn.Incomplete {
				hr.Incomplete++
			}
		}
		out = append(out, sess)
	}
	return out, hr
}

type grokState struct {
	ID, Project     string
	Forked          time.Time
	Turns           map[string]grokTurn
	Anon, Bad, Long int
}

type grokTurn struct {
	Tokens     Tokens
	At         time.Time
	Models     modelNames
	Incomplete bool
}

type grokUsage struct {
	InputTokens, OutputTokens, CachedReadTokens, CacheCreationTokens int64
	PrimaryModelID                                                   string
	ModelUsage                                                       map[string]struct{}
	UsageIsIncomplete                                                bool
}

func (u grokUsage) turn(at time.Time) grokTurn {
	var models modelNames
	models.add(u.PrimaryModelID)
	for model := range u.ModelUsage {
		models.add(model)
	}
	// xAI includes cache reads in input, and reasoning in output.
	return grokTurn{At: at, Models: models, Incomplete: u.UsageIsIncomplete, Tokens: Tokens{
		Input: max(u.InputTokens-u.CachedReadTokens, 0), Output: u.OutputTokens,
		CacheRead: u.CachedReadTokens, CacheWrite: u.CacheCreationTokens,
	}}
}

func (g *grokState) read(name string, r io.Reader) (int64, error) {
	if name == "updates.jsonl" {
		if g.Turns == nil {
			g.Turns = map[string]grokTurn{}
		}
		long, tail, err := ScanLines(r, maxLineBytes, g.update, true)
		g.Long += long
		return tail, err
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return -1, err
	}
	if name == "summary.json" {
		var doc struct {
			Info    struct{ ID, Cwd string }
			Created any    `json:"created_at"`
			Parent  string `json:"parent_session_id"`
			Kind    string `json:"session_kind"`
		}
		if json.Unmarshal(body, &doc) != nil {
			g.Bad++
		} else {
			g.ID, g.Project = doc.Info.ID, strings.TrimSpace(doc.Info.Cwd)
			if doc.Kind == "fork" || doc.Parent != "" {
				g.Forked = looseTime(doc.Created)
			}
		}
		return -1, nil
	}
	var doc struct {
		SessionID string
		Turns     []struct {
			grokUsage
			EndedAt string
		}
	}
	if json.Unmarshal(body, &doc) != nil || doc.Turns == nil {
		g.Bad++
		return -1, nil
	}
	g.ID, g.Turns = doc.SessionID, make(map[string]grokTurn, len(doc.Turns))
	for i, turn := range doc.Turns {
		g.Turns[fmt.Sprint(i)] = turn.turn(parseTime(turn.EndedAt))
	}
	return -1, nil
}

func (g *grokState) update(line []byte) {
	if !bytes.Contains(line, []byte(`"turn_completed"`)) {
		return
	}
	var row struct {
		Timestamp any
		Params    struct {
			Update struct {
				SessionUpdate string
				PromptID      string `json:"prompt_id"`
				Usage         *grokUsage
			}
		}
	}
	if json.Unmarshal(line, &row) != nil {
		g.Bad++
		return
	}
	u := row.Params.Update
	if u.SessionUpdate != "turn_completed" || u.Usage == nil {
		return
	}
	prompt := u.PromptID
	if prompt == "" {
		g.Anon++
		prompt = fmt.Sprintf("#%d", g.Anon)
	}
	at := looseTime(row.Timestamp)
	if at.IsZero() {
		at = g.Turns[prompt].At
	}
	g.Turns[prompt] = u.Usage.turn(at)
}

func decodeGrokPath(enc string) string {
	dec, err := url.PathUnescape(enc)
	if err != nil || strings.TrimSpace(dec) == "" {
		return enc
	}
	return dec
}
