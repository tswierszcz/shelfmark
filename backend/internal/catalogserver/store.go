// Package catalogserver owns public knowledge and download credentials only.
// It never imports the organization's catalog, project, auth or DT packages.
package catalogserver

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
)

var (
	ErrUnauthorized = errors.New("catalog authentication required")
	ErrForbidden    = errors.New("catalog read scope required")
	ErrConflict     = errors.New("catalog release already exists")
)

type Store struct{ Pool *pgxpool.Pool }
type Proposal struct {
	PackageKey   string              `json:"package_key"`
	CategoryKeys []string            `json:"category_keys"`
	Evidence     []protocol.Evidence `json:"evidence"`
}
type Seed struct {
	Categories []protocol.Category `json:"categories"`
	Proposals  []Proposal          `json:"proposals"`
}

func transaction(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `SET LOCAL lock_timeout='5s'; SELECT pg_advisory_xact_lock(734002,20)`); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

// ImportSeed stores proposals only; it cannot publish or silently replace an
// already reviewed head. No organization DB export is accepted by this format.
func (s *Store) ImportSeed(ctx context.Context, seed Seed, actor string) error {
	if strings.TrimSpace(actor) == "" || len(actor) > 200 || seed.Proposals == nil {
		return protocol.ErrInvalid
	}
	validation := make([]protocol.Classification, 0, len(seed.Proposals))
	for _, p := range seed.Proposals {
		validation = append(validation, protocol.Classification{PackageKey: p.PackageKey, RevisionID: "proposal", State: "reviewed", CategoryKeys: p.CategoryKeys, Evidence: p.Evidence, ReviewedBy: actor, ReviewedAt: time.Unix(1, 0), Reason: "Proposal validation only"})
	}
	if err := protocol.ValidateData(seed.Categories, validation); err != nil {
		return err
	}
	tx, err := transaction(ctx, s.Pool)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, c := range seed.Categories {
		// A stable public key must never be silently repurposed by another seed.
		var name string
		if err = tx.QueryRow(ctx, `INSERT INTO catalog_taxonomy(taxonomy_key,name) VALUES($1,$2) ON CONFLICT(taxonomy_key) DO UPDATE SET taxonomy_key=EXCLUDED.taxonomy_key RETURNING name`, c.Key, c.Name).Scan(&name); err != nil {
			return err
		}
		if name != c.Name {
			return errors.New("taxonomy label differs; explicit taxonomy revision required")
		}
	}
	for _, p := range seed.Proposals {
		evidence, _ := json.Marshal(p.Evidence)
		if _, err = tx.Exec(ctx, `INSERT INTO catalog_proposals(package_key,category_keys,evidence,submitted_by) VALUES($1,$2,$3,$4)
   ON CONFLICT(package_key) DO UPDATE SET category_keys=EXCLUDED.category_keys,evidence=EXCLUDED.evidence,submitted_by=EXCLUDED.submitted_by,generation=catalog_proposals.generation+1`, p.PackageKey, p.CategoryKeys, evidence, actor); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Review requires the generation the operator inspected. A concurrently updated
// proposal cannot be approved using stale CLI output.
func (s *Store) Review(ctx context.Context, key string, generation int64, reviewer, reason string, at time.Time, withdraw bool) error {
	if !protocol.ValidPackageKey(key) || strings.TrimSpace(reviewer) == "" || len(reviewer) > 200 || strings.TrimSpace(reason) == "" || len(reason) > 2000 || at.IsZero() {
		return protocol.ErrInvalid
	}
	tx, err := transaction(ctx, s.Pool)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	categories := make([]string, 0)
	evidence := json.RawMessage(`[]`)
	state := "withdrawn"
	if !withdraw {
		var current int64
		if err = tx.QueryRow(ctx, `SELECT category_keys,evidence,generation FROM catalog_proposals WHERE package_key=$1`, key).Scan(&categories, &evidence, &current); err != nil {
			return err
		}
		if current != generation {
			return errors.New("proposal changed; inspect its current generation before review")
		}
		state = "reviewed"
	} else {
		var exists bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM catalog_heads WHERE package_key=$1)`, key).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
	}
	var id string
	if err = tx.QueryRow(ctx, `INSERT INTO catalog_reviews(package_key,state,category_keys,evidence,reviewer,reason,reviewed_at) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`, key, state, categories, evidence, reviewer, reason, at.UTC()).Scan(&id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO catalog_heads(package_key,revision_id) VALUES($1,$2) ON CONFLICT(package_key) DO UPDATE SET revision_id=EXCLUDED.revision_id`, key, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type ProposalView struct {
	Proposal
	Generation  int64  `json:"generation"`
	SubmittedBy string `json:"submitted_by"`
}

func (s *Store) Proposals(ctx context.Context) ([]ProposalView, error) {
	rows, err := s.Pool.Query(ctx, `SELECT package_key,category_keys,evidence,generation,submitted_by FROM catalog_proposals ORDER BY package_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ProposalView, 0)
	for rows.Next() {
		var p ProposalView
		if err = rows.Scan(&p.PackageKey, &p.CategoryKeys, &p.Evidence, &p.Generation, &p.SubmittedBy); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (s *Store) Publish(ctx context.Context, id, keyID string, created time.Time, private ed25519.PrivateKey) (protocol.Manifest, error) {
	tx, err := transaction(ctx, s.Pool)
	if err != nil {
		return protocol.Manifest{}, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM catalog_published_releases WHERE release_id=$1)`, id).Scan(&exists); err != nil {
		return protocol.Manifest{}, err
	}
	if exists {
		return protocol.Manifest{}, ErrConflict
	}
	var seq int64
	if err = tx.QueryRow(ctx, `SELECT COALESCE(max(release_seq),0)+1 FROM catalog_published_releases`).Scan(&seq); err != nil {
		return protocol.Manifest{}, err
	}
	rows, err := tx.Query(ctx, `SELECT taxonomy_key,name FROM catalog_taxonomy ORDER BY taxonomy_key`)
	if err != nil {
		return protocol.Manifest{}, err
	}
	cats, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (protocol.Category, error) {
		var c protocol.Category
		err := row.Scan(&c.Key, &c.Name)
		return c, err
	})
	if err != nil {
		return protocol.Manifest{}, err
	}
	if cats == nil {
		cats = make([]protocol.Category, 0)
	}
	rows, err = tx.Query(ctx, `SELECT r.package_key,r.id::text,r.state,r.category_keys,r.evidence,r.reviewer,r.reviewed_at,r.reason FROM catalog_heads h JOIN catalog_reviews r ON r.id=h.revision_id ORDER BY r.package_key`)
	if err != nil {
		return protocol.Manifest{}, err
	}
	classes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (protocol.Classification, error) {
		var c protocol.Classification
		err := row.Scan(&c.PackageKey, &c.RevisionID, &c.State, &c.CategoryKeys, &c.Evidence, &c.ReviewedBy, &c.ReviewedAt, &c.Reason)
		return c, err
	})
	if err != nil {
		return protocol.Manifest{}, err
	}
	if classes == nil {
		classes = make([]protocol.Classification, 0)
	}
	bundle, err := protocol.Build(protocol.Manifest{ReleaseID: id, ReleaseSeq: seq, CreatedAt: created, KeyID: keyID}, cats, classes, private)
	if err != nil {
		return protocol.Manifest{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO catalog_published_releases(release_id,release_seq,key_id,manifest,signature,taxonomy,classifications) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, seq, keyID, bundle.Envelope.Manifest, bundle.Envelope.Signature, bundle.Files["taxonomy.json"], bundle.Files["classifications.json"]); err != nil {
		return protocol.Manifest{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return protocol.Manifest{}, err
	}
	var manifest protocol.Manifest
	_ = json.Unmarshal(bundle.Envelope.Manifest, &manifest)
	return manifest, nil
}
func (s *Store) Latest(ctx context.Context) (protocol.Latest, error) {
	var p protocol.Latest
	var data []byte
	err := s.Pool.QueryRow(ctx, `SELECT release_id,release_seq,manifest FROM catalog_published_releases ORDER BY release_seq DESC LIMIT 1`).Scan(&p.ReleaseID, &p.ReleaseSeq, &data)
	p.ManifestSHA256 = protocol.Digest(data)
	return p, err
}
func (s *Store) Bundle(ctx context.Context, id string) (protocol.Bundle, error) {
	var b protocol.Bundle
	var taxonomy, classes []byte
	err := s.Pool.QueryRow(ctx, `SELECT key_id,manifest,signature,taxonomy,classifications FROM catalog_published_releases WHERE release_id=$1`, id).Scan(&b.Envelope.KeyID, &b.Envelope.Manifest, &b.Envelope.Signature, &taxonomy, &classes)
	if err == nil {
		b.Files = map[string][]byte{"taxonomy.json": taxonomy, "classifications.json": classes}
	}
	return b, err
}

func NewToken() (string, error) {
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	return "smc_" + base64.RawURLEncoding.EncodeToString(data[:]), nil
}
func validToken(token string) bool {
	if len(token) != 47 || !strings.HasPrefix(token, "smc_") {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(token[4:])
	return err == nil && len(b) == 32
}
func (s *Store) IssueToken(ctx context.Context, installation, token string, scopes []string, expires time.Time) (string, error) {
	if !protocol.ValidID(installation) || !validToken(token) || !expires.After(time.Now()) || scopes == nil {
		return "", protocol.ErrInvalid
	}
	for _, scope := range scopes {
		if scope != "catalog:read" {
			return "", protocol.ErrInvalid
		}
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO catalog_installations(id) VALUES($1) ON CONFLICT DO NOTHING`, installation); err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(token))
	var id string
	if err = tx.QueryRow(ctx, `INSERT INTO catalog_tokens(installation_id,token_hash,scopes,expires_at) VALUES($1,$2,$3,$4) RETURNING id`, installation, hash[:], scopes, expires).Scan(&id); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}
func (s *Store) Authenticate(ctx context.Context, token string) error {
	if !validToken(token) {
		return ErrUnauthorized
	}
	hash := sha256.Sum256([]byte(token))
	var read bool
	err := s.Pool.QueryRow(ctx, `SELECT 'catalog:read'=ANY(t.scopes) FROM catalog_tokens t JOIN catalog_installations i ON i.id=t.installation_id WHERE t.token_hash=$1 AND t.revoked_at IS NULL AND t.expires_at>clock_timestamp() AND i.enabled`, hash[:]).Scan(&read)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}
	if !read {
		return ErrForbidden
	}
	return nil
}
func (s *Store) RevokeToken(ctx context.Context, id string) error {
	var parsed pgtype.UUID
	if parsed.Scan(id) != nil {
		return protocol.ErrInvalid
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE catalog_tokens SET revoked_at=clock_timestamp() WHERE id=$1`, id)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}
func (s *Store) SetInstallationEnabled(ctx context.Context, id string, enabled bool) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE catalog_installations SET enabled=$2 WHERE id=$1`, id, enabled)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}
