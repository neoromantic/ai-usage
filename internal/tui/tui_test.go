package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/neoromantic/ai-usage/internal/view"
)

// fakeRender draws a page of n body lines and a matrix of cols columns, each
// 10 cells wide after a 20-cell device column, so the width decides how many
// fit. The header names the report's device.
func fakeRender(n, cols int) func(view.Report, view.Options) view.Page {
	return func(r view.Report, o view.Options) view.Page {
		body := make([]string, n)
		for i := range body {
			body[i] = fmt.Sprintf("line %d", i)
		}
		shown := min(cols-o.MatrixScroll, max(1, (o.Width-20)/10))
		if cols == 0 {
			shown = 0
		}
		return view.Page{
			Header:        r.Collector.DeviceLabel,
			Body:          body,
			MatrixColumns: cols,
			MatrixShown:   shown,
		}
	}
}

func report(label string) view.Report {
	return view.Report{GeneratedAt: time.Date(2026, 9, 23, 17, 38, 0, 0, time.UTC), Collector: view.Collector{DeviceLabel: label}}
}

// model is a view of a 100-line page with a 12-column matrix, sized w×h,
// whose timers fire at once, for immediate to leave out.
func model(t *testing.T, w, h int, c Config) Model {
	t.Helper()
	if c.Render == nil {
		c.Render = fakeRender(100, 12)
	}
	if c.Report.GeneratedAt.IsZero() {
		c.Report = report("leebook")
	}
	m := New(c)
	m.pollEvery, m.spinEvery = 0, 0
	return update(t, m, tea.WindowSizeMsg{Width: w, Height: h})
}

func update(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

// press is the key a terminal sends for s, as Bubble Tea names it.
func press(t *testing.T, s string) tea.KeyPressMsg {
	t.Helper()
	var k tea.KeyPressMsg
	switch s {
	case "up":
		k = tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		k = tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		k = tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		k = tea.KeyPressMsg{Code: tea.KeyRight}
	case "pgup":
		k = tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		k = tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "esc":
		k = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		k = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "backspace":
		k = tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "space":
		k = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "ctrl+c":
		k = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	default:
		k = tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
	}
	if k.String() != s {
		t.Fatalf("press(%q) is %q", s, k.String())
	}
	return k
}

func keys(t *testing.T, m Model, ks ...string) Model {
	t.Helper()
	for _, k := range ks {
		m = update(t, m, press(t, k))
	}
	return m
}

// screen is the view's rows without styles.
func screen(m Model) []string {
	return strings.Split(ansi.Strip(m.View().Content), "\n")
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func refresher() func(context.Context) error { return func(context.Context) error { return nil } }

// teamReport is the view's team fixture: 13 devices on 8 subscriptions.
func teamReport(t *testing.T) view.Report {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "view", "testdata", "team.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r view.Report
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func ansiStrip(ls []string) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = ansi.Strip(l)
	}
	return out
}
