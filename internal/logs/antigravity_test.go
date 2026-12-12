package logs

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestAntigravityReadsOnlyGenerationMetadata(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	root := filepath.Join(home, "antigravity-cli")
	file := filepath.Join(root, "conversations", "abc.db")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("PRAGMA journal_mode=WAL")
	exec("CREATE TABLE steps (step_type INTEGER, metadata BLOB, data BLOB)")
	exec("CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB)")
	exec("CREATE TABLE trajectory_metadata_blob (data BLOB)")
	num := func(n protowire.Number, v int64) []byte {
		return protowire.AppendVarint(protowire.AppendTag(nil, n, protowire.VarintType), uint64(v))
	}
	field := func(n protowire.Number, vs ...[]byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(nil, n, protowire.BytesType), bytes.Join(vs, nil))
	}
	at := mustTime(t, "2026-09-20T10:30:00Z")
	ts := func(t time.Time) []byte { return num(1, t.Unix()) }
	exec("INSERT INTO trajectory_metadata_blob VALUES (?)", field(1, field(1, []byte("file:///work/my%20app"))))
	usage := field(4, num(1, 1175), num(2, 100), num(3, 11), num(4, 7), num(5, 13), num(9, 4), num(10, 7), field(11, []byte("r-1")))
	chat := field(1, usage, field(19, []byte("gemini-fast")), field(2, []byte(secret)))
	for _, i := range []int{0, 1} {
		exec("INSERT INTO gen_metadata VALUES (?,?)", i, chat)
	}
	exec("INSERT INTO steps VALUES (15,?,?)", append(field(1, ts(at)), field(9, field(11, []byte("r-1")))...), secret)
	exec("INSERT INTO steps VALUES (15,?,?)", append(field(1, ts(at.Add(time.Hour))), field(20, num(3, 2))...), secret)
	exec("INSERT INTO gen_metadata VALUES (2,?)", field(1, field(4, num(2, 9), num(9, 2), num(10, 3)), field(21, []byte("Other"))))
	exec("INSERT INTO gen_metadata VALUES (3,?)", field(1, field(4, num(2, 8)), field(9, field(4, ts(at.Add(2*time.Hour))))))
	exec("INSERT INTO gen_metadata VALUES (4,?)", []byte{0x0a, 0xff})
	mustWrite(t, filepath.Join(root, "brain", "abc", ".system_generated", "logs", "transcript_full.jsonl"), `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","input_tokens":9999}`)
	read := func(want Tokens) {
		t.Helper()
		got := Reader{CacheDir: dir}.ReadHomes("antigravity", []string{home}, since)
		if !reflect.DeepEqual(got, ReadHomes("antigravity", []string{home}, since)) {
			t.Fatalf("cached read differs: %+v", got)
		}
		s := byID(t, got, "abc")
		if len(got.Sessions) != 1 || got.Homes[home].Malformed != 1 || s.Project != filepath.FromSlash("/work/my app") || s.Tokens != want || !reflect.DeepEqual(got.Models, []string{"Other", "gemini-fast"}) {
			t.Fatalf("result = %+v", got)
		}
		noLeak(t, got)
		hours := map[string]int64{"2026-09-20T10:30:00Z": 111, "2026-09-20T11:30:00Z": 14, "2026-09-20T12:30:00Z": 8}
		if want.Input == 118 {
			hours["2026-09-20T13:30:00Z"] = 1
		}
		checkHours(t, s, hours)
	}
	want := Tokens{Input: 117, Output: 16, CacheRead: 13, CacheWrite: 7}
	read(want)
	exec("INSERT INTO steps VALUES (15,?,?)", append(field(1, ts(at.Add(3*time.Hour))), field(12, []byte("gen-5"))...), secret)
	exec("INSERT INTO gen_metadata VALUES (5,?)", append(field(1, field(4, num(2, 1))), field(4, []byte("gen-5"))...))
	want.Input++
	read(want)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	read(want)
	read(want)
	sameTree(t, before, tree(t, home))
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		body, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil || bytes.Contains(body, []byte(secret)) || bytes.Contains(body, []byte("r-1")) {
			t.Fatalf("private row data in cache or read failed: %v", err)
		}
	}
}

func TestAntigravityCountsCompletedStepsOnceAcrossMirrors(t *testing.T) {
	home := t.TempDir()
	log := func(root string) string {
		return filepath.Join(home, root, "brain", "xyz", ".system_generated", "logs", "transcript_full.jsonl")
	}
	first := `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","model":"flash","created_at":"2026-09-21T07:15:00Z","input_tokens":4,"output_tokens":3,"cache_read_tokens":15,"cache_write_tokens":1,"content":"` + secret + `"}`
	mustWrite(t, log("antigravity-cli"), first, first, `{"step_index":2,"type":"PLANNER_RESPONSE","status":"RUNNING","input_tokens":9999}`)
	mustWrite(t, log("antigravity-acp"), first)
	r := Reader{CacheDir: t.TempDir()}
	for i := range 2 {
		got := r.ReadHomes("antigravity", []string{home}, since)
		if len(got.Sessions) != 1 || got.Sessions[0].Tokens != (Tokens{Input: 4 + int64(i), Output: 3, CacheRead: 15, CacheWrite: 1}) || !reflect.DeepEqual(got.Models, []string{"flash"}) {
			t.Fatalf("read %d: %+v", i, got)
		}
		noLeak(t, got)
		if i == 0 {
			appendLines(t, log("antigravity-cli"), `{"step_index":2,"type":"PLANNER_RESPONSE","status":"DONE","input_tokens":1}`)
		}
	}
}
