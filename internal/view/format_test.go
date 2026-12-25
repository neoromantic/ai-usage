package view

import (
	"reflect"
	"slices"
	"testing"
)

func TestTruncPath(t *testing.T) {
	for _, c := range []struct {
		p    string
		w    int
		want string
	}{
		{"~/src/acme/api", 20, "~/src/acme/api"},
		{"~/orca/workspaces/monorepo/faster-dashboard-queries", 40, "~/orca/…/faster-dashboard-queries"},
		{"~/orca/workspaces/monorepo/fix-x", 30, "~/orca/workspaces/…/fix-x"},
		{"/opt/build/agents/workspace/project", 30, "/opt/build/…/workspace/project"},
		// The middle goes, not the folder after the first that names the
		// project; folders come from the head and the tail in turn.
		{"~/Downloads/Sketchbook_Ёлочка/site/page/img/tests", 37, "~/Downloads/Sketchbook_Ёлочка/…/tests"},
		// A side that does not fit stops; the other goes on.
		{"~/Downloads/Sketchbook_Ёлочка/site/page/img/tests", 36, "~/Downloads/…/site/page/img/tests"},
		// Wide runes count two columns.
		{"~/src/日本語のプロジェクト/lib/core/main", 33, "~/src/日本語のプロジェクト/…/main"},
		// Without the first folder, the root and the last one still fit.
		{"/Users/someone/deep/project-name-that-is-long", 28, "/…/project-name-that-is-long"},
		// Not even the root: the last folder alone.
		{"/Users/someone/deep/project-name-that-is-long", 27, "…/project-name-that-is-long"},
		// Not even that: the middle goes.
		{"~/orca/workspaces/a-very-long-project-folder-name", 30, "~/orca/workspa…ect-folder-name"},
	} {
		if got := truncPath(c.p, c.w, "…"); got != c.want || width(got) > c.w {
			t.Errorf("truncPath(%q, %d) = %q, want %q", c.p, c.w, got, c.want)
		}
	}
}

// TestTruncPaths: paths that would elide alike are shown apart, by the
// start of their last folder, else with more of their head.
func TestTruncPaths(t *testing.T) {
	for _, c := range []struct {
		paths []string
		w     int
		want  []string
	}{
		{[]string{"~/work/old-drafts/acmeinc-pr101-review-2026-01-05", "~/work/old-drafts/acmeinc-pr107-review-2026-01-05", "~/src/app"}, 30,
			[]string{"…/acmeinc-pr101-review-2026-0…", "…/acmeinc-pr107-review-2026-0…", "~/src/app"}},
		// The last folders are alike too: more of the head.
		{[]string{"~/same/deep/a1/proj-long-name", "~/same/deep/b2/proj-long-name"}, 16,
			[]string{"~/same/deep/a…me", "~/same/deep/b…me"}},
		// Paths elided apart stay as they are.
		{[]string{"~/orca/workspaces/monorepo/fix-x", "~/orca/workspaces/monorepo/fix-y"}, 30,
			[]string{"~/orca/workspaces/…/fix-x", "~/orca/workspaces/…/fix-y"}},
	} {
		got := truncPaths(c.paths, c.w, "…")
		if !slices.Equal(got, c.want) {
			t.Errorf("truncPaths(%q, %d) = %q, want %q", c.paths, c.w, got, c.want)
		}
		for _, s := range got {
			if width(s) > c.w {
				t.Errorf("%q is wider than %d", s, c.w)
			}
		}
	}
}

// TestWidth cuts text as a terminal draws it: emoji two columns wide,
// in the Basic Multilingual Plane too, and a character with its modifiers
// as one.
func TestWidth(t *testing.T) {
	for _, c := range []struct {
		s    string
		w    int
		pre  string
		suf  string
		cutE string
	}{
		{"⚡️ci✅", 3, "⚡️c", "i✅", "⚡️…"},
		{"⚡️ci✅", 2, "⚡️", "✅", "…"},
		{"cafés", 4, "café", "afés", "caf…"},
	} {
		if got := prefix(c.s, c.w); got != c.pre {
			t.Errorf("prefix(%q, %d) = %q, want %q", c.s, c.w, got, c.pre)
		}
		if got := suffix(c.s, c.w); got != c.suf {
			t.Errorf("suffix(%q, %d) = %q, want %q", c.s, c.w, got, c.suf)
		}
		if got := truncEnd(c.s, c.w, "…"); got != c.cutE || width(got) > c.w {
			t.Errorf("truncEnd(%q, %d) = %q, want %q", c.s, c.w, got, c.cutE)
		}
	}
}

func TestNameList(t *testing.T) {
	names := []string{"ann-mbp", "bo-laptop", "cy-desk", "dee-air"}
	for _, c := range []struct {
		w    int
		want string
	}{
		{80, "ann-mbp, bo-laptop, cy-desk, dee-air"},
		{25, "ann-mbp, bo-laptop +2"},
		{12, "ann-mbp +3"},
		{8, "ann-… +3"},
	} {
		if got := nameList(names, c.w, "…"); got != c.want || width(got) > c.w {
			t.Errorf("nameList(%d) = %q, want %q", c.w, got, c.want)
		}
	}
}

func TestWrapWords(t *testing.T) {
	const msg = "relay: Post https://relay.example/v1/teams/abcdefghijklmnopqrstuvwxyz/devices/d-1: refused"
	got := wrapWords(msg, 30)
	for _, l := range got {
		if width(l) > 30 {
			t.Errorf("line %q is wider than 30", l)
		}
	}
	// A long word breaks after a slash and loses nothing.
	if want := []string{"relay: Post", "https://relay.example/v1/", "teams/", "abcdefghijklmnopqrstuvwxyz/", "devices/d-1: refused"}; !reflect.DeepEqual(got, want) {
		t.Errorf("wrapWords = %q", got)
	}
	if got := wrapWords("a b c", 30); !reflect.DeepEqual(got, []string{"a b c"}) {
		t.Errorf("short text = %q", got)
	}
}

// TestByBurn: things are in the order of what the page shows for the
// period, values shown alike tie and go by 90 days, then by name.
func TestByBurn(t *testing.T) {
	for n, want := range map[int64]int64{999_999: 1, 1_000_000: 2, 1_500_000: 3} {
		if got := shownValue(n); got != want {
			t.Errorf("shownValue(%d) = %d, want %d", n, got, want)
		}
	}
	type row struct {
		name string
		u    Usage
	}
	rows := []row{
		{"a", Usage{Week: 900_000, Quarter: 1_000_000}},
		{"b", Usage{Week: 100_000, Quarter: 50_000_000}},
		{"c", Usage{Week: 1_200_000, Quarter: 2_000_000}},
		{"d", Usage{Week: 1_400_000, Quarter: 2_000_000}},
		{"e", Usage{Quarter: 90_000_000}},
	}
	slices.SortStableFunc(rows, byBurn(Week, func(r row) Usage { return r.u }, func(r row) string { return r.name }))
	var got []string
	for _, r := range rows {
		got = append(got, r.name)
	}
	// c and d both show 1, and tie on 90 days; b and a both show <1.
	if want := []string{"c", "d", "b", "a", "e"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}
