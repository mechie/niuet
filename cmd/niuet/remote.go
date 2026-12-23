package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/mechie/butaca/kit/mcp"
	"github.com/mechie/butaca/kit/oauth"
	"github.com/mechie/butaca/kit/remote"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

// signIn is what lets assistants connect, or nil when NIUET_MCP_ADDR isn't
// set.
func signIn(cfg config, h *house.House, log *slog.Logger) (*oauth.Server, error) {
	if cfg.MCPAddr == "" {
		return nil, nil
	}
	return oauth.New(oauth.Config{
		App: web.OAuthApp, DB: h.DB, Issuer: cfg.MCPURL, AppURL: cfg.AppURL, RedirectURIs: cfg.MCPRedirectURIs,
		AllowedLogins: cfg.AllowedLogins, Log: log,
	})
}

// publicServer is what the internet can reach: /mcp and the OAuth routes,
// and nothing else of the app. Its timeouts are tight and its headers
// small, since anyone can call it.
func publicServer(app *web.App, cfg config, log *slog.Logger) *http.Server {
	server := func(g *oauth.Grant) *mcp.Server {
		return app.Assistant(web.Caller{By: house.By{User: g.UserID, Grant: g.ID}, Name: g.UserName, URL: cfg.AppURL}, g.Write)
	}
	return &http.Server{
		Handler:           remote.Handler(remote.Config{OAuth: app.OAuth, Server: server, Log: log}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      40 * time.Second, // a request runs at most 35 s in all (remote.Limits.Run)
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}

// A listening server, and where it listens.
type listening struct {
	*http.Server
	ln net.Listener
}

// serveAll serves until ctx ends or one of them stops, then stops them
// all at once, giving the requests under way a moment.
func serveAll(ctx context.Context, log *slog.Logger, servers ...listening) []error {
	errc := make(chan error, len(servers))
	for _, s := range servers {
		go func() { errc <- s.Serve(s.ln) }()
	}
	var errs []error
	select {
	case err := <-errc:
		errs = append(errs, err)
	case <-ctx.Done():
		log.Info("shutting down")
	}
	stopping, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stopped := make([]error, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Go(func() { stopped[i] = s.Shutdown(stopping) })
	}
	wg.Wait()
	return append(errs, stopped...)
}
