// Command niuet-demo fills a house with an invented household
// (internal/demo), and runs the app on it to try in a browser.
//
//	niuet-demo -db FILE [-login L]     fill a new house, where L lives
//	niuet-demo -serve ADDR [-login L]  run the app on a scratch house at ADDR,
//	                                   signed in as L, until Ctrl-C (from the
//	                                   repo's root: it builds the app)
//	niuet-demo -site DIR               write the demo site (make site) around
//	                                   the app in DIR/demo (from the repo's root)
//
// With -long, every name, title and text in the house is a long one.
//
// It is for local use only: in production Tailscale Serve says who a
// request is from, and here whoever reaches ADDR is L.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/demo"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

func main() {
	dbPath := flag.String("db", "", "database to fill (created if missing)")
	serve := flag.String("serve", "", "address to run the app at, e.g. 127.0.0.1:8080")
	site := flag.String("site", "", "folder to write the demo site to")
	login := flag.String("login", "alex@example.com", "who lives in the house, and is signed in")
	long := flag.Bool("long", false, "make every name, title and text long")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch {
	case *site != "" && *dbPath == "" && *serve == "":
		err = buildSite(ctx, *site, "site")
	case *dbPath != "" && *serve == "" && *site == "":
		err = seed(ctx, *dbPath, *login, *long)
	case *serve != "" && *dbPath == "" && *site == "":
		err = serveDemo(ctx, *serve, *login, *long)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "niuet-demo:", err)
		os.Exit(1)
	}
}

func seed(ctx context.Context, path, login string, long bool) error {
	d, err := db.Open(ctx, path)
	if err != nil {
		return err
	}
	defer d.Close()
	if _, err := db.Migrate(ctx, d, db.Migrations); err != nil {
		return err
	}
	if err := demo.Seed(ctx, &house.House{DB: d}, &photos.Files{Dir: filepath.Join(filepath.Dir(path), "photos")}, login, time.Now()); err != nil || !long {
		return err
	}
	return demo.Lengthen(ctx, d)
}

// serveDemo builds the app and runs it on a house of its own in a scratch
// folder, on a socket, behind a proxy at addr that signs login in.
func serveDemo(ctx context.Context, addr, login string, long bool) error {
	dir, err := os.MkdirTemp("", "niuet-demo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := seed(ctx, filepath.Join(dir, "niuet.db"), login, long); err != nil {
		return err
	}
	bin, sock := filepath.Join(dir, "niuet"), filepath.Join(dir, "app.sock")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/niuet") // #nosec G204 -- a path of its own
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("building the app: %w", err)
	}
	app := exec.CommandContext(ctx, bin, "serve") // #nosec G204 -- the app just built
	app.Env = []string{
		"NIUET_ADDR=unix:" + sock, "NIUET_DATA_DIR=" + dir, "NIUET_BACKUP_DIR=" + filepath.Join(dir, "backups"),
		"NIUET_ALLOWED_LOGINS=" + login, "NIUET_LOG_LEVEL=warn",
		fmt.Sprint("NIUET_UNDO_DAYS=", demo.UndoDays),
	}
	if tz, ok := os.LookupEnv("TZ"); ok { // an empty one would be UTC, not this machine's
		app.Env = append(app.Env, "TZ="+tz)
	}
	app.Stdout, app.Stderr = os.Stdout, os.Stderr
	app.Cancel = func() error { return app.Process.Signal(syscall.SIGTERM) }
	if err := os.Mkdir(filepath.Join(dir, "backups"), 0o700); err != nil {
		return err
	}
	if err := app.Start(); err != nil {
		return err
	}
	name := "Alex"
	if long {
		name = demo.LongName(name)
	}
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: 10 * time.Second, Handler: proxy(sock, login, name)}
	failed := make(chan error, 2)
	go func() { failed <- app.Wait() }()
	go func() { failed <- srv.ListenAndServe() }()
	fmt.Printf("open http://%s (signed in as %s)\n", addr, login)
	running := 2
	select {
	case err = <-failed: // the app or the proxy couldn't start
		running--
		app.Process.Signal(syscall.SIGTERM)
	case <-ctx.Done():
		err = nil
	}
	srv.Close()
	// Both, or the scratch folder goes while the app still writes to it.
	for range running {
		<-failed
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	return err
}

// proxy forwards to the app's socket with the headers Tailscale Serve adds.
func proxy(sock, login, name string) http.Handler {
	return &httputil.ReverseProxy{
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", sock)
		}},
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: "app"})
			r.Out.Host = r.In.Host
			r.Out.Header.Set("Tailscale-User-Login", login)
			r.Out.Header.Set("Tailscale-User-Name", name)
		},
	}
}
