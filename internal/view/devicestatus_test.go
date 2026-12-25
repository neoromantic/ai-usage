package view

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// statusRows are the device names of DEVICES' rows, in order, in either view.
func statusRows(t *testing.T, p Page) []string {
	t.Helper()
	lines := pageSection(p, "DEVICES")
	if len(lines) < 5 {
		t.Fatalf("no DEVICES rows:\n%s", strings.Join(lines, "\n"))
	}
	var names []string
	for _, l := range lines[3 : len(lines)-1] {
		_, rest, _ := strings.Cut(l, " ")
		names = append(names, strings.Fields(rest)[0])
	}
	return names
}

// statusLine is the status view's row of a device, by its name or label.
func statusLine(t *testing.T, p Page, device string) string {
	t.Helper()
	for _, l := range pageSection(p, "DEVICES")[3:] {
		_, rest, _ := strings.Cut(l, " ")
		name, _, _ := strings.Cut(strings.TrimLeft(rest, " "), " ")
		if _, label, _ := strings.Cut(name, "@"); name == device || label == device {
			return l
		}
	}
	t.Fatalf("no row of %s:\n%s", device, strings.Join(pageSection(p, "DEVICES"), "\n"))
	return ""
}

// troubled is the team fixture with bot-e silent since Monday, with the
// error it last reported, and bot-f failing on hermes.
func troubled(t *testing.T) Report {
	r := loadReport(t, "team")
	since := time.Date(2026, 9, 21, 11, 2, 0, 0, time.UTC)
	lost, bad := "codex: not logged in", "hermes: database is locked"
	for i := range r.Team.Devices {
		switch d := &r.Team.Devices[i]; d.Label {
		case "bot-e":
			d.Silent, d.Error, d.CollectedAt = true, &lost, since
		case "bot-f":
			d.Error = &bad
			d.Sources[3].Status, d.Sources[3].Error = "partial", &bad
		}
	}
	return r
}

// TestStatusOrder: the status view has the matrix's rows in the matrix's
// order, for every period, and as many lines, so a device keeps its line
// when the view changes.
func TestStatusOrder(t *testing.T) {
	for name, r := range map[string]Report{"team": troubled(t)} {
		for _, per := range Periods {
			for _, share := range []bool{false, true} {
				o := Options{Width: 120, Loc: sampleZone, Period: per, Share: share}
				grid, status := Render(r, o), Render(r, devices(o))
				if g, s := statusRows(t, grid), statusRows(t, status); !slices.Equal(g, s) {
					t.Errorf("%s by %s: matrix %v, status %v", name, per, g, s)
				}
				if g, s := len(pageSection(grid, "DEVICES")), len(pageSection(status, "DEVICES")); g != s || len(grid.Body) != len(status.Body) {
					t.Errorf("%s by %s: matrix %d lines, status %d", name, per, g, s)
				}
			}
		}
	}
}

// TestStatusTitle counts the devices that fail, are silent, or are behind,
// and leaves out a count of none.
func TestStatusTitle(t *testing.T) {
	title := func(r Report, o Options) string { return pageSection(Render(r, devices(o)), "DEVICES")[0] }
	want := "DEVICES  15 · 2 errors · 2 silent · 4 old · by 7d UTC · M weighted tokens"
	if got := title(troubled(t), Options{Width: 120, Loc: sampleZone}); !strings.HasPrefix(got, want+"  ") || !strings.HasSuffix(got, "usage  ‹status›") {
		t.Errorf("title %q, want %q and the views", got, want)
	}
	// A team with nothing wrong counts nothing.
	r := loadReport(t, "team")
	for i := range r.Team.Devices {
		r.Team.Devices[i].Error, r.Team.Devices[i].Old, r.Team.Devices[i].Silent = nil, false, false
	}
	if got := title(r, Options{Width: 120}); !strings.HasPrefix(got, "DEVICES  15 · by 7d UTC · M weighted tokens  ") {
		t.Errorf("a sound team: %q", got)
	}
}

// longNames is troubled with long names and releases.
func longNames(t *testing.T) Report {
	r := troubled(t)
	for i := range r.Team.Devices {
		d := &r.Team.Devices[i]
		d.CollectorVersion = "v1.4.0-rc.12"
		d.Label += "-with-a-long-name"
	}
	for i := range r.Team.Matrix.Rows {
		r.Team.Matrix.Rows[i].Device += "-with-a-long-name"
	}
	return r
}

// TestStatusNote: a silent device says since when, and the error it last
// reported where it fits; a failing one its error; one behind the latest
// release; a sound one nothing.
func TestStatusNote(t *testing.T) {
	r := troubled(t)
	o := Options{Width: 160, Loc: sampleZone}
	note := func(label string, w int) string {
		t.Helper()
		for _, d := range r.Team.Devices {
			if d.Label == label {
				return newPage(&r, o).deviceNote(d, w).String()
			}
		}
		t.Fatalf("no device %s", label)
		return ""
	}
	for _, c := range []struct {
		label string
		w     int
		want  string
	}{
		{"bot-e", -1, "silent since Mon 14:02 · last error: codex: not logged in"},
		{"bot-e", 52, "silent since Mon 14:02 · last error: codex: not log…"},
		{"bot-e", 48, "silent since Mon 14:02"},
		// Short of room, the note keeps the time whole: since when, then
		// the day, then only that it is silent.
		{"bot-e", 21, "since Mon 14:02"},
		{"bot-e", 16, "since Mon 14:02"},
		{"bot-e", 14, "since Mon"},
		{"bot-e", 8, "silent"},
		{"bot-e", 4, "sil…"},
		{"bot-f", -1, "hermes: database is locked"},
		{"bot-f", 16, "hermes: databas…"},
		// A device that fails and is behind says what fails.
		{"Mac.localdomain", -1, "codex: app-server exited without answering"},
		{"MacBook-Pro-Kim", -1, "update: latest v1.4.2"},
		{"MacBook-Pro-Kim", 20, "latest v1.4.2"},
		{"MacBook-Pro-Kim", 10, "latest v1…"},
		{"srv1", -1, ""},
		{"annbook", -1, ""},
	} {
		if got := note(c.label, c.w); got != c.want {
			t.Errorf("%s in %d: %q, want %q", c.label, c.w, got, c.want)
		}
	}
	// A silent device with no error says only since when.
	botE := &r.Team.Devices[slices.IndexFunc(r.Team.Devices, func(d TeamDevice) bool { return d.Label == "bot-e" })]
	botE.Error = nil
	if got := note("bot-e", -1); got != "silent since Mon 14:02" {
		t.Errorf("silent, no error: %q", got)
	}
	if got := note("bot-e", 16); got != "since Mon 14:02" {
		t.Errorf("silent, no error, in 16: %q", got)
	}
	// Silent for more than six days, it says the date, and short of room
	// the date alone.
	botE.CollectedAt = time.Date(2026, 9, 14, 11, 2, 0, 0, time.UTC)
	for w, want := range map[int]string{-1: "silent since 14 Sep 14:02", 18: "since 14 Sep 14:02", 16: "since 14 Sep"} {
		if got := note("bot-e", w); got != want {
			t.Errorf("silent since a date, in %d: %q, want %q", w, got, want)
		}
	}

	// On the page, bot-e's row is silent, and its age in the silent color.
	p := Render(troubled(t), devices(Options{Width: 160, Loc: sampleZone}))
	if l := statusLine(t, p, "bot-e"); !strings.HasPrefix(l, "~ hermes@bot-e ") || !strings.Contains(l, " 2d 3h ") || !strings.HasSuffix(l, "silent since Mon 14:02 · last error: codex: not logged in") {
		t.Errorf("bot-e: %q", l)
	}
}

// TestStatusNoteUpdate: an old device whose release check fails says why,
// and is an error in ATTENTION; one that has run its release for longer
// than updating takes says for how long it has not updated, and so does
// OLD, but not one that has not run since, or is silent; a failing check on
// a device that is not old is a note alone. A short NOTE keeps some of why
// a check fails.
func TestStatusNoteUpdate(t *testing.T) {
	r := withoutReplaced(loadReport(t, "team"))
	kim := slices.IndexFunc(r.Team.Devices, func(d TeamDevice) bool { return d.Label == "MacBook-Pro-Kim" })
	srv := slices.IndexFunc(r.Team.Devices, func(d TeamDevice) bool { return d.Label == "srv1" })
	behind, timeout := r.GeneratedAt.Add(-26*time.Hour), "update check: github.com did not answer in 30s"
	r.Team.Devices[kim].BehindSince = &behind
	r.Team.Devices[srv].UpdateError = &timeout
	o := Options{Width: 160, Loc: sampleZone}
	note := func(i, w int) string { return newPage(&r, o).deviceNote(r.Team.Devices[i], w).String() }
	for w, want := range map[int]string{-1: "not updated for 1d · latest v1.4.2", 20: "not updated for 1d", 16: "not updated 1d"} {
		if got := note(kim, w); got != want {
			t.Errorf("behind, in %d: %q, want %q", w, got, want)
		}
	}
	for w, want := range map[int]string{-1: "update check failing: github.com did not answer in 30s", 19: "check failing"} {
		if got := note(srv, w); got != want {
			t.Errorf("a failing check on a current device, in %d: %q, want %q", w, got, want)
		}
	}
	if l := statusLine(t, Render(r, devices(Options{Width: 160, Loc: sampleZone})), "srv1"); !strings.Contains(l, "failing: github.com") {
		t.Errorf("srv1 at 160: %q", l)
	}
	old := func() string {
		t.Helper()
		r.Attention = attention(r.Team, r.Collector, r.GeneratedAt)
		got := pageSection(Render(r, Options{Width: 120, Interactive: true}), "ATTENTION")
		if i := slices.IndexFunc(got, func(l string) bool { return strings.HasPrefix(l, " OLD ") }); i >= 0 {
			return got[i]
		}
		t.Fatalf("no OLD in ATTENTION:\n%s", strings.Join(got, "\n"))
		return ""
	}
	if got := old(); got != " OLD         3 devices on old releases  ci@ci-runner-eu-west-build-pool-… +2 · latest v1.4.2 · not updated for up to 1d" {
		t.Errorf("OLD: %q", got)
	}
	// A silent device is silent: OLD does not count its days.
	mac := slices.IndexFunc(r.Team.Devices, func(d TeamDevice) bool { return d.Label == "Mac.localdomain" })
	was, macSince := r.Team.Devices[mac], r.GeneratedAt.Add(-72*time.Hour)
	r.Team.Devices[mac].Silent, r.Team.Devices[mac].CollectedAt, r.Team.Devices[mac].BehindSince = true, r.GeneratedAt.Add(-48*time.Hour), &macSince
	if got := old(); !strings.HasSuffix(got, " · not updated for up to 1d") {
		t.Errorf("OLD with a silent device: %q", got)
	}
	r.Team.Devices[mac] = was
	// Found behind 10 hours ago, but last run 9 hours ago, as a laptop
	// asleep, it has had no run to update in.
	collected := r.Team.Devices[kim].CollectedAt
	r.Team.Devices[kim].CollectedAt, behind = r.GeneratedAt.Add(-9*time.Hour), r.GeneratedAt.Add(-10*time.Hour)
	if got := note(kim, -1); got != "update: latest v1.4.2" {
		t.Errorf("not run since: %q", got)
	}
	if got := old(); strings.Contains(got, "not updated") {
		t.Errorf("OLD, not run since: %q", got)
	}
	r.Team.Devices[kim].CollectedAt, behind = collected, r.GeneratedAt.Add(-26*time.Hour)

	rateLimited := "update check: HTTP 429 from github.com: Too Many Requests"
	r.Team.Devices[kim].UpdateError = &rateLimited
	for w, want := range map[int]string{-1: "update failing: HTTP 429 from github.com: Too Many Requests", 20: "update: HTTP 429 fr…"} {
		if got := note(kim, w); got != want {
			t.Errorf("failing, in %d: %q, want %q", w, got, want)
		}
	}
	var errs []string
	for _, a := range attention(r.Team, r.Collector, r.GeneratedAt) {
		if a.Kind == AttentionError {
			errs = append(errs, a.Devices[0]+": "+a.Message)
		}
	}
	if want := []string{"kim@Mac.localdomain: codex: app-server exited without answering", "sam@MacBook-Pro-Kim: " + rateLimited}; !slices.Equal(errs, want) {
		t.Errorf("errors %q, want %q", errs, want)
	}
	// Behind for less than updating takes, it only says the latest.
	behind = r.GeneratedAt.Add(-3 * time.Hour)
	r.Team.Devices[kim].UpdateError = nil
	if got := note(kim, -1); got != "update: latest v1.4.2" {
		t.Errorf("behind for 3h: %q", got)
	}
}

// TestStatusNoteReplacedLimitGap: a silent device reinstalled as another
// says so, before since when; a release that cannot read the Claude quota,
// or report its update errors, says what it cannot, after being behind; and
// a device that missed runs says its longest gap, last.
func TestStatusNoteReplacedLimitGap(t *testing.T) {
	r := loadReport(t, "team")
	o := Options{Width: 160, Loc: sampleZone}
	find := func(pred func(TeamDevice) bool) int {
		t.Helper()
		i := slices.IndexFunc(r.Team.Devices, pred)
		if i < 0 {
			t.Fatal("no such device")
		}
		return i
	}
	note := func(i, w int) string { return newPage(&r, o).deviceNote(r.Team.Devices[i], w).String() }
	old := find(func(d TeamDevice) bool { return d.ReplacedBy != nil })
	botC := find(func(d TeamDevice) bool { return d.Label == "bot-c" })
	botD := find(func(d TeamDevice) bool { return d.Label == "bot-d" })
	for _, c := range []struct {
		i, w int
		want string
	}{
		{old, -1, "silent since Sun 12:12 · reinstalled as kim@Mac.localdomain"},
		{botC, -1, "gap 12h Sep 22"},
	} {
		if got := note(c.i, c.w); got != c.want {
			t.Errorf("%s in %d: %q, want %q", r.Team.Devices[c.i].Label, c.w, got, c.want)
		}
	}
	r.Team.Devices[botD].Limitations = []string{LimitNoUpdateErrors}
	r.Team.Devices[botC].Limitations = []string{LimitNoClaudeQuota, LimitNoUpdateErrors}
	for _, c := range []struct {
		i, w int
		want string
	}{
		{botC, -1, "cannot read Claude quota"},
		{botD, -1, "does not report update errors"},
	} {
		if got := note(c.i, c.w); got != c.want {
			t.Errorf("%s in %d: %q, want %q", r.Team.Devices[c.i].Label, c.w, got, c.want)
		}
	}
	// Behind, it says so first.
	r.Team.Devices[botC].Old = true
	if got := note(botC, -1); got != "update: latest v1.4.2" {
		t.Errorf("old and limited: %q", got)
	}
	// Sessions through BB's Account Pooler come before a gap.
	r.Team.Devices[botD].Limitations = nil
	r.Team.Devices[botD].Pooled = []string{"claude", "codex"}
	for _, c := range []struct {
		w    int
		want string
	}{
		{-1, "claude, codex via BB's Account Pooler · accounts not exact"},
	} {
		if got := note(botD, c.w); got != c.want {
			t.Errorf("pooled in %d: %q, want %q", c.w, got, c.want)
		}
	}
}

// withoutReplaced is r without the devices reinstalled as another, whose
// silence and empty periods other tests do not expect.
func withoutReplaced(r Report) Report {
	var gone []string
	r.Team.Devices = slices.DeleteFunc(r.Team.Devices, func(d TeamDevice) bool {
		if d.ReplacedBy != nil {
			gone = append(gone, d.Device)
		}
		return d.ReplacedBy != nil
	})
	r.Team.Matrix.Rows = slices.DeleteFunc(r.Team.Matrix.Rows, func(row Row) bool { return slices.Contains(gone, row.DeviceID) })
	return r
}

// TestStatusVia: VIA lists the harnesses a device reads, marks one that
// fails or reads in part with ×, and shows · for none.
func TestStatusVia(t *testing.T) {
	r := withoutReplaced(loadReport(t, "team"))
	for i := range r.Team.Devices {
		d := &r.Team.Devices[i]
		d.Error = nil
		switch d.Label {
		case "bot-a":
			d.Sources[3].Status = "partial"
		case "bot-b":
			for k := range d.Sources {
				d.Sources[k].Status = "skipped"
			}
		case "Mac.localdomain":
			d.Old = false
		}
	}
	p := Render(r, devices(Options{Width: 120, Loc: sampleZone}))
	for label, want := range map[string]string{"Mac.localdomain": "claude, codex ×", "bot-a": "codex, hermes ×", "bot-b": "·"} {
		if l := statusLine(t, p, label); !strings.Contains(l, "  "+want+"  ") {
			t.Errorf("%s: %q, want VIA %q", label, l, want)
		}
	}
	if !strings.Contains(p.Legend, "× error") || !strings.Contains(p.Legend, "· none") {
		t.Errorf("legend %q", p.Legend)
	}
}

// TestStatusViews: one device has USAGE whichever view is asked for.
func TestStatusViews(t *testing.T) {
	single := loadReport(t, "single")
	o := Options{Loc: sampleZone}
	for _, w := range []int{80, 120} {
		o.Width = w
		if a, b := Text(single, o), Text(single, devices(o)); a != b || Render(single, o).DeviceViews {
			t.Errorf("one device at %d: the status view changes the page", w)
		}
	}
}

// The team's tables say UTC after every period but a today that counts
// from local midnight, in the matrix and in the status view alike.
func TestTeamTitlesSayWhichDaysTheyCount(t *testing.T) {
	for _, c := range []struct {
		period        Period
		local         bool
		matrix, state string
	}{
		{Today, true, "15 · today · M weighted tokens", "by today · M weighted tokens"},
		{Today, false, "15 · today UTC · M weighted tokens", "by today UTC · M weighted tokens"},
		{Week, true, "15 · 7d UTC · M weighted tokens", "by 7d UTC · M weighted tokens"},
	} {
		r := loadReport(t, "team")
		r.Team.TodayLocal = c.local
		o := Options{Width: 160, Loc: sampleZone, Period: c.period}
		if got := pageSection(Render(r, o), "DEVICES")[0]; !strings.Contains(got, c.matrix) {
			t.Errorf("%v, local %v: matrix title %q, want %q", c.period, c.local, got, c.matrix)
		}
		if got := pageSection(Render(r, devices(o)), "DEVICES")[0]; !strings.Contains(got, c.state) {
			t.Errorf("%v, local %v: status title %q, want %q", c.period, c.local, got, c.state)
		}
	}
	// The guide says today counts from local midnight only when it does.
	r := loadReport(t, "team")
	if notes := strings.Join(guideNotes(r), "\n"); strings.Contains(notes, "local midnight") {
		t.Errorf("guide notes %q", notes)
	}
	r.Team.TodayLocal = true
	if notes := strings.Join(guideNotes(r), "\n"); !strings.Contains(notes, "team tables count today from your local midnight") {
		t.Errorf("guide notes %q", notes)
	}
}
