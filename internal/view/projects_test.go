package view

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestProjectPathsArePrintable draws a project whose folder's name carries
// escapes and a carriage return: none of them reaches the terminal.
func TestProjectPathsArePrintable(t *testing.T) {
	r := loadReport(t, "team")
	r.Projects[0].Path = "/Users/ann/src/x\x1b]52;c;ZWNobyBoaQ==\x07y"
	r.Projects[1].Path = "/Users/ann/src/\x1b[2Jwipe\rover"
	for _, o := range []Options{
		{Width: 120, Loc: sampleZone, Color: true},
		{Width: 120, Loc: sampleZone, ASCII: true},
	} {
		out := sgr.ReplaceAllString(Text(r, o), "")
		for _, c := range []string{"\x1b", "\x07", "\r"} {
			if strings.Contains(out, c) {
				t.Errorf("%+v: the page carries %q", o, c)
			}
		}
		if !strings.Contains(out, "~/src/x ]52;c;ZWNobyBoaQ== y") {
			t.Errorf("%+v: the path is not shown with spaces for its control characters:\n%s", o, out)
		}
	}
}

// projectsReport is a report of this device's projects alone, as of now,
// the ledger holding claude since 20 days and codex since 89.
func projectsReport(ps ...Project) Report {
	r := Report{GeneratedAt: now, Projects: ps}
	r.Collector.DeviceLabel = "annbook"
	r.Providers = []Provider{
		{Provider: "claude", CoveredSince: tp(now.Add(-20 * 24 * time.Hour))},
		{Provider: "codex", CoveredSince: tp(now.Add(-89 * 24 * time.Hour))},
	}
	return r
}

func burned(week, quarter int64) Usage {
	return Usage{Today: week / 7, Week: week, Month: quarter, Quarter: quarter}
}

// TestProjectsTopTen: the top 10 are by the burn shown for the period, and
// projects shown alike, as <1, go by 90 days.
func TestProjectsTopTen(t *testing.T) {
	var ps []Project
	for i := range 9 {
		ps = append(ps, Project{Path: "/p/big" + strconv.Itoa(i), Burn: burned(int64(i+2)*1_000_000, 90_000_000), Providers: []string{"codex"}})
	}
	ps = append(ps,
		Project{Path: "/p/busy-now", Burn: burned(900_000, 1_000_000), Providers: []string{"codex"}},
		Project{Path: "/p/busy-quarter", Burn: burned(100_000, 50_000_000), Providers: []string{"codex"}})
	sec := strings.Join(pageSection(Render(projectsReport(ps...), Options{Width: 100, Loc: time.UTC}), "PROJECTS"), "\n")
	if !strings.Contains(sec, "/p/busy-quarter") || strings.Contains(sec, "/p/busy-now") || !strings.Contains(sec, "+ 1 more") {
		t.Fatalf("top ten:\n%s", sec)
	}
}

// TestProjectsSessionsInPeriod: SESS counts the sessions active in the
// period, and none as none.
func TestProjectsSessionsInPeriod(t *testing.T) {
	r := projectsReport(Project{Path: "/p/app", Sessions: 4, Burn: burned(7_000_000, 9_000_000), Providers: []string{"codex"},
		Active: Counts{Today: 0, Week: 2, Month: 3, Quarter: 4}})
	for per, want := range map[Period]string{Today: "·", Week: "2", Month: "3", Quarter: "4"} {
		sec := pageSection(Render(r, Options{Width: 100, Loc: time.UTC, Period: per}), "PROJECTS")
		head, row := strings.Fields(sec[1]), strings.Fields(sec[2])
		if i := slices.Index(head, "SESS"); i < 0 || row[i] != want {
			t.Errorf("by %s: %v under %v, want SESS %s", per, row, head, want)
		}
	}
}

// TestProjectsCoverage: where the ledger holds less than 85 days of a
// provider, the title says since when; of two, the second's note goes first
// where the title is too wide.
func TestProjectsCoverage(t *testing.T) {
	r := projectsReport(
		Project{Path: "/p/claude", Burn: burned(7_000_000, 30_000_000), Providers: []string{"codex", "claude"}},
		Project{Path: "/p/codex", Burn: burned(5_000_000, 40_000_000), Providers: []string{"codex"}})
	o := Options{Width: 100, Loc: time.UTC}
	if title := pageSection(Render(r, o), "PROJECTS")[0]; title != "PROJECTS  annbook · by 7d · M weighted tokens · claude since Aug 12" {
		t.Errorf("title %q", title)
	}
	// Every provider covers 85 days: no note, nothing dim.
	full := r
	full.Providers = []Provider{{Provider: "claude", CoveredSince: tp(now.Add(-85 * 24 * time.Hour))}}
	if title := pageSection(Render(full, o), "PROJECTS")[0]; title != "PROJECTS  annbook · by 7d · M weighted tokens" {
		t.Errorf("title %q", title)
	}
	// Of two providers short, the second's note goes first.
	r.Providers[1].CoveredSince = tp(now.Add(-10 * 24 * time.Hour))
	for w, want := range map[int]string{
		100: "PROJECTS  annbook · by 7d · M weighted tokens · claude since Aug 12 · codex since Aug 22",
		80:  "PROJECTS  annbook · by 7d · M weighted tokens · claude since Aug 12",
	} {
		if title := pageSection(Render(r, Options{Width: w, Loc: time.UTC}), "PROJECTS")[0]; title != want {
			t.Errorf("two short at %d: title %q, want %q", w, title, want)
		}
	}
}
