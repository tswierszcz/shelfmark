package auth

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// The target is selected from the authenticated local account, never an email
// or ID supplied by the browser. The password hash also binds password changes.
func (s *UsersStore) localAdmin(ctx context.Context, email string) (id, passwordHash string, err error) {
	err = s.pool.QueryRow(ctx, `SELECT id::text,password_hash FROM users WHERE email=$1 AND role='admin' AND password_hash IS NOT NULL`, email).Scan(&id, &passwordHash)
	return
}

func (s *UsersStore) linkedGoogle(ctx context.Context, userID, issuer string) (string, error) {
	var email string
	err := s.pool.QueryRow(ctx, `SELECT email FROM external_identities WHERE user_id=$1 AND issuer=$2 AND self_linked AND status='approved'`, userID, issuer).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return email, err
}

func (s *UsersStore) linkGoogle(ctx context.Context, userID, issuer, subject, email, passwordHash string, version int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialize link/unlink for the local account and recheck its current role.
	var target string
	if err = tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id=$1 AND role='admin' AND password_hash=$2 FOR UPDATE`, userID, passwordHash).Scan(&target); err != nil {
		return ErrAccessConflict
	}
	var currentVersion int64
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM identity_link_events WHERE user_id=$1`, userID).Scan(&currentVersion); err != nil {
		return err
	}
	if currentVersion != version {
		return ErrAccessConflict
	}
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM external_identities WHERE user_id=$1 AND self_linked AND status='approved')`, userID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrAccessConflict
	}
	var identityID string
	// Claim an unbound pending identity or explicitly relink this account's own
	// detached identity. Never transfer an identity from another user.
	err = tx.QueryRow(ctx, `INSERT INTO external_identities(issuer,subject,email,status,user_id,self_linked,reviewed_at)
 VALUES($1,$2,$3,'approved',$4,true,now())
 ON CONFLICT(issuer,subject) DO UPDATE SET email=EXCLUDED.email,status='approved',user_id=EXCLUDED.user_id,self_linked=true,reviewed_at=now(),access_version=external_identities.access_version+1
 WHERE (external_identities.user_id IS NULL AND external_identities.status='pending') OR (external_identities.user_id=$4 AND external_identities.self_linked AND external_identities.status='revoked')
 RETURNING id::text`, issuer, subject, email, userID).Scan(&identityID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccessConflict
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO identity_link_events(identity_id,user_id,action) VALUES($1,$2,'linked')`, identityID, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *UsersStore) unlinkGoogle(ctx context.Context, userID, passwordHash string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id string
	if err = tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id=$1 AND role='admin' AND password_hash=$2 FOR UPDATE`, userID, passwordHash).Scan(&id); err != nil {
		return ErrAccessConflict
	}
	var identityID string
	err = tx.QueryRow(ctx, `UPDATE external_identities SET status='revoked',access_version=access_version+1,reviewed_at=now() WHERE user_id=$1 AND self_linked AND status='approved' RETURNING id::text`, userID).Scan(&identityID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccessConflict
	}
	if err != nil {
		return err
	}
	// An in-flight callback must not reattach an identity after detachment.
	if _, err = tx.Exec(ctx, `DELETE FROM oauth_login_flows WHERE link_user_id=$1`, userID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO identity_link_events(identity_id,user_id,action) VALUES($1,$2,'unlinked')`, identityID, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
