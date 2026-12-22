package main

import (
	"errors"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		name           string
		args           []string
		status         int
		stdout, stderr string
	}{
		{"version", []string{"version"}, 0, "dev\n", ""},
		{"help", []string{"help"}, 0, usage, ""},
		{"no command", nil, 2, "", usage},
		{"unknown", []string{"cook"}, 2, "", "niuet: unknown command \"cook\"\n\n" + usage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr strings.Builder
			if got := run(tc.args, &stdout, &stderr); got != tc.status {
				t.Errorf("status = %d, want %d", got, tc.status)
			}
			if stdout.String() != tc.stdout {
				t.Errorf("stdout = %q, want %q", stdout.String(), tc.stdout)
			}
			if stderr.String() != tc.stderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tc.stderr)
			}
		})
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestRunFailedWrite(t *testing.T) {
	for _, cmd := range []string{"version", "help"} {
		var stderr strings.Builder
		if got := run([]string{cmd}, fullDisk{}, &stderr); got != 1 {
			t.Errorf("%s: status = %d, want 1", cmd, got)
		}
		if want := "niuet: no space left\n"; stderr.String() != want {
			t.Errorf("%s: stderr = %q, want %q", cmd, stderr.String(), want)
		}
	}
}
