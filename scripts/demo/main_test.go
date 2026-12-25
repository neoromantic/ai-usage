package main

import (
	"os"
	"strings"
	"testing"
)

// The install shot installs the release the demo's devices run.
func TestShotsInstallTheDemosRelease(t *testing.T) {
	b, err := os.ReadFile("shots.ts")
	if err != nil {
		t.Fatal(err)
	}
	if want := `const release = "` + latest + `";`; !strings.Contains(string(b), want) {
		t.Errorf("shots.ts does not say %s", want)
	}
}
