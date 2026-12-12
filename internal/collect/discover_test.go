package collect

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestDiscoverAndRemember(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	defCodex := filepath.Join(home, ".codex")
	envCodex := filepath.Join(root, "codex-env")
	oldCodex := filepath.Join(root, "codex-old")
	mkdirs(t, defCodex, envCodex, oldCodex)
	env := map[string]string{
		"CODEX_HOME":        envCodex + string(filepath.Separator), // cleaned
		"CLAUDE_CONFIG_DIR": filepath.Join(root, "missing"),        // not a directory: left out
	}
	remembered := map[string][]string{"codex": {oldCodex, envCodex, filepath.Join(root, "gone")}}
	got := Discover(home, func(k string) string { return env[k] }, remembered)
	want := map[string][]string{"codex": {defCodex, envCodex, oldCodex}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Discover = %v, want %v", got, want)
	}

	next, changed := Remember(nil, home, got)
	if !changed || !reflect.DeepEqual(next, map[string][]string{"codex": {envCodex, oldCodex}}) {
		t.Fatalf("Remember = %v, %v", next, changed)
	}
	if _, changed := Remember(next, home, got); changed {
		t.Fatal("remembering the same homes again reported a change")
	}
}

func TestDiscoverFindsHermesProfiles(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	def := filepath.Join(home, ".hermes")
	work := filepath.Join(def, "profiles", "work")
	empty := filepath.Join(def, "profiles", "empty") // no usage yet
	deleted := filepath.Join(def, "profiles", ".deleted")
	other := filepath.Join(root, "hermes-root")
	otherProf := filepath.Join(other, "profiles", "lab")
	mkdirs(t, def, work, empty, deleted, other, otherProf)
	hermesProfile(t, work)
	hermesProfile(t, deleted)
	hermesProfile(t, otherProf)

	env := map[string]string{"HERMES_HOME": other}
	got := Discover(home, func(k string) string { return env[k] }, nil)
	if want := []string{def, other, otherProf, work}; !reflect.DeepEqual(got["hermes"], want) {
		t.Fatalf("hermes homes = %v, want %v", got["hermes"], want)
	}
	// Profiles are found again through their root and are not remembered.
	next, _ := Remember(nil, home, got)
	if want := []string{other}; !reflect.DeepEqual(next["hermes"], want) {
		t.Fatalf("remembered = %v, want %v", next["hermes"], want)
	}
	// HERMES_HOME naming the profile itself: found, and not remembered either.
	env["HERMES_HOME"] = work
	got = Discover(home, func(k string) string { return env[k] }, nil)
	if want := []string{def, work}; !reflect.DeepEqual(got["hermes"], want) {
		t.Fatalf("hermes homes = %v, want %v", got["hermes"], want)
	}
	if next, changed := Remember(nil, home, got); changed {
		t.Fatalf("remembered %v", next)
	}
}

func TestRememberEnvKeepsClaudeConfigDirVerbatim(t *testing.T) {
	root := t.TempDir()
	def := filepath.Join(root, ".claude")
	work := filepath.Join(root, "claude-work")
	found := map[string][]string{"claude": {def, work}}
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }

	// The default home named explicitly is kept, trailing slash and all.
	env["CLAUDE_CONFIG_DIR"] = def + string(filepath.Separator)
	got, changed := RememberEnv(nil, getenv, found)
	if !changed || got["claude"][def] != def+string(filepath.Separator) {
		t.Fatalf("remembered = %v, %v", got, changed)
	}
	if _, changed := RememberEnv(got, getenv, found); changed {
		t.Fatal("the same value changed the config again")
	}

	// A second home is added beside it; a new spelling replaces the old.
	env["CLAUDE_CONFIG_DIR"] = work
	got, _ = RememberEnv(got, getenv, found)
	env["CLAUDE_CONFIG_DIR"] = def
	got, changed = RememberEnv(got, getenv, found)
	want := map[string]map[string]string{"claude": {def: def, work: work}}
	if !changed || !reflect.DeepEqual(got, want) {
		t.Fatalf("remembered = %v, want %v", got, want)
	}

	// A relative value, or one naming no home found, is not kept.
	for _, v := range []string{"rel-claude", filepath.Join(root, "missing")} {
		env["CLAUDE_CONFIG_DIR"] = v
		if _, changed := RememberEnv(got, getenv, found); changed {
			t.Fatalf("%q was remembered", v)
		}
	}
}

func TestDiscoverAntigravityDoesNotClaimGeminiCLI(t *testing.T) {
	user, other := t.TempDir(), t.TempDir()
	home := filepath.Join(user, ".gemini")
	mkdirs(t, filepath.Join(home, "tmp"), filepath.Join(other, "antigravity-acp"))
	remembered := map[string][]string{"antigravity": {other}}
	find := func() []string {
		return Discover(user, func(string) string { return "" }, remembered)["antigravity"]
	}
	if got := find(); !reflect.DeepEqual(got, []string{other}) {
		t.Fatalf("Gemini only: %q", got)
	}
	mkdirs(t, filepath.Join(home, "antigravity-cli"))
	if got := find(); !reflect.DeepEqual(got, []string{home, other}) {
		t.Fatalf("Antigravity: %q", got)
	}
}
