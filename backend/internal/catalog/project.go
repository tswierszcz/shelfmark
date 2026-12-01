package catalog

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrProjectNotFound is returned when a project deletion matches no row or
// the supplied project ID is not a valid UUID.
var ErrProjectNotFound = errors.New("catalog: project not found")

// Project is a full projects row: a named, free-text-identified grouping of
// libraries uploaded together via a project SBOM.
type Project struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	CreatedBy string                 `json:"created_by"`
	CreatedAt time.Time              `json:"created_at"`
	Origin    string                 `json:"origin"`
	Source    *ProjectSourceMetadata `json:"source,omitempty"`
}

type ProjectSourceMetadata struct {
	UUID        string     `json:"uuid"`
	Version     string     `json:"version"`
	Enabled     bool       `json:"enabled"`
	LastSuccess *time.Time `json:"last_success_at,omitempty"`
	Status      string     `json:"status"`
	Skipped     int        `json:"skipped_count"`
	Unknown     int        `json:"unknown_count"`
	URL         string     `json:"url,omitempty"`
}

// ProjectLibraryEntry is one row to insert into project_libraries, as built
// by the upload handler from a resolved Library plus the SBOM parser's
// direct/transitive classification.
type ProjectLibraryEntry struct {
	LibraryID string
	IsDirect  bool
	Scope     ComponentScope
}

// ProjectReportRow is one (library, category) pair of a project's
// redundancy report, as returned by ProjectReport. A library attached to
// multiple categories produces multiple rows; a library with no categories
// (still processing, needs_manual or failed) produces one row with nil
// CategoryID/CategoryName, so it is never hidden from the report.
type ProjectReportRow struct {
	LibraryID            string  `json:"library_id"`
	ClassificationOrigin *string `json:"classification_origin"`
	CatalogReleaseID     *string `json:"catalog_release_id"`
	Purl                 string  `json:"purl"`
	Name                 string  `json:"name"`
	Ecosystem            string  `json:"ecosystem"`
	GithubRepo           *string `json:"github_repo"`
	Status               string  `json:"status"`
	IsDirect             bool    `json:"is_direct"`
	DependencyRole       string  `json:"dependency_role"`
	RoleSource           string  `json:"role_source"`
	DependencyScope      string  `json:"dependency_scope"`
	ScopeEvidence        string  `json:"scope_evidence"`
	CategoryID           *string `json:"category_id"`
	CategoryName         *string `json:"category_name"`
	Strategic            bool    `json:"strategic"`
	RetireCandidate      bool    `json:"retire_candidate"`
}

// FindOrCreateProject looks up a project by case-insensitive name, creating
// it if absent. A found project has its updated_at touched so the project's
// "last uploaded" time stays current, following the upsert idiom used by
// AttachCategory/MarkStrategic.
func (s *Store) FindOrCreateProject(ctx context.Context, name, createdBy string) (*Project, error) {
	row := s.pool.QueryRow(ctx,
		`INSERT INTO projects (name, created_by)
		 VALUES ($1, $2)
		 ON CONFLICT (lower(name)) WHERE origin = 'manual' DO UPDATE SET updated_at = now()
		 RETURNING id, name, created_by, created_at`,
		name, createdBy,
	)

	var p Project
	if err := row.Scan(&p.ID, &p.Name, &p.CreatedBy, &p.CreatedAt); err != nil {
		return nil, fmt.Errorf("catalog: failed to find or create project %q: %w", name, err)
	}

	return &p, nil
}

// DeleteProject removes a project and relies on the project_libraries foreign
// key cascade to remove its library membership.
func (s *Store) DeleteProject(ctx context.Context, projectID string) error {
	result, err := s.pool.Exec(ctx, `DELETE FROM projects WHERE id = $1 AND origin = 'manual'`, projectID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.InvalidTextRepresentation {
			return ErrProjectNotFound
		}
		return fmt.Errorf("catalog: failed to delete project: %w", err)
	}
	if result.RowsAffected() == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, projectID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrManagedProject
		}
		return ErrProjectNotFound
	}
	return nil
}

// LibrariesByPurls resolves full Library rows for purls, independent of
// upload_batch_id. CreateLibraries + a BatchID filter misses purls that
// already existed under a different batch, so callers that need every
// resolved library for a purl list (regardless of when it was first
// ingested) use this instead.
func (s *Store) LibrariesByPurls(ctx context.Context, purls []string) ([]Library, error) {
	if len(purls) == 0 {
		return nil, nil
	}

	rows, err := s.pool.Query(ctx,
		`SELECT id, purl, name, ecosystem, github_repo, status, upload_batch_id, error_detail
		 FROM libraries
		 WHERE purl = ANY($1)`,
		purls,
	)
	if err != nil {
		return nil, fmt.Errorf("catalog: failed to list libraries by purl: %w", err)
	}
	defer rows.Close()

	var libraries []Library
	for rows.Next() {
		var l Library
		if err := rows.Scan(&l.ID, &l.Purl, &l.Name, &l.Ecosystem, &l.GithubRepo, &l.Status, &l.UploadBatchID, &l.ErrorDetail); err != nil {
			return nil, fmt.Errorf("catalog: failed to scan library: %w", err)
		}
		libraries = append(libraries, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: failed to list libraries by purl: %w", err)
	}

	return libraries, nil
}

// ReplaceProjectLibraries replaces projectID's recorded library membership
// with entries in a single transaction (delete then bulk-insert), so a
// re-upload's library set never partially overlaps the previous one.
func (s *Store) ReplaceProjectLibraries(ctx context.Context, projectID string, entries []ProjectLibraryEntry) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("catalog: failed to begin project library replace: %w", err)
	}
	defer tx.Rollback(ctx)

	var origin string
	if err := tx.QueryRow(ctx, `SELECT origin FROM projects WHERE id=$1 FOR UPDATE`, projectID).Scan(&origin); err != nil {
		return err
	}
	if origin != "manual" {
		return ErrManagedProject
	}

	if _, err := tx.Exec(ctx, `DELETE FROM project_libraries WHERE project_id = $1`, projectID); err != nil {
		return fmt.Errorf("catalog: failed to clear project libraries: %w", err)
	}

	if len(entries) > 0 {
		batch := &pgx.Batch{}
		for _, entry := range entries {
			scope := entry.Scope
			if scope == (ComponentScope{}) {
				scope = ComponentScope{Value: "unknown", Evidence: "legacy"}
			}
			batch.Queue(
				`INSERT INTO project_libraries (project_id, library_id, is_direct, dependency_scope, scope_evidence) VALUES ($1, $2, $3, $4, $5)`,
				projectID, entry.LibraryID, entry.IsDirect, scope.Value, scope.Evidence,
			)
		}

		br := tx.SendBatch(ctx, batch)
		for range entries {
			if _, err := br.Exec(); err != nil {
				br.Close()
				return fmt.Errorf("catalog: failed to insert project library: %w", err)
			}
		}
		if err := br.Close(); err != nil {
			return fmt.Errorf("catalog: failed to insert project library: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("catalog: failed to commit project library replace: %w", err)
	}

	return nil
}

// projectExists reports whether a project with the given ID exists, letting
// ProjectReportHandler distinguish a nonexistent project (404) from one that
// exists but has no recorded libraries yet (200 with an empty report).
func (s *Store) projectExists(ctx context.Context, projectID string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM projects WHERE id = $1)`,
		projectID,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("catalog: failed to check project existence: %w", err)
	}

	return exists, nil
}

// ListProjects returns every project, most recently updated first, for the
// frontend's project picker.
func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT p.id,p.name,p.created_by,p.created_at,p.origin,COALESCE(ps.external_uuid::text,''),COALESCE(ps.source_version,''),
 COALESCE(ps.enabled,false),ps.last_success_at,COALESCE(r.status,'not_synced'),COALESCE(ps.skipped_count,0),COALESCE(ps.unknown_count,0)
 FROM projects p LEFT JOIN project_sources ps ON ps.project_id=p.id
 LEFT JOIN LATERAL(SELECT status FROM project_sync_runs WHERE project_source_id=ps.id ORDER BY created_at DESC,id DESC LIMIT 1)r ON true
 ORDER BY p.updated_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("catalog: failed to list projects: %w", err)
	}
	defer rows.Close()

	projects := []Project{}
	for rows.Next() {
		var p Project
		var source ProjectSourceMetadata
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedBy, &p.CreatedAt, &p.Origin, &source.UUID, &source.Version, &source.Enabled, &source.LastSuccess, &source.Status, &source.Skipped, &source.Unknown); err != nil {
			return nil, fmt.Errorf("catalog: failed to scan project: %w", err)
		}
		if source.UUID != "" {
			p.Source = &source
		}
		projects = append(projects, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: failed to list projects: %w", err)
	}

	return projects, nil
}

// ProjectReport computes projectID's redundancy report: one row per
// (library, category) pair of every library recorded against the project,
// plus one category-less row for each library with no categories. Strategic
// and RetireCandidate are computed in the same SQL snapshot as categories and
// provenance, so a concurrent catalog activation cannot mix old standards with
// new category sets. A strategic mark stays version-specific, while another
// version of its package is not a functional replacement candidate.
// A category-less row is never either.
func (s *Store) ProjectReport(ctx context.Context, projectID string) ([]ProjectReportRow, error) {

	rows, err := s.pool.Query(ctx,
		`SELECT pl.library_id, l.purl, l.name, l.ecosystem, l.github_repo, l.status, COALESCE(pl.is_direct,false),
            CASE WHEN pl.is_direct IS NULL THEN 'unknown' WHEN pl.is_direct THEN 'direct' ELSE 'transitive' END, pl.role_source,pl.dependency_scope,pl.scope_evidence,
		        c.id, c.name,e.origin,e.release_id,
 EXISTS(SELECT 1 FROM strategic_marks sm WHERE sm.library_id=l.id AND sm.category_id=c.id AND sm.active AND NOT sm.requires_review),
 (pl.is_direct IS TRUE AND pl.role_source='graph' AND EXISTS(SELECT 1 FROM strategic_marks sm WHERE sm.category_id=c.id AND sm.active AND NOT sm.requires_review) AND NOT EXISTS(SELECT 1 FROM strategic_marks sm JOIN libraries chosen ON chosen.id=sm.library_id WHERE chosen.package_id=l.package_id AND sm.category_id=c.id AND sm.active AND NOT sm.requires_review))
		 FROM project_libraries pl
		 JOIN libraries l ON l.id = pl.library_id
		 LEFT JOIN effective_library_classifications e ON e.library_id=l.id
		 LEFT JOIN library_categories lc ON lc.library_id = l.id
		 LEFT JOIN categories c ON c.id = lc.category_id
		 WHERE pl.project_id = $1
		 ORDER BY l.purl, c.name`,
		projectID,
	)
	if err != nil {
		return nil, fmt.Errorf("catalog: failed to compute project report: %w", err)
	}
	defer rows.Close()

	report := []ProjectReportRow{}
	for rows.Next() {
		var row ProjectReportRow
		if err := rows.Scan(
			&row.LibraryID, &row.Purl, &row.Name, &row.Ecosystem, &row.GithubRepo, &row.Status, &row.IsDirect, &row.DependencyRole, &row.RoleSource, &row.DependencyScope, &row.ScopeEvidence,
			&row.CategoryID, &row.CategoryName, &row.ClassificationOrigin, &row.CatalogReleaseID, &row.Strategic, &row.RetireCandidate,
		); err != nil {
			return nil, fmt.Errorf("catalog: failed to scan project report row: %w", err)
		}
		report = append(report, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: failed to compute project report: %w", err)
	}

	return report, nil
}
