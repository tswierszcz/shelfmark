package catalog

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type ManagedProject struct {
	Classification ClassificationProgress `json:"classification"`
	ID             string                 `json:"id"`
	ProjectID      string                 `json:"project_id"`
	UUID           string                 `json:"uuid"`
	Name           string                 `json:"name"`
	Version        string                 `json:"version"`
	NextSync       *time.Time             `json:"next_sync_at"`
	Enabled        bool                   `json:"enabled"`
	LastSuccess    *time.Time             `json:"last_success_at"`
	Status         string                 `json:"status"`
	ErrorCode      *string                `json:"error_code"`
	Imported       int                    `json:"imported_count"`
	Skipped        int                    `json:"skipped_count"`
	Unknown        int                    `json:"unknown_count"`
	EmptyDigest    *string                `json:"empty_digest,omitempty"`
	URL            string                 `json:"url,omitempty"`
}

type ClassificationProgress struct {
	Pending     int `json:"pending"`
	Processing  int `json:"processing"`
	Categorized int `json:"categorized"`
	NeedsManual int `json:"needs_manual"`
	Failed      int `json:"failed"`
}
type SyncRun struct {
	ID              string     `json:"id"`
	Reason          string     `json:"reason"`
	RecoveryCount   int        `json:"-"`
	ProjectSourceID string     `json:"project_source_id"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	FinishedAt      *time.Time `json:"finished_at"`
	ErrorCode       *string    `json:"error_code"`
	Imported        int        `json:"imported_count"`
	Skipped         int        `json:"skipped_count"`
	Unknown         int        `json:"unknown_count"`
	ExternalUUID    string     `json:"-"`
	LeaseToken      string     `json:"-"`
	AcceptedEmpty   *string    `json:"-"`
}

func (s *Store) EnsureIntegrationSource(ctx context.Context, instance string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `INSERT INTO integration_sources(kind,instance_id) VALUES('dependency_track',$1)
 ON CONFLICT(instance_id) DO UPDATE SET instance_id=EXCLUDED.instance_id RETURNING id`, instance).Scan(&id)
	return id, err
}
func (s *Store) SelectManagedProject(ctx context.Context, source, uuid, name, version, actor string) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1||':'||$2,0))`, source, uuid); err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, `SELECT project_id FROM project_sources WHERE source_id=$1 AND external_uuid=$2`, source, uuid).Scan(&id)
	if err == nil {
		return id, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if err = tx.QueryRow(ctx, `INSERT INTO projects(name,created_by,origin) VALUES($1,$2,'dependency_track') RETURNING id`, name, actor).Scan(&id); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO project_sources(source_id,external_uuid,project_id,source_name,source_version) VALUES($1,$2,$3,$4,$5)`, source, uuid, id, name, version); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}
func (s *Store) ListManagedProjects(ctx context.Context, source string) ([]ManagedProject, error) {
	rows, err := s.pool.Query(ctx, `SELECT ps.id,ps.project_id,ps.external_uuid,ps.source_name,ps.source_version,ps.enabled,ps.last_success_at,ps.next_sync_at,
 COALESCE(r.status,'not_synced'),r.error_code,ps.imported_count,ps.skipped_count,ps.unknown_count,ps.empty_digest,
 c.pending,c.processing,c.categorized,c.needs_manual,c.failed
 FROM project_sources ps LEFT JOIN LATERAL(SELECT status,error_code FROM project_sync_runs WHERE project_source_id=ps.id ORDER BY created_at DESC,id DESC LIMIT 1)r ON true
 CROSS JOIN LATERAL(SELECT count(*) FILTER(WHERE l.status='pending') AS pending,
 count(*) FILTER(WHERE l.status='processing') AS processing,
 count(*) FILTER(WHERE l.status='categorized') AS categorized,
 count(*) FILTER(WHERE l.status='needs_manual') AS needs_manual,
 count(*) FILTER(WHERE l.status='failed') AS failed
 FROM project_libraries pl JOIN libraries l ON l.id=pl.library_id WHERE pl.project_id=ps.project_id)c
 WHERE ps.source_id=$1 ORDER BY ps.source_name,ps.source_version,ps.external_uuid`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ManagedProject, 0)
	for rows.Next() {
		var p ManagedProject
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.UUID, &p.Name, &p.Version, &p.Enabled, &p.LastSuccess, &p.NextSync, &p.Status, &p.ErrorCode, &p.Imported, &p.Skipped, &p.Unknown, &p.EmptyDigest,
			&p.Classification.Pending, &p.Classification.Processing, &p.Classification.Categorized, &p.Classification.NeedsManual, &p.Classification.Failed); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}
func (s *Store) EnqueueProjectSync(ctx context.Context, source, uuid, actor string, emptyDigest *string) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var id string
	var enabled bool
	var pendingEmpty *string
	if err = tx.QueryRow(ctx, `SELECT id,enabled,empty_digest FROM project_sources WHERE source_id=$1 AND external_uuid=$2 FOR UPDATE`, source, uuid).Scan(&id, &enabled, &pendingEmpty); err != nil {
		return "", err
	}
	if !enabled {
		return "", ErrStaleSync
	}
	if emptyDigest != nil && (pendingEmpty == nil || *emptyDigest != *pendingEmpty) {
		return "", ErrEmptyInventory
	}
	var runID string
	err = tx.QueryRow(ctx, `SELECT id FROM project_sync_runs WHERE project_source_id=$1 AND status IN ('queued','running')`, id).Scan(&runID)
	if err == nil {
		return runID, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if err = tx.QueryRow(ctx, `INSERT INTO project_sync_runs(project_source_id,requested_by,accepted_empty_digest) VALUES($1,$2,$3) RETURNING id`, id, actor, emptyDigest).Scan(&runID); err != nil {
		return "", err
	}
	return runID, tx.Commit(ctx)
}
func (s *Store) SetManagedProjectEnabled(ctx context.Context, source, uuid string, enabled bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id string
	if err = tx.QueryRow(ctx, `UPDATE project_sources SET enabled=$3,next_sync_at=NULL WHERE source_id=$1 AND external_uuid=$2 RETURNING id`, source, uuid, enabled).Scan(&id); err != nil {
		return err
	}
	if !enabled {
		if _, err = tx.Exec(ctx, `UPDATE project_sync_runs SET status='interrupted',error_code='disabled',finished_at=now(),lease_token=NULL,lease_until=NULL WHERE project_source_id=$1 AND status IN ('queued','running')`, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func (s *Store) RecoverProjectSyncs(ctx context.Context, source string) error {
	_, err := s.pool.Exec(ctx, `WITH locked_sources AS MATERIALIZED (
 SELECT ps.id,ps.enabled FROM project_sources ps WHERE ps.source_id=$1
 AND EXISTS(SELECT 1 FROM project_sync_runs r WHERE r.project_source_id=ps.id AND r.status='running' AND r.lease_until<=now())
 FOR UPDATE OF ps SKIP LOCKED
 ), expired AS (
 UPDATE project_sync_runs r SET status='interrupted',error_code=CASE WHEN recovery_count>=2 THEN 'recovery_exhausted' ELSE 'lease_expired' END,finished_at=now()
 FROM locked_sources ps WHERE r.project_source_id=ps.id AND r.status='running' AND r.lease_until<=now()
 RETURNING r.project_source_id,r.requested_by,r.accepted_empty_digest,r.reason,r.recovery_count)
 INSERT INTO project_sync_runs(project_source_id,requested_by,accepted_empty_digest,reason,recovery_count)
 SELECT e.project_source_id,e.requested_by,e.accepted_empty_digest,e.reason,e.recovery_count+1 FROM expired e JOIN locked_sources ps ON ps.id=e.project_source_id WHERE ps.enabled AND e.recovery_count<2`, source)
	return err
}
func (s *Store) ClaimProjectSync(ctx context.Context, source string) (*SyncRun, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var r SyncRun
	err = tx.QueryRow(ctx, `SELECT r.id,r.project_source_id,ps.external_uuid,r.accepted_empty_digest,r.reason,r.recovery_count FROM project_sync_runs r JOIN project_sources ps ON ps.id=r.project_source_id
 WHERE ps.source_id=$1 AND ps.enabled AND r.status='queued' ORDER BY r.created_at,r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`, source).Scan(&r.ID, &r.ProjectSourceID, &r.ExternalUUID, &r.AcceptedEmpty, &r.Reason, &r.RecoveryCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = tx.QueryRow(ctx, `UPDATE project_sync_runs SET status='running',started_at=now(),lease_token=gen_random_uuid(),lease_until=now()+interval '3 minutes' WHERE id=$1 RETURNING lease_token`, r.ID).Scan(&r.LeaseToken); err != nil {
		return nil, err
	}
	return &r, tx.Commit(ctx)
}
func (s *Store) FailProjectSync(ctx context.Context, r SyncRun, code string, emptyDigest *string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Keep source -> run lock order consistent with disable and successful finalization.
	if _, err = tx.Exec(ctx, `SELECT id FROM project_sources WHERE id=$1 FOR UPDATE`, r.ProjectSourceID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE project_sync_runs SET status='failed',error_code=$3,finished_at=now(),lease_until=NULL
 WHERE id=$1 AND lease_token=$2 AND status='running' AND lease_until>clock_timestamp() AND project_source_id=$4`, r.ID, r.LeaseToken, code, r.ProjectSourceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrStaleSync
	}
	if emptyDigest != nil {
		if _, err = tx.Exec(ctx, `UPDATE project_sources SET empty_digest=$2 WHERE id=$1`, r.ProjectSourceID, emptyDigest); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func (s *Store) FinalizeProjectSync(ctx context.Context, r SyncRun, name, version string, inventory ProjectInventory) error {
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var projectID string
	var enabled bool
	if err = tx.QueryRow(ctx, `SELECT project_id,enabled FROM project_sources WHERE id=$1 FOR UPDATE`, r.ProjectSourceID).Scan(&projectID, &enabled); err != nil {
		return err
	}
	if !enabled {
		return ErrStaleSync
	}
	var valid bool
	if err = tx.QueryRow(ctx, `SELECT status='running' AND lease_token=$2 AND lease_until>now() FROM project_sync_runs WHERE id=$1 AND project_source_id=$3 FOR UPDATE`, r.ID, r.LeaseToken, r.ProjectSourceID).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return ErrStaleSync
	}
	if len(inventory.Libraries) == 0 {
		if inventory.ComponentCount > 0 {
			return ErrUnsupportedInventory
		}
		if r.Reason == "scheduled" || r.AcceptedEmpty == nil || *r.AcceptedEmpty != inventory.Digest {
			return ErrEmptyInventory
		}
	}
	result, err := importProjectTx(ctx, tx, projectID, name, inventory, true)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE projects SET name=$2,updated_at=now() WHERE id=$1`, projectID, name); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE project_sources SET source_name=$2,source_version=$3,last_success_at=now(),inventory_digest=$4,
 imported_count=$5,skipped_count=$6,unknown_count=$7,empty_digest=NULL WHERE id=$1`, r.ProjectSourceID, name, version, inventory.Digest, result.Created, len(inventory.Skipped), inventory.UnknownCount); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE project_sync_runs SET status='succeeded',finished_at=now(),lease_until=NULL,imported_count=$2,skipped_count=$3,unknown_count=$4
 WHERE id=$1 AND status='running' AND lease_token=$5 AND lease_until>clock_timestamp() AND project_source_id=$6`, r.ID, result.Created, len(inventory.Skipped), inventory.UnknownCount, r.LeaseToken, r.ProjectSourceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrStaleSync
	}
	return tx.Commit(ctx)
}
func (s *Store) ProjectSyncRuns(ctx context.Context, projectID string) ([]SyncRun, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.id,r.project_source_id,r.status,r.reason,r.created_at,r.finished_at,r.error_code,r.imported_count,r.skipped_count,r.unknown_count
 FROM project_sync_runs r JOIN project_sources ps ON ps.id=r.project_source_id WHERE ps.project_id=$1 ORDER BY r.created_at DESC,r.id DESC LIMIT 50`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]SyncRun, 0)
	for rows.Next() {
		var r SyncRun
		if err := rows.Scan(&r.ID, &r.ProjectSourceID, &r.Status, &r.Reason, &r.CreatedAt, &r.FinishedAt, &r.ErrorCode, &r.Imported, &r.Skipped, &r.Unknown); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// LatestIntegrationError exposes only a safe code, without project identities.
func (s *Store) LatestIntegrationError(ctx context.Context, source string) (*string, error) {
	var code *string
	err := s.pool.QueryRow(ctx, `SELECT r.error_code FROM project_sync_runs r
 JOIN project_sources ps ON ps.id=r.project_source_id WHERE ps.source_id=$1
 ORDER BY r.created_at DESC,r.id DESC LIMIT 1`, source).Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return code, err
}
