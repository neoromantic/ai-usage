package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/neoromantic/ai-usage/internal/view"
)

func TestDisplayFlags(t *testing.T) {
	hermetic(t)
	d := newDevice(t)
	d.claude("11111111-aaaa", "/work/app", 1)
	d.ok("collect", "--quiet", "--offline")

	// A pipe gets no escapes unless asked.
	if out := d.ok("report"); strings.Contains(out, "\x1b") {
		t.Fatalf("default report:\n%s", out)
	}

	// --json ignores the display flags.
	var r view.Report
	if err := json.Unmarshal([]byte(d.ok("report", "--json", "--color=always", "--projects", "--devices", "--width", "120")), &r); err != nil || r.SchemaVersion != view.SchemaVersion {
		t.Fatalf("--json with display flags: %v", err)
	}
}

func TestDisplayFlagErrors(t *testing.T) {
	hermetic(t)
	d := newDevice(t)
	if r := d.run("", "--offline", "--color=sometimes"); r.code != 2 || !helpShown(r.stderr) {
		t.Fatalf("exit %d, stderr %q", r.code, r.stderr)
	}
	// Bad flags are refused before anything is collected.
	if _, err := os.Stat(d.dir); !os.IsNotExist(err) {
		t.Fatalf("a refused run wrote to %s: %v", d.dir, err)
	}
}
