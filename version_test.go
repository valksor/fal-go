package fal

import (
	"os"
	"regexp"
	"testing"
)

// TestVersionMatchesChangelog enforces the release policy in the normal test run:
// the Version constant must equal the latest CHANGELOG.md entry, so a version bump
// without a changelog entry (or vice versa) fails CI. The Git tag is checked
// against both at publish time (.github/scripts/version.py).
func TestVersionMatchesChangelog(t *testing.T) {
	data, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	headings := regexp.MustCompile(`(?m)^## (v\d+\.\d+\.\d+) \(\d{4}-\d{2}-\d{2}\)$`).FindAllStringSubmatch(string(data), -1)
	if len(headings) == 0 {
		t.Fatal("no dated version heading found in CHANGELOG.md")
	}
	if want := "v" + Version; headings[0][1] != want {
		t.Errorf("latest CHANGELOG entry = %s, want %s (matching client.go Version)", headings[0][1], want)
	}
}
