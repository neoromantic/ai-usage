package main

import (
	"strings"
	"testing"
)

func TestRelayCommands(t *testing.T) {
	hermetic(t)
	d := newDevice(t)
	if out := d.ok("relay", "show"); !strings.Contains(out, "no relay") {
		t.Fatalf("show = %q", out)
	}
	d.ok("relay", "set", " https://relay.example.test/ ")
	if out := d.ok("relay"); out != "https://relay.example.test\n" {
		t.Fatalf("show = %q", out)
	}
	for _, bad := range []string{"ftp://relay.example.test", "https://", "https://relay.example.test/?team=x"} {
		if r := d.run("", "relay", "set", bad); r.code != 2 {
			t.Fatalf("relay set %q: exit %d", bad, r.code)
		}
	}
	if d.config().Relay != "https://relay.example.test" {
		t.Fatal("a rejected URL changed the config")
	}
	t.Setenv("AI_USAGE_RELAY", "http://127.0.0.1:9")
	if out := d.ok("relay", "show"); out != "http://127.0.0.1:9\n" {
		t.Fatalf("show with AI_USAGE_RELAY = %q", out)
	}
	t.Setenv("AI_USAGE_RELAY", "")
	d.ok("relay", "clear")
	if out := d.ok("relay", "show"); !strings.Contains(out, "no relay") {
		t.Fatalf("show after clear = %q", out)
	}

	defaultRelay = "https://default.example.test"
	if out := d.ok("relay", "clear"); !strings.Contains(out, "https://default.example.test") {
		t.Fatalf("clear with a built-in relay = %q", out)
	}
	defaultRelay = ""

	r := d.run("", "team", "forget-device", "d-0123456789abcdef01234567")
	if r.code != 1 || !strings.Contains(r.stderr, "no relay") {
		t.Fatalf("forget-device without a relay: exit %d, %q", r.code, r.stderr)
	}
}
