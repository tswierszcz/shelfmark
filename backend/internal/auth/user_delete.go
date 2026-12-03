package auth

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
)

var (
	ErrUserNotFound       = errors.New("user no longer exists")
	ErrUserDeleteConflict = errors.New("user changed or cannot be deleted")
	ErrDeleteSelf         = errors.New("cannot delete your own account")
	ErrLastAdmin          = errors.New("cannot delete the last administrator")
)

func (s *UsersStore) DeleteUser(ctx context.Context, id, expectedEmail, actorID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialize deletions so two administrators cannot delete each other using
	// sessions checked before either transaction committed.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('auth-user-delete'))`); err != nil {
		return err
	}
	var actorEmail string
	if err = tx.QueryRow(ctx, `SELECT email FROM users WHERE id=$1 AND role='admin' FOR UPDATE`, actorID).Scan(&actorEmail); errors.Is(err, pgx.ErrNoRows) {
		return ErrUserDeleteConflict
	} else if err != nil {
		return err
	}
	if id == actorID {
		return ErrDeleteSelf
	}
	var email string
	var role Role
	if err = tx.QueryRow(ctx, `SELECT email,role FROM users WHERE id=$1 FOR UPDATE`, id).Scan(&email, &role); errors.Is(err, pgx.ErrNoRows) {
		return ErrUserNotFound
	} else if err != nil {
		return err
	}
	if email != expectedEmail {
		return ErrUserDeleteConflict
	}
	if role == RoleAdmin {
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE role='admin'`).Scan(&count); err != nil {
			return err
		}
		if count <= 1 {
			return ErrLastAdmin
		}
	}
	// Preserve security history in the deletion audit before removing the
	// identity bindings. No password hashes, OAuth codes or tokens are copied.
	_, err = tx.Exec(ctx, `INSERT INTO user_deletions(user_id,email,role,actor_id,actor_email,google_history)
	SELECT $1,$2,$3,$4,$5,jsonb_build_object(
	'identities',COALESCE((SELECT jsonb_agg(to_jsonb(e)) FROM external_identities e WHERE e.user_id=$1),'[]'::jsonb),
	'reviews',COALESCE((SELECT jsonb_agg(to_jsonb(r)) FROM access_request_reviews r JOIN external_identities e ON e.id=r.identity_id WHERE e.user_id=$1),'[]'::jsonb),
	'links',COALESCE((SELECT jsonb_agg(to_jsonb(l)) FROM identity_link_events l WHERE l.user_id=$1),'[]'::jsonb))`, id, email, role, actorID, actorEmail)
	if err != nil {
		return err
	}
	for _, sql := range []string{
		`DELETE FROM oauth_login_flows WHERE link_user_id=$1`,
		`DELETE FROM identity_link_events WHERE user_id=$1`,
		`DELETE FROM access_request_reviews WHERE identity_id IN (SELECT id FROM external_identities WHERE user_id=$1)`,
		`DELETE FROM external_identities WHERE user_id=$1`,
		`DELETE FROM users WHERE id=$1`,
	} {
		if _, err = tx.Exec(ctx, sql, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func DeleteUserHandler(store *UsersStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			scheme := "http"
			if requestIsHTTPS(r) {
				scheme = "https"
			}
			if err != nil || u.Scheme != scheme || !strings.EqualFold(u.Host, r.Host) {
				writeUserError(w, r, 403, "Cross-origin user deletion is denied.", nil)
				return
			}
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			writeUserError(w, r, 415, "JSON content type required.", nil)
			return
		}
		id := r.PathValue("userID")
		if !identityIDPattern.MatchString(id) {
			writeUserError(w, r, 400, "Invalid user ID.", nil)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var body struct {
			Email string `json:"email"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Email == "" {
			writeUserError(w, r, 400, "Confirm the email of the user to delete.", nil)
			return
		}
		session, ok := SessionFromContext(r.Context())
		if !ok || session.Role != RoleAdmin || session.UserID == "" {
			w.WriteHeader(403)
			return
		}
		err = store.DeleteUser(r.Context(), id, body.Email, session.UserID)
		switch {
		case errors.Is(err, ErrDeleteSelf):
			writeUserError(w, r, 409, "You cannot delete your own account.", nil)
		case errors.Is(err, ErrLastAdmin):
			writeUserError(w, r, 409, "You cannot delete the last administrator.", nil)
		case errors.Is(err, ErrUserNotFound):
			writeUserError(w, r, 404, "This user no longer exists. Refresh the list.", nil)
		case errors.Is(err, ErrUserDeleteConflict):
			writeUserError(w, r, 409, "The account changed. Refresh the list and try again.", nil)
		case err != nil:
			writeUserError(w, r, 500, "Could not delete user.", err)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}
}
