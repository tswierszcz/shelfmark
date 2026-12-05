package catalog

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// RequestDTClassifications durably schedules previously unattempted unknowns.
// The classification lock serializes selection with imports and human/catalog
// updates. A committed pending row survives a crash before Enqueue; Sweep recovers
// it. Terminal uncertain/failed outcomes are not retried on every inventory sync.
func (s *Store) RequestDTClassifications(ctx context.Context, sourceID string) ([]Library, error) {
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `UPDATE libraries l SET status='pending', error_detail=NULL,
 automatic_classification_requested_at=now(), updated_at=now()
 WHERE l.id IN (
 SELECT candidate.id FROM libraries candidate
 JOIN effective_library_classifications e ON e.library_id=candidate.id
 WHERE candidate.automatic_classification_requested_at IS NULL AND e.revision_id IS NULL
 AND EXISTS (SELECT 1 FROM project_libraries pl JOIN project_sources ps ON ps.project_id=pl.project_id
 WHERE pl.library_id=candidate.id AND ps.source_id=$1 AND ps.enabled AND ps.last_success_at IS NOT NULL)
 ORDER BY candidate.id LIMIT 100)
 RETURNING l.id,l.purl,l.name,l.ecosystem,l.github_repo,l.status,l.upload_batch_id,l.error_detail`, sourceID)
	if err != nil {
		return nil, err
	}
	libs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Library, error) {
		var lib Library
		err := row.Scan(&lib.ID, &lib.Purl, &lib.Name, &lib.Ecosystem, &lib.GithubRepo, &lib.Status, &lib.UploadBatchID, &lib.ErrorDetail)
		return lib, err
	})
	if err != nil {
		return nil, err
	}
	if libs == nil {
		libs = make([]Library, 0)
	}
	return libs, tx.Commit(ctx)
}

// ClaimAutomaticClassification rechecks knowledge and atomically claims work.
// Stale in-memory submissions cannot rerun terminal uncertain/failed attempts.
// An orphaned processing attempt can be reclaimed after the normal sweep age.
func (s *Store) ClaimAutomaticClassification(ctx context.Context, id string) (bool, error) {
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var known bool
	if err := tx.QueryRow(ctx, `SELECT revision_id IS NOT NULL FROM effective_library_classifications WHERE library_id=$1`, id).Scan(&known); err != nil {
		return false, err
	}
	if known {
		if _, err := tx.Exec(ctx, `SELECT project_library_classification($1)`, id); err != nil {
			return false, err
		}
		return false, tx.Commit(ctx)
	}
	tag, err := tx.Exec(ctx, `UPDATE libraries SET status='processing',error_detail=NULL,updated_at=now()
 WHERE id=$1 AND (status='pending' OR (status='processing' AND updated_at < now()-make_interval(secs=>$2)))`, id, StuckLibraryAge.Seconds())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, tx.Commit(ctx)
}
