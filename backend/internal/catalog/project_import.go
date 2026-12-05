package catalog

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrManagedProject = errors.New("project is managed by Dependency-Track")
var ErrEmptyInventory = errors.New("empty inventory requires confirmation")
var ErrUnsupportedInventory = errors.New("inventory has no supported libraries")
var ErrStaleSync = errors.New("sync lease expired or source disabled")

type ProjectImportResult struct {
	ProjectID    string       `json:"project_id"`
	ProjectName  string       `json:"project_name"`
	BatchID      string       `json:"batch_id"`
	Created      int          `json:"created"`
	Skipped      []SkippedRow `json:"skipped"`
	UnknownCount int          `json:"unknown_count"`
	Pending      []Library    `json:"-"`
}

func (s *Store) ImportManualProject(ctx context.Context, name, actor string, inventory ProjectInventory) (ProjectImportResult, error) {
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return ProjectImportResult{}, err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO projects(name,created_by) VALUES($1,$2)
 ON CONFLICT(lower(name)) WHERE origin='manual' DO UPDATE SET updated_at=now() RETURNING id,name`, name, actor).Scan(&id, &name)
	if err != nil {
		return ProjectImportResult{}, err
	}
	result, err := importProjectTx(ctx, tx, id, name, inventory, false)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

func importProjectTx(ctx context.Context, tx pgx.Tx, id, name string, inventory ProjectInventory, localOnly bool) (ProjectImportResult, error) {
	batch, err := newBatchID()
	if err != nil {
		return ProjectImportResult{}, err
	}
	result := ProjectImportResult{ProjectID: id, ProjectName: name, BatchID: batch, Skipped: inventory.Skipped, UnknownCount: inventory.UnknownCount, Pending: make([]Library, 0)}
	if result.Skipped == nil {
		result.Skipped = make([]SkippedRow, 0)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM project_libraries WHERE project_id=$1`, id); err != nil {
		return result, err
	}
	for _, lib := range inventory.Libraries {
		if _, err = tx.Exec(ctx, `INSERT INTO libraries(purl,name,ecosystem,upload_batch_id) VALUES($1,$2,$3,$4) ON CONFLICT(purl) DO NOTHING`, lib.Purl, lib.Name, lib.Ecosystem, batch); err != nil {
			return result, err
		}
		var l Library
		if err = tx.QueryRow(ctx, `SELECT id,purl,name,ecosystem,status,upload_batch_id FROM libraries WHERE purl=$1`, lib.Purl).Scan(&l.ID, &l.Purl, &l.Name, &l.Ecosystem, &l.Status, &l.UploadBatchID); err != nil {
			return result, err
		}
		if localOnly {
			// An inventory refresh must not settle or reset an automatic job
			// that is already queued/running (or erase its terminal error).
			if _, err = tx.Exec(ctx, `SELECT project_library_classification(id,
 NOT (automatic_classification_requested_at IS NOT NULL AND status IN ('pending','processing','failed')))
 FROM libraries WHERE id=$1`, l.ID); err != nil {
				return result, err
			}
		} else if l.Status == "pending" {
			result.Pending = append(result.Pending, l)
		}
		var direct *bool
		roleSource := "graph"
		role := inventory.Roles[lib.Purl]
		if role == "direct" || role == "transitive" {
			v := role == "direct"
			direct = &v
		} else {
			roleSource = "unknown"
		}
		scope := inventory.Scopes[lib.Purl]
		if scope == (ComponentScope{}) {
			scope = ComponentScope{Value: "unknown", Evidence: "missing"}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO project_libraries(project_id,library_id,is_direct,role_source,dependency_scope,scope_evidence) VALUES($1,$2,$3,$4,$5,$6)`, id, l.ID, direct, roleSource, scope.Value, scope.Evidence); err != nil {
			return result, err
		}
		result.Created++
	}
	return result, nil
}
