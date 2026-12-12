package logs

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/neoromantic/ai-usage/internal/meter"
)

// readCodexHomes sums <home>/sessions and <home>/archived_sessions of every
// home together, and records each home's read in reads.
//
// A rollout file is one thread. Its token_count lines carry the thread's
// cumulative total and the usage of the last request, and a request counts
// once, by that last usage. The same (total, last) pair seen again is a
// repeated notification, a fork replaying its parent's history, or the same
// file kept twice. A fork's cumulative total starts at its parent's, so
// neither the replay nor the seeded total is new usage.
//
// Replays are matched within a family of threads linked by the ids in the
// first session_meta, and the thread that started first keeps the request,
// whichever home holds it. A stale file that a fresh thread links to is read
// only for that matching.
//
// Newer Codex also writes a token_usage_record line for each response, before
// the token_count that repeats it. A compaction's record is the one the next
// token_count leaves out, so a record no token_count repeats counts once per
// response id in the family.
//
// A request's tokens go to the hour of the line that counts it, in the thread
// that counts it.
//
// A stale file that a fresh thread names as its parent reports the family's
// session, as it did while it was fresh, so a sub-agent that outlives its
// parent's file does not become a session of its own. Each session lists in
// Folded the threads rolled into it, which a read before that fix, or one
// that could not see the parent, took as sessions of their own.
//
// OpenAI counts cached input inside input_tokens, so cached tokens are moved
// out of Input. token_count lines also carry the rate limits the harness last
// saw; each home's newest reading is kept as a fallback quota reading for
// whoever is logged in at that home.
//
// A thread BB's Account Pooler served ran under whichever account its hub
// picked, not the home's login: its session says it is Pooled, and its
// readings are no home's fallback, nor the session's.
//
// One file linked into several homes, as Orca links each rollout into every
// account's home, is read once, from the first of them. Its readings are no
// home's fallback, since the file does not say which account it ran under;
// the session keeps them, and collect credits them to the account it finds
// served the session.
//
// Codex's thread table names, for some threads, the account that created
// them. With multiple homes a session carries its root thread's account,
// and each home the one that created its newest thread.
func readCodexHomes(homes []string, since time.Time, reads map[string]HomeRead, cacheDir string) []Session {
	r := codexReader{cache: LoadLogCache[codexState](cacheDir, "codex", 1)}
	var files []*codexFile
	stale := map[string]staleCodex{}
	linked := sameFiles{}
	creators := map[string]string{}
	for _, h := range homes {
		fs, hr := r.codexFiles(h, since, stale, linked)
		files = append(files, fs...)
		// Only a session held by multiple homes needs the thread table
		// to decide which account served it.
		if len(homes) == 1 {
			reads[h] = hr
			continue
		}
		th := readCodexThreads(h)
		hr.AccountID = th.newest
		for id, a := range th.creators {
			if _, ok := creators[id]; !ok {
				creators[id] = a
			}
		}
		reads[h] = hr
	}
	files = append(files, r.linkedCodexFiles(files, stale)...)
	if r.decoder != nil {
		r.decoder.Close()
	}
	_ = r.cache.Save()
	markStaleRoots(files)
	sessions := countCodex(files)
	foldFamilies(sessions, creators)
	own := map[string][]*codexFile{}
	for _, f := range files {
		if f.fresh && len(f.mirrors) == 0 && !f.Pooled {
			own[f.home] = append(own[f.home], f)
		}
	}
	for h, fs := range own {
		hr := reads[h]
		hr.Limits = codexLimits(fs)
		reads[h] = hr
	}
	return sessions
}

// codexFiles parses the fresh rollout files of one home and indexes its stale
// ones in stale. A file an earlier home already holds is noted on that one.
func (r *codexReader) codexFiles(home string, since time.Time, stale map[string]staleCodex, linked sameFiles) ([]*codexFile, HomeRead) {
	var out HomeRead
	var files []*codexFile
	for _, leaf := range []string{"sessions", "archived_sessions"} {
		root, err := resolveDir(filepath.Join(home, leaf))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, HomeRead{Err: err}
		}
		files = append(files, r.walkCodex(root, home, since, stale, linked, &out)...)
	}
	return files, out
}

// walkCodex parses the fresh rollout files under root and indexes the stale
// ones by the thread id in their name.
func (r *codexReader) walkCodex(root, home string, since time.Time, stale map[string]staleCodex, linked sameFiles, out *HomeRead) []*codexFile {
	var files []*codexFile
	keep := func(rel string) bool { return isJSONL(strings.TrimSuffix(rel, ".zst")) }
	walkLogs(root, &out.Unreadable, keep, func(file, _ string, info fs.FileInfo) {
		name := strings.TrimSuffix(info.Name(), ".zst")
		if name != info.Name() {
			// A plain sibling wins while Codex compresses or resumes a rollout.
			if _, err := os.Stat(strings.TrimSuffix(file, ".zst")); err == nil {
				return
			}
		}
		if first, ok := linked.find(name, info); ok {
			if first != nil && first.home != home && !slices.Contains(first.mirrors, home) {
				first.mirrors = append(first.mirrors, home)
			}
			return
		}
		if !freshEnough(info.ModTime(), since) {
			linked.add(name, info, nil)
			if id := codexNameID(name); id != "" {
				stale[id] = staleCodex{path: file, home: home, info: info}
			}
			return
		}
		f, err := r.parse(file, info)
		out.add(f.Bad, f.Long, err)
		f.ID = cmp.Or(f.ID, strings.TrimSuffix(name, ".jsonl"))
		f.home = home
		f.updated = info.ModTime().UTC()
		f.fresh = true
		linked.add(name, info, f)
		files = append(files, f)
	})
	return files
}

// staleCodex is a rollout file too old to read for itself: where it is,
// which home holds it, and when it was last written.
type staleCodex struct {
	path, home string
	info       fs.FileInfo
}

// sameFiles finds a file already read under another path, by name and then
// by identity: a hard link, not a copy, is the same file.
type sameFiles map[string][]sameFile

type sameFile struct {
	info fs.FileInfo
	// file is nil for a file that was too old to read.
	file *codexFile
}

func (s sameFiles) find(name string, info fs.FileInfo) (*codexFile, bool) {
	for _, c := range s[name] {
		if os.SameFile(c.info, info) {
			return c.file, true
		}
	}
	return nil, false
}

func (s sameFiles) add(name string, info fs.FileInfo, f *codexFile) {
	s[name] = append(s[name], sameFile{info: info, file: f})
}

// linkedCodexFiles reads stale files that loaded threads name as parent,
// root, or fork source, so a fork of an old thread does not count the history
// it replays. They report no session of their own, unless markStaleRoots
// finds a read thread's parent among them.
func (r *codexReader) linkedCodexFiles(files []*codexFile, stale map[string]staleCodex) []*codexFile {
	loaded := map[string]bool{}
	for _, f := range files {
		loaded[f.ID] = true
	}
	var extra []*codexFile
	queue := append([]*codexFile(nil), files...)
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		for _, id := range f.Links {
			sf, ok := stale[id]
			if !ok || loaded[id] {
				continue
			}
			loaded[id] = true
			// A stale file that fails to parse only loses its matching.
			p, _ := r.parse(sf.path, sf.info)
			if p.ID == "" {
				p.ID = id
			}
			p.home, p.updated = sf.home, sf.info.ModTime().UTC()
			extra = append(extra, p)
			queue = append(queue, p)
		}
	}
	return extra
}

// markStaleRoots marks each stale file that a reported thread names as its
// parent to report too, up its chain of parents, so the family is reported
// under the root it had while every file was fresh.
func markStaleRoots(files []*codexFile) {
	byID := map[string][]*codexFile{}
	for _, f := range files {
		byID[f.ID] = append(byID[f.ID], f)
	}
	for _, f := range files {
		for g := f; g.fresh || g.root; {
			parents := byID[g.Parent]
			if g.Parent == "" || g.Parent == g.ID || len(parents) == 0 || parents[0].fresh || parents[0].root {
				break
			}
			for _, p := range parents {
				p.root = true
			}
			g = parents[0]
		}
	}
}

// countCodex gives each fresh file the requests no earlier thread in its
// family already logged, and merges files of one thread into one session.
func countCodex(files []*codexFile) []Session {
	loaded := map[string]bool{}
	for _, f := range files {
		loaded[f.ID] = true
	}
	for _, family := range codexFamilies(files) {
		countFamily(family, loaded)
	}
	var rows []Session
	for _, f := range files {
		if f.fresh || f.root {
			rows = append(rows, f.session())
		}
	}
	return mergeByID(rows, addCopy)
}

// foldFamilies gives each session that others roll into, as rollup will
// roll them, the ids of those others in Folded, and the account Codex's
// thread table says created it: its own thread's, or else the first of its
// members' that names one. creators may be nil.
func foldFamilies(sessions []Session, creators map[string]string) {
	at := map[string]int{}
	for i, s := range sessions {
		if s.ID != "" {
			at[s.ID] = i
		}
	}
	rootOf := func(i int) int {
		seen := map[int]bool{}
		for !seen[i] {
			seen[i] = true
			j, ok := at[sessions[i].ParentID]
			if sessions[i].ParentID == "" || !ok {
				break
			}
			i = j
		}
		return i
	}
	members := map[int][]int{}
	for i := range sessions {
		r := rootOf(i)
		members[r] = append(members[r], i)
	}
	for r, ms := range members {
		root := &sessions[r]
		root.CreatorAccount = creators[root.ID]
		for _, i := range ms {
			if i == r {
				continue
			}
			root.Folded = append(root.Folded, sessions[i].ID)
			if root.CreatorAccount == "" {
				root.CreatorAccount = creators[sessions[i].ID]
			}
		}
		slices.Sort(root.Folded)
	}
}

// codexFamilies groups the files whose threads link to each other, each
// group in the order its threads started.
func codexFamilies(files []*codexFile) [][]*codexFile {
	fam := unionFind{}
	for _, f := range files {
		fam.add(f.ID)
		for _, id := range f.Links {
			fam.union(f.ID, id)
		}
	}
	at := map[string]int{}
	var families [][]*codexFile
	for _, f := range files {
		root := fam.find(f.ID)
		i, ok := at[root]
		if !ok {
			i = len(families)
			at[root] = i
			families = append(families, nil)
		}
		families[i] = append(families[i], f)
	}
	for _, family := range families {
		slices.SortStableFunc(family, func(x, y *codexFile) int {
			return cmp.Or(x.Start.Compare(y.Start), cmp.Compare(x.ID, y.ID), cmp.Compare(x.path, y.path))
		})
	}
	return families
}

// countFamily gives each file of one family the requests no earlier file in
// it already logged. A fork whose source's file is gone replays history no
// file here holds to match it against: the source's usage, counted while
// its file was there, so none of it is the fork's. loaded is the ids of the
// threads whose files were read.
func countFamily(family []*codexFile, loaded map[string]bool) {
	seen := map[codexEvent]bool{}
	responses := map[string]bool{}
	for _, f := range family {
		lost := f.Source != "" && !loaded[f.Source]
		var prev codexUsage
		for _, c := range f.Events {
			ev := c.Event
			delta := ev.Last
			if !ev.HasLast {
				delta = ev.Total.since(prev)
			}
			prev = ev.Total
			if seen[ev] || (lost && c.Replay) {
				seen[ev] = true
				continue
			}
			seen[ev] = true
			t := delta.tokens()
			f.own = f.own.Add(t)
			f.hours.Add(HourStart(c.Hour), meter.FromTokens(t))
		}
		for _, r := range f.Unrepeated {
			if responses[r.Response] {
				continue
			}
			responses[r.Response] = true
			t := r.Usage.tokens()
			f.own = f.own.Add(t)
			f.hours.Add(HourStart(r.Hour), meter.FromTokens(t))
		}
	}
}

// session is the file's row, with the usage countFamily gave it, and its
// newest reading of the main limit with the other limits read around then.
func (f *codexFile) session() Session {
	s := Session{models: f.Models, ID: f.ID, ParentID: f.Parent, Project: f.Project, Tokens: f.own, Hours: f.hours, Updated: f.updated, Home: f.home, Pooled: f.Pooled}
	if f.Limits[CodexMainLimit] != nil && !f.Pooled {
		s.Limits = codexLimits([]*codexFile{f})
	}
	if len(f.mirrors) > 0 {
		s.Homes = append([]string{f.home}, f.mirrors...)
	}
	return s
}

// unionFind groups thread ids that may share replayed history.
type unionFind map[string]string

func (u unionFind) add(x string) {
	if _, ok := u[x]; !ok {
		u[x] = x
	}
}

func (u unionFind) find(x string) string {
	u.add(x)
	for u[x] != x {
		u[x] = u[u[x]]
		x = u[x]
	}
	return x
}

func (u unionFind) union(a, b string) {
	ra, rb := u.find(a), u.find(b)
	if ra == rb {
		return
	}
	if rb < ra {
		ra, rb = rb, ra
	}
	u[rb] = ra
}
