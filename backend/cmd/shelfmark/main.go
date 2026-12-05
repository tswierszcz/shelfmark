package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/tswierszcz/shelfmark/backend/internal/auth"
	"github.com/tswierszcz/shelfmark/backend/internal/catalog"
	"github.com/tswierszcz/shelfmark/backend/internal/catalogsync"
	"github.com/tswierszcz/shelfmark/backend/internal/db"
	"github.com/tswierszcz/shelfmark/backend/internal/dependencytrack"
	"github.com/tswierszcz/shelfmark/backend/internal/integrations"
	"github.com/tswierszcz/shelfmark/backend/internal/obs"
)

func main() {
	slog.SetDefault(obs.NewLogger(os.Stdout))

	addr := ":" + envOr("PORT", "8080")
	staticDir := envOr("STATIC_DIR", "../web/build/client")

	pool, err := db.Connect(context.Background())
	if err != nil {
		fatal("db: failed to connect", err)
	}
	if err := db.Migrate(os.Getenv("DATABASE_URL")); err != nil {
		pool.Close()
		fatal("db: failed to migrate", err)
	}

	dtConfig, err := dependencytrack.ConfigFromEnv()
	if err != nil {
		fatal("DT configuration invalid", err)
	}
	if dtConfig.APIURL != "" && !supportsIntegrations(envOr("CLASSIFICATION_MODE", "legacy")) {
		fatal("DT requires organization or automatic classification mode", errors.New("set CLASSIFICATION_MODE=organization or automatic"))
	}
	dt, err := integrations.NewDependencyTrack(context.Background(), catalog.NewStore(pool), dtConfig)
	if err != nil {
		fatal("DT initialization failed", err)
	}
	catalogConfig, err := catalogsync.ConfigFromEnv()
	if err != nil {
		fatal("public catalog configuration invalid", err)
	}
	if catalogConfig.URL != "" && !supportsIntegrations(envOr("CLASSIFICATION_MODE", "legacy")) {
		fatal("public catalog requires organization or automatic mode", errors.New("set CLASSIFICATION_MODE=organization or automatic"))
	}
	publicCatalog, err := integrations.NewPublicCatalog(context.Background(), catalog.NewStore(pool), catalogConfig)
	if err != nil {
		fatal("public catalog initialization failed", err)
	}
	usersStore := auth.NewUsersStore(pool)
	googleConfig, err := auth.GoogleConfigFromEnv()
	if err != nil {
		fatal("Google login configuration invalid", err)
	}
	googleAuth := auth.NewGoogleAuth(googleConfig, usersStore)
	if err := usersStore.SeedFromEnvIfEmpty(context.Background()); err != nil {
		pool.Close()
		fatal("auth: failed to seed accounts", err)
	}

	catalogStore := catalog.NewStore(pool)

	catalogQueue, err := newCatalogQueue(catalogStore, envOr("CLASSIFICATION_MODE", "legacy"))
	if err != nil {
		fatal("catalog: invalid classification configuration", err)
	}
	if envOr("CLASSIFICATION_MODE", "legacy") == "automatic" {
		dt.ClassificationQueue = catalogQueue
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Re-enqueue libraries orphaned by a previous restart. Runs in the
	// background so a large backlog (Enqueue blocks on a full channel) can't
	// delay serving or the health check.
	go catalogQueue.Sweep(ctx, catalog.StuckLibraryAge)
	publicCatalogDone := make(chan struct{})
	go func() { defer close(publicCatalogDone); publicCatalog.Run(ctx) }()
	dtDone := make(chan struct{})
	go func() { defer close(dtDone); dt.Run(ctx) }()

	mux := newMux(deps{
		Pool:            pool,
		Users:           usersStore,
		Google:          googleAuth,
		Catalog:         catalogStore,
		Queue:           catalogQueue,
		DependencyTrack: dt,
		PublicCatalog:   publicCatalog,
		StaticDir:       staticDir,
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           obs.Middleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
		// Reads cover 10MB uploads; writes also cover bounded public-catalog
		// download and activation requests (two-minute handler budget).
		ReadTimeout:  60 * time.Second,
		WriteTimeout: 3 * time.Minute,
		IdleTimeout:  120 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", addr, "static_dir", staticDir)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			fatal("http: server stopped", err)
		}
	case <-ctx.Done():
	}
	stop()

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownBudget)
	defer cancel()

	// The HTTP server and the queue drain concurrently under one budget: an
	// upload handler blocked in Enqueue on a full channel is released by the
	// queue's stop signal (the job is dropped and stays pending for the next
	// boot sweep), so it cannot hold srv.Shutdown for the whole budget. The
	// pool closes only after both are done.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error("http: shutdown incomplete", "error", err.Error())
		}
	}()
	go func() {
		defer wg.Done()
		if err := catalogQueue.Shutdown(shutdownCtx); err != nil {
			slog.Error("queue: shutdown incomplete", "error", err.Error())
		}
	}()
	wg.Wait()
	select {
	case <-dtDone:
	case <-shutdownCtx.Done():
	}
	select {
	case <-publicCatalogDone:
	case <-shutdownCtx.Done():
	}
	pool.Close()
	slog.Info("shutdown complete")
}

// shutdownBudget bounds graceful shutdown (HTTP drain, queue drain, pool
// close). It must stay below kill_timeout = 30 set in fly.toml (Fly's
// default kill timeout is only 5 s).
const shutdownBudget = 25 * time.Second

// fatal logs a boot/serve failure at Error level and exits with status 1.
func fatal(msg string, err error) {
	slog.Error(msg, "error", err.Error())
	os.Exit(1)
}

// spaHandler serves the built frontend from dir. Paths that are not files fall back
// to index.html so client-side routes survive a page reload.
func spaHandler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info, err := os.Stat(filepath.Join(dir, filepath.Clean(r.URL.Path)))
		if err != nil || info.IsDir() {
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		files.ServeHTTP(w, r)
	})
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
