package catalog

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrClassificationInput = errors.New("catalog: invalid classification input")

// Classification is the effective complete set, including an intentionally empty
// override. No revision means unknown; a withdrawn public head never revives an older one.
type Classification struct {
	PackageKey  string   `json:"package_key"`
	RevisionID  *string  `json:"revision_id"`
	Origin      *string  `json:"origin"`
	State       string   `json:"state"`
	Scope       string   `json:"scope"`
	Author      *string  `json:"author"`
	Reason      *string  `json:"reason"`
	ReleaseID   *string  `json:"release_id"`
	CategoryIDs []string `json:"category_ids"`
}

func (s *Store) Classification(ctx context.Context, libraryID string) (Classification, error) {
	var result Classification
	err := s.pool.QueryRow(ctx, `SELECT p.package_key, e.revision_id, e.origin,
        COALESCE(e.state, 'unclassified'), CASE WHEN e.revision_id IS NULL THEN 'none'
        WHEN e.scope_library_id IS NULL THEN 'package' ELSE 'library' END,
        e.author, e.reason, e.release_id,
        ARRAY(SELECT rc.category_id::text FROM classification_revision_categories rc
            WHERE rc.revision_id = e.revision_id AND e.state <> 'withdrawn' ORDER BY rc.category_id)
        FROM libraries l JOIN packages p ON p.id = l.package_id
        JOIN effective_library_classifications e ON e.library_id = l.id WHERE l.id = $1`, libraryID).
		Scan(&result.PackageKey, &result.RevisionID, &result.Origin, &result.State, &result.Scope,
			&result.Author, &result.Reason, &result.ReleaseID, &result.CategoryIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrInvalidReference
	}
	return result, err
}

// classificationTx serializes every classification/projection writer. It also
// excludes the insert trigger so a new version cannot miss a concurrent update.
func (s *Store) classificationTx(ctx context.Context) (pgx.Tx, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'; SELECT pg_advisory_xact_lock(734002, 8)`); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

type classificationCategory struct{ ID, Source string }

type classificationRevision struct {
	PackageID                     string
	LibraryID                     *string
	Origin, State, Author, Reason string
	ReleaseID                     *string
	Categories                    []classificationCategory
}

func writeClassificationRevision(ctx context.Context, tx pgx.Tx, r classificationRevision) error {
	if _, err := tx.Exec(ctx, `UPDATE classification_revisions SET active = false
        WHERE active AND package_id = $1 AND library_id IS NOT DISTINCT FROM $2::uuid
        AND (library_id IS NOT NULL OR origin = $3)`, r.PackageID, r.LibraryID, r.Origin); err != nil {
		return err
	}
	var revisionID string
	if err := tx.QueryRow(ctx, `INSERT INTO classification_revisions
        (package_id, library_id, origin, state, author, reason, release_id)
        VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		r.PackageID, r.LibraryID, r.Origin, r.State, r.Author, r.Reason, r.ReleaseID).Scan(&revisionID); err != nil {
		return err
	}
	for _, c := range r.Categories {
		if _, err := tx.Exec(ctx, `INSERT INTO classification_revision_categories(revision_id, category_id, source)
            VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, revisionID, c.ID, c.Source); err != nil {
			return err
		}
	}
	// Consume the IDs before issuing another query on this transaction connection.
	rows, err := tx.Query(ctx, `SELECT id::text FROM libraries WHERE package_id = $1 ORDER BY id`, r.PackageID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `SELECT project_library_classification($1)`, id); err != nil {
			return err
		}
	}
	return nil
}

func classificationReference(ctx context.Context, tx pgx.Tx, libraryID string) (string, error) {
	var packageID string
	err := tx.QueryRow(ctx, `SELECT package_id FROM libraries WHERE id = $1`, libraryID).Scan(&packageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrInvalidReference
	}
	return packageID, err
}

func classificationWriteError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidReference
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "22P02") {
		return ErrInvalidReference
	}
	return err
}

// OverrideClassification replaces the entire set at the selected scope. An empty
// set is a reviewed decision, retained until RestoreClassification is called.
func (s *Store) OverrideClassification(ctx context.Context, libraryID, scope string, categoryIDs []string, author, reason string) error {
	if (scope != "library" && scope != "package") || strings.TrimSpace(author) == "" || strings.TrimSpace(reason) == "" {
		return ErrClassificationInput
	}
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	packageID, err := classificationReference(ctx, tx, libraryID)
	if err != nil {
		return classificationWriteError(err)
	}
	r := classificationRevision{PackageID: packageID, Origin: "local", State: "reviewed", Author: author, Reason: reason}
	if scope == "library" {
		r.LibraryID = &libraryID
	}
	for _, id := range categoryIDs {
		r.Categories = append(r.Categories, classificationCategory{id, "manual"})
	}
	if err := writeClassificationRevision(ctx, tx, r); err != nil {
		return classificationWriteError(err)
	}
	return tx.Commit(ctx)
}

// RestoreClassification removes the local head, preserving its audit history.
// Library scope includes migrated legacy decisions; removing it opts into inheritance.
func (s *Store) RestoreClassification(ctx context.Context, libraryID, scope, author, reason string) error {
	if (scope != "library" && scope != "package") || strings.TrimSpace(author) == "" || strings.TrimSpace(reason) == "" {
		return ErrClassificationInput
	}
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	packageID, err := classificationReference(ctx, tx, libraryID)
	if err != nil {
		return classificationWriteError(err)
	}
	var target *string
	if scope == "library" {
		target = &libraryID
	}
	// Restoration is an auditable operation distinct from the immutable revision content.
	if _, err := tx.Exec(ctx, `INSERT INTO classification_restorations(package_id, library_id, author, reason)
        VALUES ($1,$2,$3,$4)`, packageID, target, author, reason); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE classification_revisions SET active = false
        WHERE active AND package_id = $1 AND library_id IS NOT DISTINCT FROM $2::uuid AND origin <> 'public'`, packageID, target); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id::text FROM libraries WHERE package_id = $1 ORDER BY id`, packageID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `SELECT project_library_classification($1)`, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ApplyPublicClassification is the internal cache contract for the future
// snapshot importer. No HTTP publication endpoint is exposed by Organization Server.
// Only reviewed public taxonomy entries can enter this layer.
func (s *Store) ApplyPublicClassification(ctx context.Context, packageKey, releaseID string, categoryIDs []string, withdrawn bool) error {
	parts := strings.Split(packageKey, ":")
	if len(parts) != 3 || parts[0] != "maven" || parts[1] == "" || parts[2] == "" || strings.ContainsAny(parts[1]+parts[2], "/") {
		return ErrClassificationInput
	}
	if strings.TrimSpace(releaseID) == "" || (withdrawn && len(categoryIDs) > 0) {
		return ErrClassificationInput
	}
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var packageID string
	if err := tx.QueryRow(ctx, `INSERT INTO packages(package_key) VALUES ($1)
        ON CONFLICT(package_key) DO UPDATE SET package_key = EXCLUDED.package_key RETURNING id`, packageKey).Scan(&packageID); err != nil {
		return err
	}
	r := classificationRevision{PackageID: packageID, Origin: "public", State: "reviewed", Author: "catalog", Reason: "Catalog cache update", ReleaseID: &releaseID}
	if withdrawn {
		r.State = "withdrawn"
	}
	for _, id := range slices.Compact(slices.Sorted(slices.Values(categoryIDs))) {
		var public bool
		if err := tx.QueryRow(ctx, `SELECT taxonomy_key LIKE 'public:%' FROM categories WHERE id = $1`, id).Scan(&public); err != nil {
			return classificationWriteError(err)
		}
		if !public {
			return ErrClassificationInput
		}
		r.Categories = append(r.Categories, classificationCategory{id, "public"})
	}
	if err := writeClassificationRevision(ctx, tx, r); err != nil {
		return classificationWriteError(err)
	}
	return tx.Commit(ctx)
}

// ResolveLibrary settles unknown input locally. It never constructs or calls
// metadata/LLM clients and is safe for startup recovery in organization mode.
func (s *Store) ResolveLibrary(ctx context.Context, libraryID string) error {
	_, err := s.pool.Exec(ctx, `SELECT project_library_classification($1)`, libraryID)
	return err
}

// attachClassificationCategory preserves the old additive API, but records a
// complete revision and rebuilds the projection atomically. Automated processing
// cannot replace a human override that arrived while the network call ran.
func (s *Store) attachClassificationCategory(ctx context.Context, libraryID, categoryID, source, author string) error {
	if source != "manual" && source != "github" && source != "llm" {
		return ErrClassificationInput
	}
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	packageID, err := classificationReference(ctx, tx, libraryID)
	if err != nil {
		return classificationWriteError(err)
	}
	var human bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM classification_revisions WHERE library_id = $1 AND active AND origin = 'local')`, libraryID).Scan(&human); err != nil {
		return err
	}
	if source != "manual" && human {
		return tx.Commit(ctx)
	}
	rows, err := tx.Query(ctx, `SELECT category_id::text, source FROM library_categories WHERE library_id = $1`, libraryID)
	if err != nil {
		return err
	}
	cats, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (classificationCategory, error) {
		var c classificationCategory
		err := row.Scan(&c.ID, &c.Source)
		return c, err
	})
	if err != nil {
		return err
	}
	r := classificationRevision{PackageID: packageID, LibraryID: &libraryID, Origin: "legacy", State: "automated", Author: author, Reason: "Add category"}
	if source == "manual" {
		r.Origin, r.State = "local", "reviewed"
	}
	for _, c := range cats {
		if c.ID != categoryID {
			r.Categories = append(r.Categories, c)
		}
	}
	r.Categories = append(r.Categories, classificationCategory{categoryID, source})
	if err := writeClassificationRevision(ctx, tx, r); err != nil {
		return classificationWriteError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("catalog: commit classification: %w", err)
	}
	return nil
}

func (s *Store) saveAutomatedClassification(ctx context.Context, libraryID string, cats []classificationCategory, repo *string) error {
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	packageID, err := classificationReference(ctx, tx, libraryID)
	if err != nil {
		return err
	}
	var protected bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM classification_revisions
        WHERE package_id = $1 AND active AND origin IN ('local', 'public')
          AND (library_id = $2 OR library_id IS NULL))`, packageID, libraryID).Scan(&protected); err != nil {
		return err
	}
	if !protected && len(cats) > 0 {
		r := classificationRevision{PackageID: packageID, LibraryID: &libraryID, Origin: "legacy", State: "automated", Author: "pipeline", Reason: "Automated classification", Categories: cats}
		if err := writeClassificationRevision(ctx, tx, r); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `SELECT project_library_classification($1)`, libraryID); err != nil {
		return err
	}
	if repo != nil {
		if _, err := tx.Exec(ctx, `UPDATE libraries SET github_repo = $2 WHERE id = $1`, libraryID, repo); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
