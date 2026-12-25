package view

import (
	"slices"
	"strings"
	"testing"
)

// detailText is a detail page as the interactive view shows it, its header
// and its body, one line each.
func detailText(t *testing.T, r Report, o Options, k Pick) string {
	t.Helper()
	o.Interactive = true
	p, ok := Detail(r, o, k)
	if !ok {
		t.Fatalf("no detail of %+v", k)
	}
	return p.Header + "\n" + strings.Join(p.Body, "\n") + "\n"
}

// The fixture's rows the detail tests open.
var (
	annClaude = Pick{Provider: "claude", Label: "ann@acme.dev"}
	kimMac    = Pick{Device: "d-9b1d3f5a7c9e1b3d5f7a9c1e"}
)

// TestPicks: every row the page offers to open is on its line, in either
// view of DEVICES and on a single device, and the static page is the same
// with them.
func TestPicks(t *testing.T) {
	team, single := loadReport(t, "team"), loadReport(t, "single")
	for _, c := range []struct {
		name string
		r    Report
		o    Options
	}{
		{"team", team, Options{Width: 120, Loc: sampleZone, Interactive: true}},
		{"team status", team, devices(Options{Width: 80, Loc: sampleZone, Interactive: true})},
		{"team ascii", team, Options{Width: 80, Loc: sampleZone, Interactive: true, ASCII: true}},
		{"single", single, Options{Width: 120, Loc: sampleZone, Interactive: true}},
	} {
		p := Render(c.r, c.o)
		if len(p.Picks) == 0 {
			t.Fatalf("%s: no picks", c.name)
		}
		last := -1
		devs, accts := 0, 0
		for _, k := range p.Picks {
			if k.Line <= last {
				t.Fatalf("%s: picks out of order at line %d", c.name, k.Line)
			}
			last = k.Line
			line := sgr.ReplaceAllString(p.Body[k.Line], "")
			var name string
			switch {
			case k.Device != "":
				devs++
				d := (&page{r: &c.r}).device(k.Device, "")
				if d == nil {
					t.Fatalf("%s: pick of no device %q", c.name, k.Device)
				}
				name = d.Name
			default:
				accts++
				a := accountOf(&c.r.Team, k.Provider, k.Label)
				if s := c.r.Cost.Subscription(k.Provider, k.Label); a == nil && s != nil {
					// A subscription only COST has, as no device has it.
					a = costStub(s)
				}
				if a == nil {
					t.Fatalf("%s: pick of no account %+v", c.name, k)
				}
				name = shortID(a.Label)
				if !strings.Contains(line, name) {
					name = a.Name
				}
			}
			if c.o.ASCII {
				name = (&page{o: c.o}).txt(name)
			}
			if !strings.Contains(line, prefix(name, 12)) {
				t.Errorf("%s: line %d does not name %q: %q", c.name, k.Line, name, line)
			}
			if _, ok := Detail(c.r, c.o, k); !ok {
				t.Errorf("%s: %+v opens nothing", c.name, k)
			}
		}
		if accts == 0 || len(c.r.Team.Devices) > 1 && devs < len(c.r.Team.Matrix.Rows) {
			t.Errorf("%s: %d accounts and %d devices to pick", c.name, accts, devs)
		}
	}
	if _, ok := Detail(team, Options{}, Pick{Device: "d-gone"}); ok {
		t.Fatal("a device not in the report has a detail")
	}
	if _, ok := Detail(team, Options{}, Pick{Provider: "claude", Label: "gone@acme.dev"}); ok {
		t.Fatal("an account not in the report has a detail")
	}
}

// TestDetailLines: a detail keeps the page's line contract at every tier,
// in every period, in ASCII, and without color, for every row it opens.
// The text is the same with color and without, so ASCII is drawn in color
// and the rest without, and each check of checkLines sees its own.
func TestDetailLines(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"team", "single"} {
		r := loadReport(t, name)
		for _, k := range opened(Render(r, Options{Width: 120, Interactive: true}).Picks) {
			for i, w := range []int{80, 99, 120, 160} {
				for _, ascii := range []bool{false, true} {
					o := Options{Width: w, ASCII: ascii, Color: ascii, Loc: sampleZone, Period: Periods[i]}
					checkLines(t, name, o, detailText(t, r, o, k))
				}
			}
		}
	}
}

// opened are the details picks open, each once: an account's rows in
// ATTENTION, SUBSCRIPTIONS, and UTILIZATION open the same one.
func opened(picks []Pick) []Pick {
	var out []Pick
	for _, k := range picks {
		if !slices.ContainsFunc(out, k.Same) {
			out = append(out, k)
		}
	}
	return out
}

// TestDetailTotalShare: an account's TOTAL claims no share of a period it
// has no tokens in.
func TestDetailTotalShare(t *testing.T) {
	seen := false
	for _, name := range []string{"team", "single"} {
		r := loadReport(t, name)
		for _, per := range Periods {
			o := Options{Width: 160, Loc: sampleZone, Period: per}
			for _, k := range opened(Render(r, Options{Width: 120, Interactive: true}).Picks) {
				if k.Device != "" {
					continue
				}
				text := sgr.ReplaceAllString(detailText(t, r, o, k), "")
				i := strings.Index(text, "\nDEVICES  ")
				if i < 0 {
					continue
				}
				col := r.Team.Matrix.Columns[slices.IndexFunc(r.Team.Matrix.Columns, func(c Column) bool { return !c.NoQuota && c.Provider == k.Provider && c.Label == k.Label })]
				total := strings.Fields(text[i+strings.Index(text[i:], "\n  TOTAL"):])
				if share := total[slices.Index(total, "TOTAL")+len(Periods)+1]; per.Of(col.Burn) == 0 {
					seen = true
					if share != "·" {
						t.Errorf("%s %v %+v: TOTAL of no tokens has a share of %s:\n%s", name, per, k, share, text)
					}
				}
			}
		}
	}
	if !seen {
		t.Fatal("the fixtures test too little: no account has a period without tokens")
	}
}

// TestAttentionPicksDevice: each ATTENTION line about one device opens it,
// found by the device's name, or by its label in a report saved before
// names.
func TestAttentionPicksDevice(t *testing.T) {
	for _, old := range []bool{false, true} {
		team := loadReport(t, "team")
		want := 0
		for i, a := range team.Attention {
			if a.Account == "" && (a.DeviceID != "" || len(a.Devices) == 1) {
				want++
			}
			for j, n := range a.Devices {
				if d := (&page{r: &team}).device("", n); old && d != nil {
					team.Attention[i].Devices[j] = d.Label
				}
			}
		}
		p := Render(team, Options{Width: 120, Loc: sampleZone, Interactive: true})
		head := slices.IndexFunc(p.Body, func(l string) bool { return strings.HasPrefix(sgr.ReplaceAllString(l, ""), "ATTENTION") })
		got := 0
		for _, k := range p.Picks {
			if k.Device != "" && k.Line > head && k.Line <= head+len(team.Attention) {
				got++
			}
		}
		if want < 2 || got != want {
			t.Errorf("old report %v: %d ATTENTION lines about one device, %d open it", old, want, got)
		}
	}
}
