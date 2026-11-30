package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/tswierszcz/shelfmark/backend/internal/auth"
	"github.com/tswierszcz/shelfmark/backend/internal/catalog"
	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
	"github.com/tswierszcz/shelfmark/backend/internal/catalogsync"
)

type PublicCatalog struct {
	Store           *catalog.Store
	Client          *catalogsync.Client
	Config          catalogsync.Config
	mu              sync.Mutex
	lifecycle       context.Context
	cancelLifecycle context.CancelFunc
}

func NewPublicCatalog(ctx context.Context, store *catalog.Store, config catalogsync.Config) (*PublicCatalog, error) {
	lifecycle, cancel := context.WithCancel(context.Background())
	p := &PublicCatalog{Store: store, Config: config, lifecycle: lifecycle, cancelLifecycle: cancel}
	if config.URL == "" {
		return p, nil
	}
	client, err := catalogsync.New(config)
	if err != nil {
		return nil, err
	}
	p.Client = client
	return p, store.CheckCatalogSource(ctx, config.SourceID)
}
func (p *PublicCatalog) Fetch(parent context.Context) error {
	if !p.mu.TryLock() {
		return &catalogsync.Error{Code: "catalog_busy"}
	}
	defer p.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	b, err := p.Client.Download(ctx)
	if err == nil {
		err = p.Store.StagePublicCatalog(ctx, p.Config.SourceID, b, p.Config.Keys)
	}
	if err != nil && parent.Err() == nil {
		code := catalogErrorCode(err)
		save, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = p.Store.RecordCatalogError(save, p.Config.SourceID, code)
	}
	return err
}
func (p *PublicCatalog) Run(ctx context.Context) {
	if p.cancelLifecycle != nil {
		defer p.cancelLifecycle()
	}
	if p.Client == nil || p.Config.Interval == 0 {
		<-ctx.Done()
		return
	}
	ticker := time.NewTicker(p.Config.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = p.Fetch(ctx)
		}
	}
}
func catalogErrorCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "categories_name_key" {
		return "catalog_taxonomy_conflict"
	}
	switch {
	case errors.Is(err, catalog.ErrCatalogPreview):
		return "catalog_preview_changed"
	case errors.Is(err, catalog.ErrCatalogRollback):
		return "catalog_rollback_refused"
	case errors.Is(err, catalog.ErrCatalogConflict):
		return "catalog_source_conflict"
	case errors.Is(err, protocol.ErrInvalid):
		return "catalog_invalid_snapshot"
	case errors.Is(err, pgx.ErrNoRows):
		return "catalog_release_not_found"
	case errors.Is(err, catalog.ErrClassificationInput):
		return "catalog_reason_required"
	}
	return catalogsync.ErrorCode(err)
}
func catalogAPIError(w http.ResponseWriter, err error) {
	code := catalogErrorCode(err)
	status := 502
	if code == "catalog_taxonomy_conflict" || code == "catalog_busy" || code == "catalog_preview_changed" || code == "catalog_rollback_refused" || code == "catalog_source_conflict" {
		status = 409
	} else if code == "catalog_release_not_found" {
		status = 404
	} else if code == "catalog_reason_required" {
		status = 400
	}
	jsonResponse(w, status, map[string]string{"error": code})
}
func (p *PublicCatalog) Status(w http.ResponseWriter, r *http.Request) {
	if p == nil {
		jsonResponse(w, 200, map[string]any{"configured": false, "releases": []catalog.PublicRelease{}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if p.lifecycle != nil {
		stop := context.AfterFunc(p.lifecycle, cancel)
		defer stop()
	}
	state, err := p.Store.PublicCatalogStatus(ctx)
	if err != nil {
		catalogAPIError(w, err)
		return
	}
	jsonResponse(w, 200, struct {
		catalog.PublicCatalogStatus
		Configured bool `json:"configured"`
	}{state, p.Client != nil})
}
func (p *PublicCatalog) Handler(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p == nil || p.Client == nil {
			jsonResponse(w, 503, map[string]string{"error": "catalog_not_configured"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		if p.lifecycle != nil {
			stop := context.AfterFunc(p.lifecycle, cancel)
			defer stop()
		}
		switch action {
		case "fetch":
			if err := p.Fetch(ctx); err != nil {
				catalogAPIError(w, err)
				return
			}
			w.WriteHeader(204)
		case "preview":
			id := r.PathValue("id")
			if !protocol.ValidID(id) {
				jsonResponse(w, 400, map[string]string{"error": "invalid_release"})
				return
			}
			result, err := p.Store.PreviewPublicCatalog(ctx, id, p.Config.Keys)
			if err != nil {
				catalogAPIError(w, err)
				return
			}
			jsonResponse(w, 200, result)
		case "activate":
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			var input struct {
				ReleaseID      string `json:"release_id"`
				ExpectedActive string `json:"expected_active_release_id"`
				Digest         string `json:"preview_digest"`
				Reason         string `json:"reason"`
				Rollback       bool   `json:"rollback"`
			}
			decoder := json.NewDecoder(r.Body)
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || !protocol.ValidID(input.ReleaseID) {
				jsonResponse(w, 400, map[string]string{"error": "invalid_request"})
				return
			}
			session, _ := auth.SessionFromContext(ctx)
			if err := p.Store.ActivatePublicCatalog(ctx, input.ReleaseID, input.ExpectedActive, input.Digest, session.Email, input.Reason, input.Rollback, p.Config.Keys); err != nil {
				catalogAPIError(w, err)
				return
			}
			w.WriteHeader(204)
		}
	}
}
