package catalog

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/tswierszcz/shelfmark/backend/internal/auth"
	"github.com/tswierszcz/shelfmark/backend/internal/obs"
)

type projectUploadResponse struct {
	ProjectID   string       `json:"project_id"`
	ProjectName string       `json:"project_name"`
	BatchID     string       `json:"batch_id"`
	Created     int          `json:"created"`
	Skipped     []SkippedRow `json:"skipped"`
}

// ProjectUploadHandler returns a handler for POST /api/projects/upload: it
// accepts a multipart file upload of a project name plus a CycloneDX SBOM,
// auto-ingests any purl the catalog doesn't already know (enqueueing only
// the newly-created, still-"pending" ones for background categorization so
// an already-categorized or manually-corrected library is never silently
// re-processed), and replaces the project's recorded library membership
// (direct/transitive) with the SBOM's current contents.
func ProjectUploadHandler(store *Store, queue Enqueuer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

		session, ok := auth.SessionFromContext(r.Context())
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// Parse the multipart form explicitly so an oversized body is
		// caught here with a specific message, rather than silently
		// discarded by FormValue (which swallows parse errors and would
		// otherwise surface as a misleading "missing project_name" 400).
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeCatalogError(w, r, http.StatusBadRequest, "uploaded file exceeds the 10MB limit", nil)
				return
			}
		}

		projectName := strings.TrimSpace(r.FormValue("project_name"))
		if projectName == "" {
			writeCatalogError(w, r, http.StatusBadRequest, "missing project_name", nil)
			return
		}

		file, _, err := r.FormFile("file")
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeCatalogError(w, r, http.StatusBadRequest, "uploaded file exceeds the 10MB limit", nil)
				return
			}
			writeCatalogError(w, r, http.StatusBadRequest, "missing file", err)
			return
		}
		defer file.Close()

		inventory, err := ParseProjectInventory(file)
		if err != nil {
			writeCatalogError(w, r, http.StatusBadRequest, err.Error(), nil)
			return
		}
		result, err := store.ImportManualProject(r.Context(), projectName, session.Email, inventory)
		if err != nil {
			writeCatalogError(w, r, http.StatusInternalServerError, "failed to import project", err)
			return
		}
		for _, lib := range result.Pending {
			queue.Enqueue(lib)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(result)
	}
}

// projectReportCategory is one category a project report library is
// attached to, mirroring libraryResponse's shape for consistency with
// ListOrganizationLibrariesHandler.
type projectReportCategory struct {
	CategoryID      string `json:"category_id"`
	CategoryName    string `json:"category_name"`
	Strategic       bool   `json:"strategic"`
	RetireCandidate bool   `json:"retire_candidate"`
}

// projectReportLibrary is one library of a project's redundancy report,
// grouping its ProjectReportRow entries (one per category) under a single
// library record.
type projectReportLibrary struct {
	Library
	ClassificationOrigin *string                 `json:"classification_origin"`
	CatalogReleaseID     *string                 `json:"catalog_release_id"`
	IsDirect             *bool                   `json:"is_direct"`
	DependencyRole       string                  `json:"dependency_role"`
	RoleSource           string                  `json:"role_source"`
	DependencyScope      string                  `json:"dependency_scope"`
	ScopeEvidence        string                  `json:"scope_evidence"`
	Categories           []projectReportCategory `json:"categories"`
}

// ProjectReportHandler returns a handler for GET
// /api/projects/{projectID}/report: it computes the project's redundancy
// report and groups it by library, each annotated with its categories and
// their strategic/retire-candidate status. Every library recorded against
// the project is listed; one without categories has categories: [] and its
// status tells the client why. It responds 404 if projectID
// does not name an existing project (a report for a nonexistent project is
// a real error, unlike BatchProgressHandler's empty-map-on-unknown-batch
// behavior, which is legitimate for a batch that simply has no libraries
// yet).
func ProjectReportHandler(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		projectID := r.PathValue("projectID")

		ctx := r.Context()
		exists, err := store.projectExists(ctx, projectID)
		if err != nil {
			writeCatalogError(w, r, http.StatusInternalServerError, "failed to check project existence", err, "project_id", projectID)
			return
		}
		if !exists {
			writeCatalogError(w, r, http.StatusNotFound, "project not found", nil)
			return
		}

		rows, err := store.ProjectReport(ctx, projectID)
		if err != nil {
			writeCatalogError(w, r, http.StatusInternalServerError, "failed to compute project report", err, "project_id", projectID)
			return
		}

		var (
			order []string
			byID  = map[string]*projectReportLibrary{}
		)
		for _, row := range rows {
			lib, ok := byID[row.LibraryID]
			if !ok {
				lib = &projectReportLibrary{
					Library: Library{
						ID:         row.LibraryID,
						Purl:       row.Purl,
						Name:       row.Name,
						Ecosystem:  row.Ecosystem,
						GithubRepo: row.GithubRepo,
						Status:     row.Status,
					},
					ClassificationOrigin: row.ClassificationOrigin, CatalogReleaseID: row.CatalogReleaseID,
					IsDirect:       roleDirect(row.DependencyRole),
					DependencyRole: row.DependencyRole, RoleSource: row.RoleSource,
					DependencyScope: row.DependencyScope, ScopeEvidence: row.ScopeEvidence,
					Categories: []projectReportCategory{},
				}
				byID[row.LibraryID] = lib
				order = append(order, row.LibraryID)
			}
			if row.CategoryID == nil {
				// Uncategorized library: listed with categories: [] and
				// its status, rather than dropped from the report.
				continue
			}
			lib.Categories = append(lib.Categories, projectReportCategory{
				CategoryID:      *row.CategoryID,
				CategoryName:    *row.CategoryName,
				Strategic:       row.Strategic,
				RetireCandidate: row.RetireCandidate,
			})
		}

		resp := make([]projectReportLibrary, len(order))
		for i, id := range order {
			resp[i] = *byID[id]
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			obs.LogWarn(r, "failed to encode response", err)
		}
	}
}

// ListProjectsHandler returns a handler for GET /api/projects: it lists
// every uploaded project for the frontend's project picker.
func ListProjectsHandler(store *Store, projectURL ...func(string) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		projects, err := store.ListProjects(r.Context())
		if err != nil {
			writeCatalogError(w, r, http.StatusInternalServerError, "failed to list projects", err)
			return
		}

		if len(projectURL) > 0 {
			for i := range projects {
				if projects[i].Source != nil {
					projects[i].Source.URL = projectURL[0](projects[i].Source.UUID)
				}
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(projects); err != nil {
			obs.LogWarn(r, "failed to encode response", err)
		}
	}
}

// DeleteProjectHandler returns a handler for DELETE /api/projects/{projectID}.
func DeleteProjectHandler(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		projectID := r.PathValue("projectID")
		if err := store.DeleteProject(r.Context(), projectID); err != nil {
			if errors.Is(err, ErrManagedProject) {
				writeCatalogError(w, r, http.StatusConflict, "disable synchronization to retain this managed project", nil)
				return
			}
			if errors.Is(err, ErrProjectNotFound) {
				writeCatalogError(w, r, http.StatusNotFound, "project not found", nil)
				return
			}
			writeCatalogError(w, r, http.StatusInternalServerError, "failed to delete project", err, "project_id", projectID)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func roleDirect(role string) *bool {
	if role == "unknown" {
		return nil
	}
	v := role == "direct"
	return &v
}
