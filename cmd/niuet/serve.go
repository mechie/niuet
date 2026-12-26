package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mechie/niuet/internal/backup"
	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/health"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/lists"
	"github.com/mechie/niuet/internal/notes"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/web"
)

// sections are the parts of the app, in the order of their tabs.
func sections() []web.Section {
	return []web.Section{cooking.Section(), lists.Section(), notes.Section()}
}

func serve(ctx context.Context, cfg config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	for _, dir := range []string{cfg.DataDir, cfg.BackupDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	d, err := db.Open(ctx, cfg.dbPath())
	if err != nil {
		return err
	}
	defer d.Close()
	if _, err := migrateWithSnapshot(ctx, cfg, d, log); err != nil {
		return err
	}

	if exposedTCP(cfg.Addr) {
		log.Warn("NIUET_INSECURE_TCP is set: anyone who can connect to NIUET_ADDR can come in as any login by sending Tailscale-User-Login",
			"addr", cfg.Addr)
	}
	if len(cfg.AllowedLogins) == 0 {
		log.Warn("NIUET_ALLOWED_LOGINS is empty: every request will be refused; copy the login from a refused request's log line")
	}
	h := &house.House{DB: d}
	auth, err := signIn(cfg, h, log)
	if err != nil {
		return err
	}
	app, err := web.New(web.Config{
		House: h, Photos: &photos.Files{Dir: cfg.photosDir()}, OAuth: auth, Sections: sections(), AllowedLogins: cfg.AllowedLogins, Log: log, Version: version,
		Health: healthChecks(cfg, log).Failing,
	})
	if err != nil {
		return err
	}
	ln, err := listen(cfg.Addr)
	if err != nil {
		return err
	}
	var public net.Listener
	if auth != nil {
		if public, err = listen(cfg.MCPAddr); err != nil {
			ln.Close()
			return err
		}
	}
	// Now that no other serve can be using them.
	if err := tempIn(cfg.DataDir); err != nil {
		ln.Close()
		if public != nil {
			public.Close()
		}
		return err
	}
	log.Info("starting", "version", version, "addr", cfg.Addr, "allowed_logins", len(cfg.AllowedLogins))

	nightly := &backup.Nightly{DB: d, Dir: cfg.BackupDir, Photos: cfg.photosDir(), Hour: cfg.SnapshotHour, Min: cfg.SnapshotMin, Retention: db.DefaultRetention, Log: log}
	// Background work stops when ctx does; serve waits for it before the
	// database closes.
	var background sync.WaitGroup
	background.Go(func() { nightly.Run(ctx) })
	background.Go(func() { chores(ctx, d, app, log) })

	servers := []listening{{ln: ln, Server: &http.Server{
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}}}
	if public != nil {
		servers = append(servers, listening{ln: public, Server: publicServer(app, cfg, log)})
		log.Info("assistants can connect", "addr", cfg.MCPAddr, "url", auth.Resource())
	}
	errs := serveAll(ctx, log, servers...)
	stop()
	background.Wait()
	return errors.Join(errs...)
}

// tempIn has temporary files go to a folder in dir, unless TMPDIR says
// where: what's being uploaded goes to one, and a container's /tmp is in
// memory, counted with the app's. Those an earlier run left are deleted,
// and nothing else that's there.
func tempIn(dir string) error {
	if os.Getenv("TMPDIR") != "" {
		return nil
	}
	tmp := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	left, err := fs.Glob(os.DirFS(tmp), "multipart-*") // as mime/multipart names them
	if err != nil {
		return err
	}
	for _, name := range left {
		if err := os.Remove(filepath.Join(tmp, name)); err != nil {
			return err
		}
	}
	return os.Setenv("TMPDIR", tmp)
}

// healthChecks are what /healthz looks at beyond the database: the
// snapshot job only logs its failures, and a full disk fails it too.
func healthChecks(cfg config, log *slog.Logger) *health.Checker {
	c := &health.Checker{Log: log}
	if cfg.HealthBackupAge > 0 {
		started := time.Now()
		c.Checks = append(c.Checks, health.Backups(cfg.BackupDir, cfg.HealthBackupAge, started),
			health.Photos(backup.PhotosIn(cfg.BackupDir), cfg.photosDir(), cfg.HealthBackupAge, started))
	}
	if cfg.HealthMinFree > 0 {
		c.Checks = append(c.Checks, health.Disk(cfg.dbPath(), cfg.HealthMinFree, cfg.DataDir, cfg.BackupDir))
	}
	return c
}

// listen opens addr, a TCP host:port or unix:/path. A socket file left
// behind by a crash, which refuses connections, is replaced; any other
// isn't, as something may be using it. The socket is group-writable so a
// proxy in another container sharing its folder can connect.
func listen(addr string) (net.Listener, error) {
	path, ok := strings.CutPrefix(addr, "unix:")
	if !ok {
		return net.Listen("tcp", addr)
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSocket != 0 {
		c, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			c.Close()
			return nil, fmt.Errorf("%s: something is already listening there", path)
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("a socket is there already: %w", err)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o660); err != nil { // #nosec G302 -- group-writable so a proxy in another container can connect
		ln.Close()
		return nil, err
	}
	return ln, nil
}
