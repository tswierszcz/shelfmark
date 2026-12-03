package catalogserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
)

func NewHandler(store *Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if store.Pool.Ping(ctx) != nil {
			w.WriteHeader(503)
			return
		}
		w.Write([]byte("ok"))
	})
	register := func(path string, read func(context.Context, *http.Request) ([]byte, error)) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
			w.Header().Set("Vary", "Authorization")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			parts := strings.Fields(r.Header.Get("Authorization"))
			token := ""
			if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
				token = parts[1]
			}
			// Authenticate before looking up data or applying conditional request headers.
			if err := store.Authenticate(ctx, token); err != nil {
				status := 503
				if errors.Is(err, ErrUnauthorized) {
					status = 401
					w.Header().Set("WWW-Authenticate", `Bearer realm="catalog"`)
				} else if errors.Is(err, ErrForbidden) {
					status = 403
				}
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, http.StatusText(status), status)
				return
			}
			if r.URL.RawQuery != "" {
				http.Error(w, "unexpected query parameters", 400)
				return
			}
			data, err := read(ctx, r)
			if err != nil {
				status := 503
				if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, protocol.ErrInvalid) {
					status = 404
				}
				http.Error(w, http.StatusText(status), status)
				return
			}
			etag := `"` + protocol.Digest(data) + `"`
			w.Header().Set("ETag", etag)
			if notModified(r.Header.Values("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write(data)
		})
	}
	register("/catalog/v1/channels/"+protocol.Channel+"/latest", func(ctx context.Context, r *http.Request) ([]byte, error) {
		latest, err := store.Latest(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(latest)
	})
	register("/catalog/v1/releases/{id}/manifest", func(ctx context.Context, r *http.Request) ([]byte, error) {
		if !protocol.ValidID(r.PathValue("id")) {
			return nil, protocol.ErrInvalid
		}
		b, err := store.Bundle(ctx, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return json.Marshal(b.Envelope)
	})
	register("/catalog/v1/releases/{id}/files/{file}", func(ctx context.Context, r *http.Request) ([]byte, error) {
		name := r.PathValue("file")
		if !protocol.ValidID(r.PathValue("id")) || (name != "taxonomy.json" && name != "classifications.json") {
			return nil, protocol.ErrInvalid
		}
		b, err := store.Bundle(ctx, r.PathValue("id"))
		return b.Files[name], err
	})
	return mux
}
func notModified(headers []string, etag string) bool {
	for _, header := range headers {
		for _, item := range strings.Split(header, ",") {
			v := strings.TrimSpace(item)
			if v == "*" || strings.TrimPrefix(v, "W/") == etag {
				return true
			}
		}
	}
	return false
}
