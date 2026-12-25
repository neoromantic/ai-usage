package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/neoromantic/ai-usage/internal/view"
)

func TestPills(t *testing.T) {
	m := model(t, 120, 30, Config{Options: view.Options{ASCII: true}})
	for _, r := range ansi.Strip(m.View().Content) {
		if r >= 0x80 {
			t.Fatalf("ascii view has %q", r)
		}
	}
}

func TestPeriods(t *testing.T) {
	m := model(t, 120, 30, Config{})
	for _, want := range []string{"30d", "90d", "today", "7d", "30d"} {
		m = keys(t, m, "p")
		if got := m.opts.Period.String(); got != want {
			t.Fatalf("p: %s, want %s", got, want)
		}
	}
	for k, want := range map[string]view.Period{"1": view.Today, "7": view.Week, "3": view.Month, "9": view.Quarter} {
		if got := keys(t, m, k).opts.Period; got != want {
			t.Fatalf("%s picks %s, want %s", k, got, want)
		}
	}
}

func TestShare(t *testing.T) {
	m := model(t, 120, 30, Config{})
	m = keys(t, m, "%")
	if !m.opts.Share {
		t.Fatalf("%% did not turn share on")
	}
	if m = keys(t, m, "%"); m.opts.Share {
		t.Fatal("%% did not turn share off")
	}
	// Without a matrix, % does nothing.
	m = model(t, 120, 30, Config{Render: fakeRender(100, 0)})
	if m = keys(t, m, "%"); m.opts.Share {
		t.Fatalf("share without a matrix")
	}
	// A matrix gone in share mode, as after a refresh that left one
	// device: % still leaves share mode.
	noQuota := func(r view.Report, o view.Options) view.Page {
		if o.Share {
			return fakeRender(100, 0)(r, o)
		}
		return fakeRender(100, 1)(r, o)
	}
	m = keys(t, model(t, 120, 30, Config{Render: noQuota}), "%")
	if !m.opts.Share {
		t.Fatalf("share of NO QUOTA only: %v", m.opts.Share)
	}
	if m = keys(t, m, "%"); m.opts.Share {
		t.Fatalf("%% did not leave share mode")
	}
}

// viewsRender is fakeRender for a team whose DEVICES has both views: the
// status view has no matrix.
func viewsRender(n, cols int) func(view.Report, view.Options) view.Page {
	return func(r view.Report, o view.Options) view.Page {
		c := cols
		if o.DeviceStatus {
			c = 0
		}
		p := fakeRender(n, c)(r, o)
		p.DeviceViews = true
		return p
	}
}

// TestDeviceViews: s steps between the matrix and the status view, which
// has no share and no sideways scroll, keeps the page's top and the
// matrix's scroll, and takes the period keys.
func TestDeviceViews(t *testing.T) {
	m := model(t, 120, 30, Config{Render: viewsRender(100, 12), Refresh: refresher()})
	m = keys(t, m, "j", "j", "j", "right", "right")
	m = keys(t, m, "s")
	if !m.opts.DeviceStatus {
		t.Fatal("s did not show the status view")
	}
	if m.top != 3 || m.opts.MatrixScroll != 2 {
		t.Fatalf("s moved the page: top %d, matrix scroll %d", m.top, m.opts.MatrixScroll)
	}
	// % and sideways do nothing here; the period keys work.
	m = keys(t, m, "%", "left", "h", "p", "9")
	m = update(t, m, tea.MouseWheelMsg{Button: tea.MouseWheelUp, Mod: tea.ModShift})
	if m.opts.Share || m.opts.MatrixScroll != 2 || m.opts.Period != view.Quarter {
		t.Fatalf("keys in status: share %v, scroll %d, period %s", m.opts.Share, m.opts.MatrixScroll, m.opts.Period)
	}
	// Back to the matrix, as it was scrolled.
	m = keys(t, m, "s")
	if m.opts.DeviceStatus || m.opts.MatrixScroll != 2 || m.top != 3 {
		t.Fatalf("back: status %v, scroll %d, top %d", m.opts.DeviceStatus, m.opts.MatrixScroll, m.top)
	}
	// In share mode, the status view keeps the mode.
	m = keys(t, m, "%", "s")
	if !m.opts.Share {
		t.Fatal("the status view dropped share mode")
	}
	// One device has one view: s does nothing.
	if m = keys(t, model(t, 120, 30, Config{}), "s"); m.opts.DeviceStatus {
		t.Fatal("s switched the view of a single device")
	}
}
