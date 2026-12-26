package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Sections meet in the shell and in this command, never in each other: a
// section imports no other, nor what's inside one, and neither do the
// packages inside it or what they build on.
func TestSectionsStandAlone(t *testing.T) {
	t.Parallel()
	const internal = "github.com/mechie/niuet/internal/"
	// #nosec G204 -- a fixed command
	deps := func(pkg string) []string {
		out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", internal+pkg+"/...").Output()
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
				if name != pkg && (dep == internal+name || strings.HasPrefix(dep, internal+name+"/")) {
					t.Errorf("internal/%s imports the %s section", pkg, name)
				}
			}
		}
	}
}
