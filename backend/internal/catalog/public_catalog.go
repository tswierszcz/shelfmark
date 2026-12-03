package catalog

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
)

var (
	ErrCatalogRollback = errors.New("catalog sequence moved backward")
	ErrCatalogConflict = errors.New("catalog release/source conflict")
	ErrCatalogPreview  = errors.New("catalog preview is no longer current")
)

type PublicRelease struct {
	ID       string    `json:"id"`
	Seq      int64     `json:"seq"`
	StagedAt time.Time `json:"staged_at"`
}
type PublicCatalogStatus struct {
	ActiveID    *string         `json:"active_release_id"`
	HighestSeq  int64           `json:"highest_seen_seq"`
	LastChecked *time.Time      `json:"last_checked_at"`
	LastError   *string         `json:"last_error"`
	Releases    []PublicRelease `json:"releases"`
}

func (s *Store) CheckCatalogSource(ctx context.Context, source string) error {
	var existing string
	err := s.pool.QueryRow(ctx, `SELECT source_id FROM public_catalog_state`).Scan(&existing)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if existing != source {
		return ErrCatalogConflict
	}
	return nil
}
func (s *Store) PublicCatalogStatus(ctx context.Context) (PublicCatalogStatus, error) {
	result := PublicCatalogStatus{Releases: make([]PublicRelease, 0)}
	err := s.pool.QueryRow(ctx, `SELECT active_release_id,highest_seen_seq,last_checked_at,last_error FROM public_catalog_state`).Scan(&result.ActiveID, &result.HighestSeq, &result.LastChecked, &result.LastError)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	rows, err := s.pool.Query(ctx, `SELECT release_id,release_seq,staged_at FROM public_catalog_releases WHERE release_id IN (SELECT release_id FROM public_catalog_releases ORDER BY release_seq DESC LIMIT 50) OR release_id=(SELECT active_release_id FROM public_catalog_state) OR release_id=(SELECT from_release_id FROM public_catalog_activations ORDER BY created_at DESC,id DESC LIMIT 1) ORDER BY release_seq DESC`)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var r PublicRelease
		if err = rows.Scan(&r.ID, &r.Seq, &r.StagedAt); err != nil {
			return result, err
		}
		result.Releases = append(result.Releases, r)
	}
	return result, rows.Err()
}
func (s *Store) RecordCatalogError(ctx context.Context, source, code string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO public_catalog_state(singleton,source_id,last_checked_at,last_error) VALUES(true,$1,now(),$2) ON CONFLICT(singleton) DO UPDATE SET last_checked_at=now(),last_error=$2 WHERE public_catalog_state.source_id=$1`, source, code)
	return err
}
func (s *Store) StagePublicCatalog(ctx context.Context, source string, b protocol.Bundle, keys map[string]ed25519.PublicKey) error {
	meta, _, _, err := protocol.Verify(b, keys)
	if err != nil || !protocol.ValidID(source) {
		return protocol.ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO public_catalog_state(singleton,source_id) VALUES(true,$1) ON CONFLICT DO NOTHING`, source); err != nil {
		return err
	}
	var existing string
	var highest int64
	if err = tx.QueryRow(ctx, `SELECT source_id,highest_seen_seq FROM public_catalog_state FOR UPDATE`).Scan(&existing, &highest); err != nil {
		return err
	}
	if existing != source {
		return ErrCatalogConflict
	}
	if meta.ReleaseSeq < highest {
		return ErrCatalogRollback
	}
	var oldDigest, oldSignature, oldTaxonomy, oldClasses, oldKey, oldSource string
	err = tx.QueryRow(ctx, `SELECT encode(sha256(manifest),'hex'),encode(sha256(signature),'hex'),encode(sha256(taxonomy),'hex'),encode(sha256(classifications),'hex'),key_id,source_id FROM public_catalog_releases WHERE release_id=$1 OR release_seq=$2`, meta.ReleaseID, meta.ReleaseSeq).Scan(&oldDigest, &oldSignature, &oldTaxonomy, &oldClasses, &oldKey, &oldSource)
	if err == nil {
		if oldDigest != protocol.Digest(b.Envelope.Manifest) || oldSignature != protocol.Digest(b.Envelope.Signature) || oldTaxonomy != protocol.Digest(b.Files["taxonomy.json"]) || oldClasses != protocol.Digest(b.Files["classifications.json"]) || oldKey != b.Envelope.KeyID || oldSource != source {
			return ErrCatalogConflict
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	} else {
		if _, err = tx.Exec(ctx, `INSERT INTO public_catalog_releases(release_id,source_id,release_seq,key_id,manifest,signature,taxonomy,classifications) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, meta.ReleaseID, source, meta.ReleaseSeq, b.Envelope.KeyID, b.Envelope.Manifest, b.Envelope.Signature, b.Files["taxonomy.json"], b.Files["classifications.json"]); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE public_catalog_state SET highest_seen_seq=$1,last_checked_at=now(),last_error=NULL`, meta.ReleaseSeq); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func publicBundle(ctx context.Context, tx pgx.Tx, id string) (protocol.Bundle, error) {
	var b protocol.Bundle
	var tax, classes []byte
	err := tx.QueryRow(ctx, `SELECT key_id,manifest,signature,taxonomy,classifications FROM public_catalog_releases WHERE release_id=$1`, id).Scan(&b.Envelope.KeyID, &b.Envelope.Manifest, &b.Envelope.Signature, &tax, &classes)
	if err == nil {
		b.Files = map[string][]byte{"taxonomy.json": tax, "classifications.json": classes}
	}
	return b, err
}

type PublicCatalogChange struct {
	LibraryID string   `json:"library_id"`
	Purl      string   `json:"purl"`
	Before    []string `json:"before"`
	After     []string `json:"after"`
}
type PublicCatalogPreview struct {
	ReleaseID      string                `json:"release_id"`
	ActiveID       *string               `json:"active_release_id"`
	Rollback       bool                  `json:"rollback"`
	Digest         string                `json:"digest"`
	PublicPackages int                   `json:"public_packages"`
	Changed        int                   `json:"changed_libraries"`
	LocalPreserved int                   `json:"local_preserved"`
	Suspended      int                   `json:"standards_to_review"`
	Changes        []PublicCatalogChange `json:"changes"`
}

func previewPublicTx(ctx context.Context, tx pgx.Tx, id string, seq int64, manifestDigest string, classes []protocol.Classification) (PublicCatalogPreview, error) {
	result := PublicCatalogPreview{ReleaseID: id, PublicPackages: len(classes), Changes: make([]PublicCatalogChange, 0)}
	var targetSeq, activeSeq int64
	if err := tx.QueryRow(ctx, `SELECT s.active_release_id,COALESCE(a.release_seq,0),r.release_seq FROM public_catalog_state s LEFT JOIN public_catalog_releases a ON a.release_id=s.active_release_id JOIN public_catalog_releases r ON r.release_id=$1 FOR UPDATE OF s`, id).Scan(&result.ActiveID, &activeSeq, &targetSeq); err != nil {
		return result, err
	}
	if targetSeq != seq {
		return result, protocol.ErrInvalid
	}
	result.Rollback = targetSeq < activeSeq
	target := map[string][]string{}
	for _, r := range classes {
		if r.State == "reviewed" {
			target[r.PackageKey] = r.CategoryKeys
		}
	}
	rows, err := tx.Query(ctx, `SELECT l.id,l.purl,p.package_key,COALESCE(e.origin,''),COALESCE(e.revision_id::text,''),COALESCE(array_agg(c.taxonomy_key ORDER BY c.taxonomy_key) FILTER(WHERE c.id IS NOT NULL),'{}'::text[]) FROM libraries l JOIN packages p ON p.id=l.package_id LEFT JOIN effective_library_classifications e ON e.library_id=l.id LEFT JOIN library_categories lc ON lc.library_id=l.id LEFT JOIN categories c ON c.id=lc.category_id GROUP BY l.id,p.package_key,e.origin,e.revision_id ORDER BY l.id`)
	if err != nil {
		return result, err
	}
	type view struct {
		ID, Purl, Key, Origin, Revision string
		Before, After                   []string
	}
	views := make([]view, 0)
	for rows.Next() {
		var v view
		if err = rows.Scan(&v.ID, &v.Purl, &v.Key, &v.Origin, &v.Revision, &v.Before); err != nil {
			rows.Close()
			return result, err
		}
		// Compare sets in one canonical order, independent of database collation.
		slices.Sort(v.Before)
		v.After = append(make([]string, 0), target[v.Key]...)
		slices.Sort(v.After)
		if v.Origin == "local" || v.Origin == "legacy" {
			v.After = append(make([]string, 0), v.Before...)
			result.LocalPreserved++
		}
		if !slices.Equal(v.Before, v.After) {
			result.Changed++
			if len(result.Changes) < 100 {
				result.Changes = append(result.Changes, PublicCatalogChange{v.ID, v.Purl, v.Before, v.After})
			}
		}
		views = append(views, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	byID := map[string]view{}
	for _, v := range views {
		byID[v.ID] = v
	}
	rows, err = tx.Query(ctx, `SELECT sm.library_id,c.taxonomy_key,sm.requires_review FROM strategic_marks sm JOIN categories c ON c.id=sm.category_id WHERE sm.active ORDER BY sm.library_id,sm.category_id FOR UPDATE OF sm`)
	if err != nil {
		return result, err
	}
	type mark struct {
		LibraryID, Key string
		Review         bool
	}
	marks := make([]mark, 0)
	for rows.Next() {
		var m mark
		if err = rows.Scan(&m.LibraryID, &m.Key, &m.Review); err != nil {
			rows.Close()
			return result, err
		}
		marks = append(marks, m)
		v := byID[m.LibraryID]
		if !m.Review && slices.Contains(v.Before, m.Key) && !slices.Contains(v.After, m.Key) {
			result.Suspended++
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	raw, _ := json.Marshal(struct {
		ManifestDigest string
		Target         string
		Active         *string
		Views          []view
		Marks          []mark
	}{manifestDigest, id, result.ActiveID, views, marks})
	result.Digest = protocol.Digest(raw)
	return result, nil
}
func (s *Store) PreviewPublicCatalog(ctx context.Context, id string, keys map[string]ed25519.PublicKey) (PublicCatalogPreview, error) {
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return PublicCatalogPreview{}, err
	}
	defer tx.Rollback(ctx)
	b, err := publicBundle(ctx, tx, id)
	if err != nil {
		return PublicCatalogPreview{}, err
	}
	m, _, classes, err := protocol.Verify(b, keys)
	if err != nil || m.ReleaseID != id {
		return PublicCatalogPreview{}, protocol.ErrInvalid
	}
	result, err := previewPublicTx(ctx, tx, id, m.ReleaseSeq, protocol.Digest(b.Envelope.Manifest), classes)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}
func (s *Store) ActivatePublicCatalog(ctx context.Context, id, expectedActive, digest, actor, reason string, rollback bool, keys map[string]ed25519.PublicKey) error {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" || len(reason) > 2000 {
		return ErrClassificationInput
	}
	tx, err := s.classificationTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	b, err := publicBundle(ctx, tx, id)
	if err != nil {
		return err
	}
	m, cats, classes, err := protocol.Verify(b, keys)
	if err != nil || m.ReleaseID != id {
		return protocol.ErrInvalid
	}
	preview, err := previewPublicTx(ctx, tx, id, m.ReleaseSeq, protocol.Digest(b.Envelope.Manifest), classes)
	if err != nil {
		return err
	}
	active := ""
	if preview.ActiveID != nil {
		active = *preview.ActiveID
	}
	if active != expectedActive || digest != preview.Digest {
		return ErrCatalogPreview
	}
	if preview.Rollback != rollback {
		return ErrCatalogRollback
	}
	if active == id {
		return tx.Commit(ctx)
	}
	for _, c := range cats {
		if _, err = tx.Exec(ctx, `INSERT INTO categories(name,taxonomy_key) VALUES($1,$2) ON CONFLICT(taxonomy_key) DO UPDATE SET name=EXCLUDED.name`, c.Name, c.Key); err != nil {
			return err
		}
	}
	raw, _ := json.Marshal(classes)
	if _, err = tx.Exec(ctx, `INSERT INTO packages(package_key) SELECT package_key FROM jsonb_to_recordset($1) AS r(package_key text) ON CONFLICT DO NOTHING`, raw); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE classification_revisions SET active=false WHERE origin='public' AND active`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `WITH revisions AS (
 INSERT INTO classification_revisions(package_id,origin,state,author,reason,release_id)
 SELECT p.id,'public',r.state,r.reviewed_by,r.reason,$2 FROM jsonb_to_recordset($1) AS r(package_key text,state text,reviewed_by text,reason text) JOIN packages p ON p.package_key=r.package_key RETURNING id,package_id)
 INSERT INTO classification_revision_categories(revision_id,category_id,source)
 SELECT revisions.id,c.id,'public' FROM revisions JOIN packages p ON p.id=revisions.package_id JOIN jsonb_to_recordset($1) AS r(package_key text,category_keys jsonb) ON r.package_key=p.package_key CROSS JOIN LATERAL jsonb_array_elements_text(r.category_keys) AS k(key) JOIN categories c ON c.taxonomy_key=k.key`, raw, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `SELECT project_library_classification(id) FROM libraries ORDER BY id`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public_catalog_activations(from_release_id,to_release_id,actor,reason,rollback) VALUES($1,$2,$3,$4,$5)`, preview.ActiveID, id, actor, reason, rollback); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE public_catalog_state SET active_release_id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
