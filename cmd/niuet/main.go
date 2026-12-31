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
	slog.SetDefault(log)

	out := &output{Writer: stdout}
	stdout = out
	switch cmd {
	case "serve":
		if err = noArgs("serve", rest, stderr); err == nil {
			err = serve(ctx, cfg, log)
		}
	case "healthcheck":
		if err = noArgs("healthcheck", rest, stderr); err == nil {
			err = healthcheck(ctx, cfg)
		}
	case "migrate":
		if err = noArgs("migrate", rest, stderr); err == nil {
			err = migrate(ctx, cfg, log, stdout)
		}
	case "snapshot":
		if err = noArgs("snapshot", rest, stderr); err == nil {
			err = snapshot(ctx, cfg, stdout)
		}
	case "export":
		err = exportCmd(ctx, cfg, rest, stdout, stderr)
	case "import":
		err = importCmd(ctx, cfg, rest, stdout, stderr)
	case "sql":
		err = sqlCmd(ctx, cfg, rest, stdout, stderr)
	case "restore":
		err = restore(ctx, cfg, rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "niuet: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if out.err != nil && !errors.Is(err, out.err) {
		err = errors.Join(err, fmt.Errorf("what it did couldn't be written: %w", out.err))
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

// output stops at the first of a command's writes that fails, and keeps its
// error for run to report: what the command did stays done.
type output struct {
	io.Writer
	err error
}

func (o *output) Write(b []byte) (int, error) {
	if o.err != nil {
		return 0, o.err
	}
	n, err := o.Writer.Write(b)
	o.err = err
	return n, err
}

// noArgs refuses anything after a command that takes nothing, so that
// asking for its help doesn't run it.
func noArgs(name string, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintf(stderr, "usage: niuet %s\n\n%s", name, usage) }
	if err := fs.Parse(args); err != nil {
		return flag.ErrHelp
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return flag.ErrHelp
	}
	return nil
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
