package logs

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Each step checks the whole result (including ownership, hours, limits and
// diagnostics) against a fresh read, and counts only bytes fed to the parser.
func TestCodexCache(t *testing.T) {
	home, second, dir := t.TempDir(), t.TempDir(), t.TempDir()
	homes := []string{home, second}
	read := func(want int64) Result {
		t.Helper()
		before := codexParsed.Load()
		got := Reader{CacheDir: dir}.ReadHomes("codex", homes, since)
		if n := codexParsed.Load() - before; n != want {
			t.Fatalf("parsed %d bytes, want %d", n, want)
		}
		if full := ReadHomes("codex", homes, since); !reflect.DeepEqual(got, full) {
			t.Fatalf("cached %+v\nfull %+v", got, full)
		}
		return got
	}
	main := rollout(home, "sessions", "20", rootID)
	other := rollout(second, "archived_sessions", "20", kidA)
	mustWrite(t, main, rootLines...)
	mustWrite(t, other, cxMeta{at: "2026-09-20T11:00:00Z", id: kidA, cwd: "/work/test"}.String(),
		cxTotal("2026-09-20T11:00:05Z", u{20, 2, 3}), `{"type":"token_count"`)
	ageFile(t, main, now.Add(-time.Hour))
	ageFile(t, other, since)
	read(sizes(t, main, other))
	got := read(0)
	if byID(t, got, rootID).Tokens != rootOwn || got.Homes[second].Malformed != 1 || got.Homes[home].Limits.Windows[0].Percent != 12 {
		t.Fatalf("read = %+v", got)
	}

	// One response is complete, its matching notification only half written.
	last := u{25, 5, 2}
	line := cxCount("2026-09-21T12:00:00Z", u{2525, 1905, 82}, last)
	part := line[:len(line)/2]
	record := cxRecord("2026-09-21T11:59:59Z", rootID, "response-1", last)
	f, err := os.OpenFile(main, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	n, err := f.WriteString(record + "\n" + part)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	want := rootOwn.Add(Tokens{Input: 20, CacheRead: 5, Output: 2})
	got = read(int64(n))
	if byID(t, got, rootID).Tokens != want || got.Homes[home].Malformed != 0 {
		t.Fatalf("pending read = %+v", got)
	}
	read(0)
	added := appendLines(t, main, line[len(part):], cxLimits("2026-09-21T12:01:00Z", `{"primary":{"used_percent":27,"window_minutes":300}}`))
	got = read(added + int64(len(part)))
	if byID(t, got, rootID).Tokens != want || got.Homes[home].Limits.Windows[0].Percent != 27 {
		t.Fatalf("after append = %+v", got)
	}
	read(0)
	archive := filepath.Join(home, "archived_sessions", filepath.Base(main))
	if err := os.MkdirAll(filepath.Dir(archive), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(main, archive); err != nil {
		t.Fatal(err)
	}
	moved := int64(0)
	if runtime.GOOS == "windows" {
		moved = sizes(t, archive)
	}
	read(moved)

	// A new fork and a copy in another home replay cached history.
	fork := rollout(second, "sessions", "21", forkID)
	mustWrite(t, fork, cxMeta{at: "2026-09-21T13:00:00Z", id: forkID, extra: `,"forked_from_id":"` + rootID + `"`}.String(),
		rootLines[3], line, cxCount("2026-09-21T13:01:00Z", u{2535, 1905, 83}, u{10, 0, 1}))
	copyPath := rollout(second, "sessions", "20", rootID)
	mustWrite(t, copyPath, rootLines...)
	got = read(sizes(t, fork, copyPath))
	if byID(t, got, rootID).Tokens != want || byID(t, got, forkID).Tokens != (Tokens{Input: 10, Output: 1}) {
		t.Fatalf("fork and copy = %+v", got)
	}
	read(0)
	b, err := os.ReadFile(filepath.Join(dir, "codex-v1.gob"))
	if err != nil || bytes.Contains(b, []byte(secret)) || bytes.Contains(b, []byte("base_instructions")) {
		t.Fatalf("cache contains private text, or %v", err)
	}
	// Moving the boundary drops only the unlinked old file.
	got = Reader{CacheDir: dir}.ReadHomes("codex", homes, since.Add(time.Second))
	if got.Homes[second].Malformed != 0 || !reflect.DeepEqual(got, ReadHomes("codex", homes, since.Add(time.Second))) {
		t.Fatalf("shifted window = %+v", got)
	}
}

func TestCodexCacheInvalidation(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	r := Reader{CacheDir: dir}
	path := rollout(home, "sessions", "20", rootID)
	static := rollout(home, "archived_sessions", "20", kidB)
	mustWrite(t, static, cxTotal("2026-09-20T10:00:00Z", u{5, 0, 1}))
	mustWrite(t, path, rootLines...)
	r.ReadHomes("codex", []string{home}, since)
	check := func() {
		t.Helper()
		before := codexParsed.Load()
		got := r.ReadHomes("codex", []string{home}, since)
		if n := codexParsed.Load() - before; n != sizes(t, path) || !reflect.DeepEqual(got, ReadHomes("codex", []string{home}, since)) {
			t.Fatalf("rebuilt %d bytes, got %+v", n, got)
		}
	}
	mustWrite(t, path, rootLines[:4]...)
	check()
	// A same-length edit followed by an append is not an append.
	rewrite := strings.Replace(rootLines[0], "/work/app", "/work/new", 1)
	mustWrite(t, path, rewrite, rootLines[1], rootLines[2], rootLines[3], rootLines[4])
	check()
	// A replacement with the same size and mtime.
	ageFile(t, path, now)
	r.ReadHomes("codex", []string{home}, since)
	mustWrite(t, path+".new", rootLines[:5]...)
	ageFile(t, path+".new", now)
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	check()
	// Rewrite outside all three samples and restore the mtime. Unix
	// ctime still distinguishes the edit from an unchanged archive.
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		pad := `{"type":"message","text":"` + strings.Repeat("x", 2048) + `"}`
		mustWrite(t, path, pad, rootLines[0], pad, pad, pad)
		ageFile(t, path, now)
		r.ReadHomes("codex", []string{home}, since)
		mustWrite(t, path, pad, rewrite, pad, pad, pad)
		ageFile(t, path, now)
		check()
	}
	// A complete last value without a newline counts exactly once.
	if err := os.WriteFile(path, []byte(strings.Join(rootLines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	got := r.ReadHomes("codex", []string{home}, since)
	if byID(t, got, rootID).Tokens != rootOwn {
		t.Fatal(got)
	}
	appendLines(t, path, "")
	check()
	mustWrite(t, filepath.Join(dir, "codex-v1.gob"), "interrupted write")
	if got := r.ReadHomes("codex", []string{home}, since); !reflect.DeepEqual(got, ReadHomes("codex", []string{home}, since)) {
		t.Fatal(got)
	}
}

func TestCompressedCodexRollouts(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	path := rollout(home, "archived_sessions", "20", rootID)
	mustWrite(t, path, rootLines...)
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	data := enc.EncodeAll([]byte(strings.Join(rootLines, "\n")+"\n"), nil)
	if err := os.WriteFile(path+".zst", data, 0o600); err != nil {
		t.Fatal(err)
	}
	r := Reader{CacheDir: dir}
	mustWrite(t, path, rootLines[:4]...)
	if got := byID(t, r.ReadHomes("codex", []string{home}, since), rootID); got.Tokens.Output != 50 {
		t.Fatalf("plain sibling = %+v", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		before := codexParsed.Load()
		got := r.ReadHomes("codex", []string{home}, since)
		if byID(t, got, rootID).Tokens != rootOwn || got.Homes[home].Limits.Windows[0].Percent != 12 || (i == 1 && codexParsed.Load() != before) {
			t.Fatalf("compressed read %d = %+v", i, got)
		}
	}
	mustWrite(t, path+".zst", "not a frame")
	if got := r.ReadHomes("codex", []string{home}, since); got.Homes[home].Unreadable != 1 {
		t.Fatalf("corrupt frame = %+v", got)
	}
}
