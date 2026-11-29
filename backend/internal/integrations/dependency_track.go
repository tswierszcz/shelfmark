package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/tswierszcz/shelfmark/backend/internal/auth"
	"github.com/tswierszcz/shelfmark/backend/internal/catalog"
	"github.com/tswierszcz/shelfmark/backend/internal/dependencytrack"
)

type DependencyTrack struct {
	Store    *catalog.Store
	Client   *dependencytrack.Client
	Config   dependencytrack.Config
	SourceID string
}

func NewDependencyTrack(ctx context.Context, store *catalog.Store, config dependencytrack.Config) (*DependencyTrack, error) {
	d := &DependencyTrack{Store: store, Config: config}
	if config.APIURL == "" {
		return d, nil
	}
	client, err := dependencytrack.NewClient(config)
	if err != nil {
		return nil, err
	}
	d.Client = client
	d.SourceID, err = store.EnsureIntegrationSource(ctx, config.InstanceID)
	return d, err
}

// Run uses durable claims. Each attempt has a two-minute budget, shorter than
// its three-minute lease; a stale worker cannot finalize after recovery/disable.
func (d *DependencyTrack) Run(ctx context.Context) {
	if d.Client == nil {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	sweep := time.NewTicker(time.Minute)
	defer sweep.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweep.C:
			libs, err := d.Store.ListStuckLibraries(ctx, catalog.StuckLibraryAge)
			if err != nil {
				slog.Warn("DT classification recovery unavailable")
			} else {
				for _, lib := range libs {
					if err := d.Store.ResolveLibrary(ctx, lib.ID); err != nil {
						slog.Warn("DT local classification recovery unavailable")
						break
					}
				}
			}
		case <-ticker.C:
		}
		if err := d.Store.RecoverProjectSyncs(ctx, d.SourceID); err != nil {
			slog.Warn("DT sync recovery unavailable")
			continue
		}
		r, err := d.Store.ClaimProjectSync(ctx, d.SourceID)
		if err != nil {
			slog.Warn("DT sync claim unavailable")
			continue
		}
		if r == nil {
			continue
		}
		d.process(ctx, *r)
	}
}
func (d *DependencyTrack) process(ctx context.Context, r catalog.SyncRun) {
	attempt, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	p, err := d.Client.Project(attempt, r.ExternalUUID)
	code := ""
	var inventory catalog.ProjectInventory
	if err == nil {
		var b []byte
		b, err = d.Client.Export(attempt, r.ExternalUUID)
		if err == nil {
			inventory, err = catalog.ParseProjectInventory(bytes.NewReader(b))
			if err != nil {
				code = "invalid_inventory"
			}
		}
	}
	if err == nil {
		err = d.Store.FinalizeProjectSync(attempt, r, p.Name, p.Version, inventory)
		if errors.Is(err, catalog.ErrEmptyInventory) {
			code = "empty_confirmation_required"
		} else if errors.Is(err, catalog.ErrUnsupportedInventory) {
			code = "no_supported_components"
		} else if err != nil {
			code = "import_failed"
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if code == "" {
			code = dependencytrack.ErrorCode(err)
		}
		failureCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var digest *string
		if code == "empty_confirmation_required" {
			digest = &inventory.Digest
		}
		if e := d.Store.FailProjectSync(failureCtx, r, code, digest); e != nil && !errors.Is(e, catalog.ErrStaleSync) {
			slog.Warn("DT failed to record sync result", "run_id", r.ID)
		}
	}
}
func jsonResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
func apiError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	code := dependencytrack.ErrorCode(err)
	if errors.Is(err, pgx.ErrNoRows) {
		status, code = 404, "project_not_selected"
	}
	if errors.Is(err, catalog.ErrStaleSync) {
		status, code = 409, "sync_disabled"
	}
	if errors.Is(err, catalog.ErrEmptyInventory) {
		status, code = 409, "empty_confirmation_changed"
	}
	jsonResponse(w, status, map[string]string{"error": code})
}
func (d *DependencyTrack) Status(w http.ResponseWriter, r *http.Request) {
	if d == nil || d.Client == nil {
		jsonResponse(w, 200, map[string]any{"configured": false, "projects": []catalog.ManagedProject{}})
		return
	}
	session, ok := auth.SessionFromContext(r.Context())
	if ok && session.Role == auth.RoleAdmin {
		code, err := d.Store.LatestIntegrationError(r.Context(), d.SourceID)
		if err != nil {
			jsonResponse(w, 500, map[string]string{"error": "status_unavailable"})
			return
		}
		jsonResponse(w, 200, map[string]any{"configured": true, "instance_id": d.Config.InstanceID, "compatibility": "unverified", "last_error": code, "projects": []catalog.ManagedProject{}})
		return
	}
	projects, err := d.Store.ListManagedProjects(r.Context(), d.SourceID)
	if err != nil {
		jsonResponse(w, 500, map[string]string{"error": "status_unavailable"})
		return
	}
	for i := range projects {
		projects[i].URL = d.Config.ProjectURL(projects[i].UUID)
	}
	jsonResponse(w, 200, map[string]any{"configured": true, "instance_id": d.Config.InstanceID, "compatibility": "unverified", "projects": projects})
}
func (d *DependencyTrack) Handler(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		if d == nil || d.Client == nil {
			jsonResponse(w, 503, map[string]string{"error": "integration_not_configured"})
			return
		}
		switch action {
		case "check":
			_, err := d.Client.ListProjects(r.Context(), 1, 1)
			if err != nil {
				apiError(w, err)
				return
			}
			jsonResponse(w, 200, map[string]bool{"connected": true})
		case "list":
			page := 1
			size := 25
			if raw := r.URL.Query().Get("page"); raw != "" {
				v, err := strconv.Atoi(raw)
				if err != nil || v < 1 {
					jsonResponse(w, 400, map[string]string{"error": "invalid_page"})
					return
				}
				page = v
			}
			result, err := d.Client.ListProjects(r.Context(), page, size)
			if err != nil {
				apiError(w, err)
				return
			}
			jsonResponse(w, 200, result)
		case "select", "sync", "enabled":
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			var body struct {
				UUID        string  `json:"uuid"`
				Enabled     *bool   `json:"enabled"`
				EmptyDigest *string `json:"accept_empty_digest"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				jsonResponse(w, 400, map[string]string{"error": "invalid_request"})
				return
			}
			uuid := r.PathValue("uuid")
			if action == "select" {
				uuid = body.UUID
			}
			if !dependencytrack.ValidUUID(uuid) {
				jsonResponse(w, 400, map[string]string{"error": "invalid_uuid"})
				return
			}
			uuid = strings.ToLower(uuid)
			session, _ := auth.SessionFromContext(r.Context())
			if action == "select" {
				p, err := d.Client.Project(r.Context(), uuid)
				if err != nil {
					apiError(w, err)
					return
				}
				id, err := d.Store.SelectManagedProject(r.Context(), d.SourceID, uuid, p.Name, p.Version, session.Email)
				if err != nil {
					jsonResponse(w, 500, map[string]string{"error": "selection_failed"})
					return
				}
				jsonResponse(w, 201, map[string]string{"project_id": id})
				return
			}
			if action == "enabled" {
				if body.Enabled == nil {
					jsonResponse(w, 400, map[string]string{"error": "enabled_required"})
					return
				}
				if err := d.Store.SetManagedProjectEnabled(r.Context(), d.SourceID, uuid, *body.Enabled); err != nil {
					apiError(w, err)
					return
				}
				w.WriteHeader(204)
				return
			}
			id, err := d.Store.EnqueueProjectSync(r.Context(), d.SourceID, uuid, session.Email, body.EmptyDigest)
			if err != nil {
				apiError(w, err)
				return
			}
			jsonResponse(w, 202, map[string]string{"run_id": id})
		}
	}
}
func SyncRunsHandler(store *catalog.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		runs, err := store.ProjectSyncRuns(r.Context(), r.PathValue("projectID"))
		if err != nil {
			jsonResponse(w, 400, map[string]string{"error": "invalid_project"})
			return
		}
		jsonResponse(w, 200, runs)
	}
}

func (d *DependencyTrack) ProjectURL(uuid string) string {
	if d == nil {
		return ""
	}
	return d.Config.ProjectURL(uuid)
}
