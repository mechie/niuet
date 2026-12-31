// Command niuet is the household app.
package main

import (
	"fmt"
	"io"
	"os"
)

// version is set by the image's build (-ldflags).
var version = "dev"

const usage = `usage: niuet <command>

commands:
  version   print the version
  help      print this
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run runs the command args name and returns the exit status.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version":
		return write(stdout, stderr, version+"\n")
	case "help":
		return write(stdout, stderr, usage)
	}
	fmt.Fprintf(stderr, "niuet: unknown command %q\n\n%s", args[0], usage)
	return 2
}

// write writes text to stdout and returns the exit status, so that a
// script reading it can tell a write that failed.
func write(stdout, stderr io.Writer, text string) int {
	if _, err := io.WriteString(stdout, text); err != nil {
		fmt.Fprintf(stderr, "niuet: %v\n", err)
		return 1
	}
	return 0
}
