package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Sections meet in the shell and in this command, never in each other: a
// section imports no other, and nothing they build on imports one.
func TestSectionsStandAlone(t *testing.T) {
	t.Parallel()
	const internal = "github.com/mechie/niuet/internal/"
	// #nosec G204 -- a fixed command
	deps := func(pkg string) []string {
		out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", internal+pkg).Output()
		if err != nil {
			t.Fatalf("%s: %v", pkg, err)
		}
		return strings.Fields(string(out))
	}
	var names []string
	for _, s := range sections() {
		names = append(names, s.Name)
	}
	for _, pkg := range append([]string{"web", "export", "photos"}, names...) {
		for _, dep := range deps(pkg) {
			for _, name := range names {
				if dep == internal+name && name != pkg {
					t.Errorf("internal/%s imports the %s section", pkg, name)
				}
			}
		}
	}
}
