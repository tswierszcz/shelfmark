package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// SessionCookieName is the name of the cookie that carries the signed session.
const SessionCookieName = "shelfmark_session"

// sessionTTL is how long an issued session remains valid.
const sessionTTL = 24 * time.Hour

// Session is the decoded, verified content of a session cookie.
type Session struct {
	UserID                  string
	Email                   string
	Role                    Role
	ExternalIdentityID      string
	ExternalIdentityVersion int64
}

var (
	// ErrNoSessionSecret indicates SESSION_SECRET is not configured. A missing
	// signing key is a deployment error, not a runtime fallback.
	ErrNoSessionSecret = errors.New("auth: SESSION_SECRET is not set")
	// ErrInvalidSession indicates the cookie is missing, malformed, has an
	// invalid signature, or is expired.
	ErrInvalidSession = errors.New("auth: invalid session")
	// ErrSessionExpired indicates the cookie signature was valid but the
	// session has expired.
	ErrSessionExpired = errors.New("auth: session expired")
	// ErrInvalidSignature indicates the cookie was well-formed but its HMAC
	// signature does not match: a forged cookie or one signed with a rotated
	// key. VerifySession returns it wrapped together with ErrInvalidSession,
	// so errors.Is(err, ErrInvalidSession) still holds.
	ErrInvalidSignature = errors.New("auth: invalid session signature")
)

// sessionSecret returns the configured signing key, or an error if it is unset.
func sessionSecret() ([]byte, error) {
	secret := os.Getenv("SESSION_SECRET")
	if secret == "" {
		return nil, ErrNoSessionSecret
	}
	return []byte(secret), nil
}

// signPayload computes the base64url-encoded HMAC-SHA256 signature of payload.
func signPayload(secret []byte, payload string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// UserHash returns a stable, non-reversible identifier for email suitable for
// logs: the first 12 hex chars of HMAC-SHA256(lowercased email, SESSION_SECRET).
// It returns "" when the secret is unset, so callers omit the attribute rather
// than hashing with an empty key.
func UserHash(email string) string {
	secret, err := sessionSecret()
	if err != nil {
		return ""
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strings.ToLower(email)))
	return hex.EncodeToString(mac.Sum(nil))[:12]
}

// requestIsHTTPS reports whether the request reached us over HTTPS, either
// directly (TLS terminated here) or via a TLS-terminating proxy that sets
// X-Forwarded-Proto: https.
func requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// IssueSession sets a signed, stateless session cookie encoding email, role,
// and expiry. The Secure attribute is set when the request arrived over HTTPS
// (directly or behind a TLS-terminating proxy).
// This legacy format is retained for store-free callers; the application rejects
// it with a UsersStore and LoginHandler issues UUID-bound local sessions instead.
func IssueSession(w http.ResponseWriter, r *http.Request, email string, role Role) error {
	return issueSession(w, r, email, role, "", 0, "")
}

func issueLocalSession(w http.ResponseWriter, r *http.Request, email string, role Role, userID string) error {
	if !identityIDPattern.MatchString(userID) {
		return ErrInvalidSession
	}
	return issueSession(w, r, email, role, "", 0, userID)
}

func issueExternalSession(w http.ResponseWriter, r *http.Request, email string, role Role, id string, revision int64) error {
	if !identityIDPattern.MatchString(id) || revision < 1 {
		return ErrInvalidSession
	}
	return issueSession(w, r, email, role, id, revision, "")
}

func issueSession(w http.ResponseWriter, r *http.Request, email string, role Role, externalID string, revision int64, userID string) error {
	if strings.Contains(email, "|") {
		return ErrInvalidSession
	}
	secret, err := sessionSecret()
	if err != nil {
		return err
	}

	expiry := time.Now().Add(sessionTTL).Unix()
	payload := fmt.Sprintf("%s|%s|%d", email, role, expiry)
	if externalID != "" {
		payload += "|" + externalID + "|" + strconv.FormatInt(revision, 10)
	} else if userID != "" {
		payload += "|" + userID
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString([]byte(payload))
	signature := signPayload(secret, payload)
	value := encodedPayload + "." + signature

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	return nil
}

// VerifySession reads the session cookie from the request, checks its HMAC
// signature and expiry, and returns the decoded session.
func VerifySession(r *http.Request) (Session, error) {
	secret, err := sessionSecret()
	if err != nil {
		return Session{}, err
	}

	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		return Session{}, ErrInvalidSession
	}

	parts := strings.SplitN(cookie.Value, ".", 2)
	if len(parts) != 2 {
		return Session{}, ErrInvalidSession
	}
	encodedPayload, signature := parts[0], parts[1]

	payloadBytes, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return Session{}, ErrInvalidSession
	}
	payload := string(payloadBytes)

	expectedSignature := signPayload(secret, payload)
	if !hmac.Equal([]byte(signature), []byte(expectedSignature)) {
		return Session{}, fmt.Errorf("%w: %w", ErrInvalidSession, ErrInvalidSignature)
	}

	fields := strings.Split(payload, "|")
	if len(fields) != 3 && len(fields) != 4 && len(fields) != 5 {
		return Session{}, ErrInvalidSession
	}
	email, roleStr, expiryStr := fields[0], fields[1], fields[2]
	externalID := ""
	userID := ""
	if len(fields) == 4 {
		userID = fields[3]
		if !identityIDPattern.MatchString(userID) {
			return Session{}, ErrInvalidSession
		}
	}
	var revision int64
	if len(fields) == 5 {
		externalID = fields[3]
		var err error
		revision, err = strconv.ParseInt(fields[4], 10, 64)
		if !identityIDPattern.MatchString(externalID) || err != nil || revision < 1 {
			return Session{}, ErrInvalidSession
		}
	}

	expiry, err := strconv.ParseInt(expiryStr, 10, 64)
	if err != nil {
		return Session{}, ErrInvalidSession
	}
	if time.Now().Unix() > expiry {
		return Session{}, ErrSessionExpired
	}

	return Session{UserID: userID, Email: email, Role: Role(roleStr), ExternalIdentityID: externalID, ExternalIdentityVersion: revision}, nil
}

// ClearSession overwrites the session cookie so the browser discards it. The
// deletion cookie carries the same attributes as the cookie it clears.
func ClearSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
