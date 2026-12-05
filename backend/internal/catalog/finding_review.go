package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var ErrReviewInput = errors.New("invalid review input")
var ErrReviewConflict = errors.New("finding or decision changed; refresh before saving")
var ErrReviewActor = errors.New("review requires a current architect account")

type FindingMember struct {
	Purl                   string `json:"purl"`
	PackageID              string `json:"package_id"`
	IsDirect               *bool  `json:"is_direct"`
	RoleSource             string `json:"role_source"`
	Scope                  string `json:"scope"`
	ScopeEvidence          string `json:"scope_evidence"`
	ClassificationRevision string `json:"classification_revision"`
	ClassificationOrigin   string `json:"classification_origin"`
	CatalogReleaseID       string `json:"catalog_release_id"`
}
type FindingStandard struct {
	Purl          string `json:"purl"`
	PackageID     string `json:"package_id"`
	Justification string `json:"justification"`
}
type FindingContext struct {
	CategoryName string            `json:"category_name"`
	Members      []FindingMember   `json:"members"`
	Standards    []FindingStandard `json:"standards"`
}
type FindingReview struct {
	Revision    int            `json:"revision"`
	Fingerprint string         `json:"fingerprint"`
	Context     FindingContext `json:"context"`
	Status      string         `json:"status"`
	Reason      string         `json:"reason"`
	ActorID     string         `json:"actor_id"`
	ActorEmail  string         `json:"actor_email"`
	CreatedAt   time.Time      `json:"created_at"`
}
type Finding struct {
	CategoryID  string          `json:"category_id"`
	Ecosystem   string          `json:"ecosystem"`
	Context     FindingContext  `json:"context"`
	Kind        string          `json:"kind"`
	Current     bool            `json:"current"`
	Fingerprint string          `json:"fingerprint"`
	NeedsReview bool            `json:"needs_review"`
	History     []FindingReview `json:"history"`
}

type findingKey struct{ category, ecosystem string }

// A single transaction snapshot supplies inventory, classifications, standards and history.
func findingsTx(ctx context.Context, tx pgx.Tx, projectID string) ([]Finding, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, projectID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrProjectNotFound
	}
	groups := map[findingKey]*Finding{}
	rows, err := tx.Query(ctx, `SELECT c.id,c.name,l.ecosystem,l.purl,l.package_id,pl.is_direct,pl.role_source,
 pl.dependency_scope,pl.scope_evidence,COALESCE(e.revision_id::text,''),COALESCE(e.origin,''),COALESCE(e.release_id,'')
 FROM project_libraries pl JOIN libraries l ON l.id=pl.library_id
 JOIN library_categories lc ON lc.library_id=l.id JOIN categories c ON c.id=lc.category_id
 LEFT JOIN effective_library_classifications e ON e.library_id=l.id
 WHERE pl.project_id=$1 ORDER BY c.id,l.ecosystem,l.purl`, projectID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k findingKey
		var name string
		var m FindingMember
		if err = rows.Scan(&k.category, &name, &k.ecosystem, &m.Purl, &m.PackageID, &m.IsDirect, &m.RoleSource, &m.Scope, &m.ScopeEvidence, &m.ClassificationRevision, &m.ClassificationOrigin, &m.CatalogReleaseID); err != nil {
			rows.Close()
			return nil, err
		}
		if groups[k] == nil {
			groups[k] = &Finding{CategoryID: k.category, Ecosystem: k.ecosystem, Context: FindingContext{CategoryName: name, Members: make([]FindingMember, 0), Standards: make([]FindingStandard, 0)}, History: make([]FindingReview, 0)}
		}
		groups[k].Context.Members = append(groups[k].Context.Members, m)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT sm.category_id,l.ecosystem,l.purl,l.package_id,sm.justification
 FROM strategic_marks sm JOIN libraries l ON l.id=sm.library_id
 WHERE sm.active AND NOT sm.requires_review ORDER BY sm.category_id,l.ecosystem,l.purl`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k findingKey
		var standard FindingStandard
		if err = rows.Scan(&k.category, &k.ecosystem, &standard.Purl, &standard.PackageID, &standard.Justification); err != nil {
			rows.Close()
			return nil, err
		}
		if g := groups[k]; g != nil {
			g.Context.Standards = append(g.Context.Standards, standard)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for k, g := range groups {
		packages := map[string]bool{}
		standards := map[string]bool{}
		for _, s := range g.Context.Standards {
			standards[s.PackageID] = true
		}
		alternative := false
		for _, m := range g.Context.Members {
			if m.IsDirect != nil && *m.IsDirect && m.RoleSource == "graph" {
				packages[m.PackageID] = true
				if len(standards) > 0 && !standards[m.PackageID] {
					alternative = true
				}
			}
		}
		if len(packages) < 2 && !alternative {
			delete(groups, k)
			continue
		}
		g.Kind = "overlapping_packages"
		if alternative {
			g.Kind = "strategic_alternative"
		}
		g.Current = true
		raw, _ := json.Marshal(g.Context)
		digest := sha256.Sum256(raw)
		g.Fingerprint = hex.EncodeToString(digest[:])
	}
	rows, err = tx.Query(ctx, `SELECT category_id,ecosystem,revision,fingerprint,context,status,reason,actor_id,actor_email,created_at
 FROM finding_reviews WHERE project_id=$1 ORDER BY category_id,ecosystem,revision DESC`, projectID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k findingKey
		var review FindingReview
		var raw []byte
		if err = rows.Scan(&k.category, &k.ecosystem, &review.Revision, &review.Fingerprint, &raw, &review.Status, &review.Reason, &review.ActorID, &review.ActorEmail, &review.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if err = json.Unmarshal(raw, &review.Context); err != nil {
			rows.Close()
			return nil, err
		}
		if groups[k] == nil {
			groups[k] = &Finding{CategoryID: k.category, Ecosystem: k.ecosystem, Context: review.Context, History: make([]FindingReview, 0)}
		}
		groups[k].History = append(groups[k].History, review)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := make([]Finding, 0, len(groups))
	for _, g := range groups {
		g.NeedsReview = g.Current && len(g.History) > 0 && g.History[0].Fingerprint != g.Fingerprint
		result = append(result, *g)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Current != result[j].Current {
			return result[i].Current
		}
		if result[i].Context.CategoryName != result[j].Context.CategoryName {
			return result[i].Context.CategoryName < result[j].Context.CategoryName
		}
		if result[i].CategoryID != result[j].CategoryID {
			return result[i].CategoryID < result[j].CategoryID
		}
		return result[i].Ecosystem < result[j].Ecosystem
	})
	return result, nil
}

func (s *Store) ProjectFindings(ctx context.Context, projectID string) ([]Finding, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	result, err := findingsTx(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit(ctx)
}

type FindingReviewInput struct {
	CategoryID       string `json:"category_id"`
	Ecosystem        string `json:"ecosystem"`
	Fingerprint      string `json:"fingerprint"`
	ExpectedRevision int    `json:"expected_revision"`
	Status           string `json:"status"`
	Reason           string `json:"reason"`
}

func (s *Store) ReviewFinding(ctx context.Context, projectID, actorID string, in FindingReviewInput) error {
	in.Reason = strings.TrimSpace(in.Reason)
	valid := in.Status == "investigating" || in.Status == "both_needed" || in.Status == "migration_candidate" || in.Status == "migration_rejected"
	if !valid || in.Reason == "" || utf8.RuneCountInString(in.Reason) > 4000 || in.ExpectedRevision < 0 || len(in.Fingerprint) != 64 {
		return ErrReviewInput
	}
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Same lock order as imports: projection, then project. This also serializes decisions.
	var id string
	if err = tx.QueryRow(ctx, `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, projectID).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
		return ErrProjectNotFound
	} else if err != nil {
		return err
	}
	var email string
	if err = tx.QueryRow(ctx, `SELECT email FROM users WHERE id=$1 AND role='architect' FOR SHARE`, actorID).Scan(&email); errors.Is(err, pgx.ErrNoRows) {
		return ErrReviewActor
	} else if err != nil {
		return err
	}
	findings, err := findingsTx(ctx, tx, projectID)
	if err != nil {
		return err
	}
	for _, f := range findings {
		if f.CategoryID != in.CategoryID || f.Ecosystem != in.Ecosystem {
			continue
		}
		revision := 0
		if len(f.History) > 0 {
			revision = f.History[0].Revision
		}
		if !f.Current || f.Fingerprint != in.Fingerprint || revision != in.ExpectedRevision {
			return ErrReviewConflict
		}
		raw, _ := json.Marshal(f.Context)
		_, err = tx.Exec(ctx, `INSERT INTO finding_reviews(project_id,category_id,ecosystem,revision,fingerprint,context,status,reason,actor_id,actor_email)
  VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, projectID, in.CategoryID, in.Ecosystem, revision+1, f.Fingerprint, raw, in.Status, in.Reason, actorID, email)
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	return ErrReviewConflict
}
