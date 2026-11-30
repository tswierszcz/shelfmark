package integrations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tswierszcz/shelfmark/backend/internal/catalogsync"
)

func TestPublicCatalogShutdownCancelsActiveFetch(t *testing.T) {
	entered := make(chan struct{})
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done() }))
	defer source.Close()
	client, err := catalogsync.New(catalogsync.Config{URL: source.URL, AllowHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	lifecycle, cancelLifecycle := context.WithCancel(context.Background())
	defer cancelLifecycle()
	p := &PublicCatalog{Client: client, lifecycle: lifecycle, cancelLifecycle: cancelLifecycle}
	root, stop := context.WithCancel(context.Background())
	defer stop()
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); p.Run(root) }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Handler("fetch")(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/public-catalog/fetch", nil))
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("fetch did not reach source")
	}
	stop()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not cancel handler's two-minute budget")
	}
	select {
	case <-workerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("worker shutdown blocked")
	}
}
