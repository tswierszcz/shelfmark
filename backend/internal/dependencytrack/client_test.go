package dependencytrack

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testUUID = "11111111-1111-4111-8111-111111111111"

func TestClientReadContract(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Api-Key") != "secret-only-backend" {
			t.Error("missing API key")
		}
		switch r.URL.Path {
		case "/api/v1/project":
			if r.URL.Query().Get("pageNumber") != "2" || r.URL.Query().Get("pageSize") != "25" {
				t.Error("pagination missing")
			}
			w.Header().Set("X-Total-Count", "26")
			fmt.Fprintf(w, `[{"uuid":%q,"name":"same name","version":"2.0"}]`, testUUID)
		case "/api/v1/project/" + testUUID:
			fmt.Fprintf(w, `{"uuid":%q,"name":"same name","version":"2.0"}`, testUUID)
		case "/api/v1/bom/cyclonedx/project/" + testUUID:
			if r.URL.Query().Get("format") != "json" || r.URL.Query().Get("variant") != "inventory" || r.URL.Query().Get("version") != "1.5" {
				t.Error("inventory export parameters missing")
			}
			fmt.Fprint(w, `{"bomFormat":"CycloneDX","specVersion":"1.5"}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	client, err := NewClient(Config{APIURL: server.URL, APIKey: "secret-only-backend", AllowHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.ListProjects(context.Background(), 2, 25)
	if err != nil || len(page.Projects) != 1 || page.Total != 26 {
		t.Fatalf("page=%+v %v", page, err)
	}
	if _, err = client.Project(context.Background(), testUUID); err != nil {
		t.Fatal(err)
	}
	if _, err = client.Export(context.Background(), testUUID); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatal(calls.Load())
	}
}
func TestClientDoesNotLeakOrRetryPermanentErrors(t *testing.T) {
	for _, status := range []int{401, 403, 404, 302} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect target received request") }))
			defer target.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Location", target.URL)
				w.WriteHeader(status)
				fmt.Fprint(w, "secret-from-upstream")
			}))
			defer server.Close()
			c, _ := NewClient(Config{APIURL: server.URL, APIKey: "secret", AllowHTTP: true})
			_, err := c.Project(context.Background(), testUUID)
			if err == nil || strings.Contains(err.Error(), "secret") || calls.Load() != 1 {
				t.Fatalf("calls=%d err=%v", calls.Load(), err)
			}
		})
	}
}
func TestClientRetryCancelAndLimits(t *testing.T) {
	t.Run("retry after bounded and cancellable", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Retry-After", "99999999")
			w.WriteHeader(429)
		}))
		defer server.Close()
		c, _ := NewClient(Config{APIURL: server.URL, AllowHTTP: true})
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, err := c.Project(ctx, testUUID)
		if err == nil || calls.Load() != 1 {
			t.Fatal(err, calls.Load())
		}
	})
	t.Run("transient retry succeeds", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) < 2 {
				w.WriteHeader(503)
				return
			}
			fmt.Fprintf(w, `{"uuid":%q,"name":"recovered"}`, testUUID)
		}))
		defer server.Close()
		c, _ := NewClient(Config{APIURL: server.URL, AllowHTTP: true})
		if _, err := c.Project(context.Background(), testUUID); err != nil || calls.Load() != 2 {
			t.Fatal(err, calls.Load())
		}
	})
	t.Run("limit", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, strings.Repeat("x", 100)) }))
		defer server.Close()
		c, _ := NewClient(Config{APIURL: server.URL, AllowHTTP: true})
		if _, _, err := c.get(context.Background(), "/anything", nil, 50); ErrorCode(err) != "response_too_large" {
			t.Fatal(err)
		}
	})
	t.Run("invalid list metadata", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `null`) }))
		defer server.Close()
		c, _ := NewClient(Config{APIURL: server.URL, AllowHTTP: true})
		if _, err := c.ListProjects(context.Background(), 1, 25); err == nil {
			t.Fatal("accepted invalid listing")
		}
	})
}
func TestConfigOptionalAndValidated(t *testing.T) {
	for _, key := range []string{"DEPENDENCY_TRACK_API_URL", "DEPENDENCY_TRACK_UI_URL", "DEPENDENCY_TRACK_API_KEY", "DEPENDENCY_TRACK_INSTANCE_ID", "DEPENDENCY_TRACK_ALLOW_HTTP", "DEPENDENCY_TRACK_SYNC_INTERVAL"} {
		t.Setenv(key, "")
	}
	if c, err := ConfigFromEnv(); err != nil || c.APIURL != "" {
		t.Fatal(c, err)
	}
	t.Setenv("DEPENDENCY_TRACK_API_KEY", "secret")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("partial config accepted")
	}
	t.Setenv("DEPENDENCY_TRACK_API_URL", "http://localhost:8081")
	t.Setenv("DEPENDENCY_TRACK_INSTANCE_ID", "installation")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("HTTP accepted implicitly")
	}
	t.Setenv("DEPENDENCY_TRACK_ALLOW_HTTP", "true")
	if _, err := ConfigFromEnv(); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"-1h", "30s", "invalid", "721h", "1.0001s"} {
		t.Setenv("DEPENDENCY_TRACK_SYNC_INTERVAL", raw)
		if _, err := ConfigFromEnv(); err == nil {
			t.Fatalf("accepted interval %s", raw)
		}
	}
	for _, raw := range []string{"", "0", "1m", "24h", "720h"} {
		t.Setenv("DEPENDENCY_TRACK_SYNC_INTERVAL", raw)
		c, err := ConfigFromEnv()
		if err != nil {
			t.Fatal(err)
		}
		if raw == "24h" && c.SyncInterval != 24*time.Hour {
			t.Fatal(c.SyncInterval)
		}
	}
	t.Setenv("DEPENDENCY_TRACK_SYNC_INTERVAL", "")
	for _, raw := range []string{"https://key:secret@example.test", "https://example.test?secret=bad", "file:///tmp/foo"} {
		t.Setenv("DEPENDENCY_TRACK_API_URL", raw)
		if _, err := ConfigFromEnv(); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe config", err)
		}
	}
}
