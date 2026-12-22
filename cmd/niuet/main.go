// Command niuet is the household app: recipes, the kitchen, and shared
// notes and lists.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	_ "time/tzdata" // TZ works in images without zoneinfo
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// run runs the command args name and returns the exit status.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "version":
		return write(stdout, stderr, version+"\n")
	case "help", "-h", "-help", "--help":
		return write(stdout, stderr, usage)
	}
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintln(stderr, "niuet:", err)
		return 2
	}
	log := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))

	switch cmd {
	case "migrate":
		err = migrate(ctx, cfg, log, stdout)
	case "snapshot":
		err = snapshot(ctx, cfg, stdout)
	case "sql":
		err = sqlCmd(ctx, cfg, rest, stdout, stderr)
	case "restore":
		err = restore(ctx, cfg, rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "niuet: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if errors.Is(err, flag.ErrHelp) {
		return 2
	}
	if err != nil {
		fmt.Fprintln(stderr, "niuet:", err)
		return 1
	}
	return 0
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
