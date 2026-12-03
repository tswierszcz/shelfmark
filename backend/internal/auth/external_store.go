package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrAccessConflict  = errors.New("access request changed or is unavailable")
	ErrFlowUnavailable = errors.New("login flow expired, consumed or unavailable")
)

type AccessRequest struct {
	SelfLinked  bool       `json:"self_linked"`
	Revision    int64      `json:"revision"`
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	Role        Role       `json:"role"`
	RequestedAt time.Time  `json:"requested_at"`
	ReviewedAt  *time.Time `json:"reviewed_at"`
	ReviewedBy  string     `json:"reviewed_by"`
	UserEmail   string     `json:"-"`
	UserID      string     `json:"-"`
}

const externalColumns = `e.access_version,e.id::text,e.email,e.status,COALESCE(u.role,''),e.requested_at,e.reviewed_at,COALESCE(e.reviewed_by,''),COALESCE(u.email,''),e.self_linked,COALESCE(u.id::text,'')`

func scanAccess(row pgx.Row) (AccessRequest, error) {
	var a AccessRequest
	err := row.Scan(&a.Revision, &a.ID, &a.Email, &a.Status, &a.Role, &a.RequestedAt, &a.ReviewedAt, &a.ReviewedBy, &a.UserEmail, &a.SelfLinked, &a.UserID)
	return a, err
}

// ObserveIdentity never links by email or reopens a denied/revoked request.
func (s *UsersStore) ObserveIdentity(ctx context.Context, issuer, subject, email string) (AccessRequest, error) {
	var id string
	err := s.pool.QueryRow(ctx, `INSERT INTO external_identities(issuer,subject,email) VALUES($1,$2,$3)
		ON CONFLICT(issuer,subject) DO UPDATE SET email=EXCLUDED.email,access_version=external_identities.access_version+CASE WHEN external_identities.email IS DISTINCT FROM EXCLUDED.email THEN 1 ELSE 0 END RETURNING id::text`, issuer, subject, email).Scan(&id)
	if err != nil {
		return AccessRequest{}, err
	}
	return s.ExternalIdentity(ctx, id)
}

func (s *UsersStore) ExternalIdentity(ctx context.Context, id string) (AccessRequest, error) {
	return scanAccess(s.pool.QueryRow(ctx, `SELECT `+externalColumns+` FROM external_identities e LEFT JOIN users u ON u.id=e.user_id WHERE e.id=$1`, id))
}

func (s *UsersStore) ListAccessRequests(ctx context.Context) ([]AccessRequest, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+externalColumns+` FROM external_identities e LEFT JOIN users u ON u.id=e.user_id ORDER BY e.requested_at DESC,e.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]AccessRequest, 0)
	for rows.Next() {
		a, err := scanAccess(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

func (s *UsersStore) ReviewAccess(ctx context.Context, id, expected, action string, role Role, actor string, revision int64) error {
	if action != "approved" && action != "denied" && action != "revoked" {
		return ErrAccessConflict
	}
	if action == "approved" && role != RoleViewer && role != RoleArchitect {
		return ErrAccessConflict
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var status, email string
	var selfLinked bool
	var currentRevision int64
	var userID *string
	err = tx.QueryRow(ctx, `SELECT status,email,user_id::text,access_version,self_linked FROM external_identities WHERE id=$1 FOR UPDATE`, id).Scan(&status, &email, &userID, &currentRevision, &selfLinked)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccessConflict
	}
	if err != nil {
		return err
	}
	if selfLinked {
		return ErrAccessConflict
	}
	if revision != currentRevision || status != expected || (action == "revoked" && status != "approved") || (action == "approved" && status == "approved") {
		return ErrAccessConflict
	}
	if action == "approved" {
		if userID == nil {
			var created string
			err = tx.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) SELECT $1,NULL,$2
				WHERE NOT EXISTS(SELECT 1 FROM users WHERE lower(email)=lower($1)) RETURNING id::text`, email, role).Scan(&created)
			var pgErr *pgconn.PgError
			if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation) {
				return ErrEmailTaken
			}
			if err != nil {
				return err
			}
			userID = &created
		} else {
			if _, err = tx.Exec(ctx, `UPDATE users SET role=$2 WHERE id=$1`, *userID, role); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE external_identities SET status=$2,user_id=$3,reviewed_at=now(),reviewed_by=$4,access_version=access_version+1 WHERE id=$1`, id, action, userID, actor); err != nil {
		return err
	}
	var auditRole any
	if action == "approved" {
		auditRole = role
	}
	if _, err = tx.Exec(ctx, `INSERT INTO access_request_reviews(identity_id,action,role,actor) VALUES($1,$2,$3,$4)`, id, action, auditRole, actor); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func flowHash(state string) string {
	h := sha256.Sum256([]byte(state))
	return hex.EncodeToString(h[:])
}

// Flow creation is serialized and bounded; callback consumption is atomic.
func (s *UsersStore) CreateLoginFlow(ctx context.Context, state, nonce, verifier string) error {
	return s.createOAuthFlow(ctx, state, nonce, verifier, "", "")
}

func (s *UsersStore) createOAuthFlow(ctx context.Context, state, nonce, verifier, userID, sessionHash string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('auth-login-flows'))`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM oauth_login_flows WHERE expires_at<=now()`); err != nil {
		return err
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM oauth_login_flows`).Scan(&count); err != nil {
		return err
	}
	if count >= 1000 {
		return ErrFlowUnavailable
	}
	if _, err = tx.Exec(ctx, `INSERT INTO oauth_login_flows(state_hash,nonce,verifier,expires_at,link_user_id,link_session_hash,link_version) VALUES($1,$2,$3,now()+interval '10 minutes',NULLIF($4,'')::uuid,NULLIF($5,''),(SELECT count(*) FROM identity_link_events WHERE user_id=NULLIF($4,'')::uuid))`, flowHash(state), nonce, verifier, userID, sessionHash); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type oauthFlow struct {
	Nonce, Verifier, UserID, SessionHash string
	LinkVersion                          int64
}

func (s *UsersStore) consumeOAuthFlow(ctx context.Context, state string) (oauthFlow, error) {
	var f oauthFlow
	var valid bool
	err := s.pool.QueryRow(ctx, `DELETE FROM oauth_login_flows WHERE state_hash=$1 RETURNING nonce,verifier,COALESCE(link_user_id::text,''),COALESCE(link_session_hash,''),link_version,expires_at>now()`, flowHash(state)).Scan(&f.Nonce, &f.Verifier, &f.UserID, &f.SessionHash, &f.LinkVersion, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return oauthFlow{}, ErrFlowUnavailable
	}
	if err == nil && !valid {
		return f, ErrFlowUnavailable
	}
	return f, err
}

func (s *UsersStore) ConsumeLoginFlow(ctx context.Context, state string) (nonce, verifier string, err error) {
	f, err := s.consumeOAuthFlow(ctx, state)
	if f.UserID != "" {
		return "", "", ErrFlowUnavailable
	}
	return f.Nonce, f.Verifier, err
}
