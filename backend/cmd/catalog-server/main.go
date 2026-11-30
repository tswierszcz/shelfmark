// Catalog Server serves public knowledge snapshots only. It does not start the
// organization application, migrations, classification pipeline or DT workers.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tswierszcz/shelfmark/backend/internal/catalogserver"
)

func main() {
	if err := run(); err != nil {
		slog.Error("catalog server stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	boot, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	store, err := catalogserver.Open(boot)
	if err != nil {
		return err
	}
	defer store.Pool.Close()
	addr := os.Getenv("CATALOG_ADDR")
	if addr == "" {
		addr = ":8082"
	}
	server := &http.Server{Addr: addr, Handler: catalogserver.NewHandler(store), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	done := make(chan error, 1)
	go func() { slog.Info("catalog listening", "addr", addr); done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown, close := context.WithTimeout(context.Background(), 20*time.Second)
	defer close()
	return server.Shutdown(shutdown)
}
