package auth

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// Reauthentication is deliberately restricted to a local admin session. A
// Google session cannot attach another identity or remove its own login method.
func (g *GoogleAuth) reauthenticateLocalAdmin(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	session, ok := SessionFromContext(r.Context())
	if !ok || session.Role != RoleAdmin || session.ExternalIdentityID != "" {
		writeUserError(w, r, 403, "Sign in with your administrator password first.", nil)
		return "", "", false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		scheme := "http"
		if requestIsHTTPS(r) {
			scheme = "https"
		}
		if err != nil || u.Scheme != scheme || !strings.EqualFold(u.Host, r.Host) {
			writeUserError(w, r, 403, "Cross-origin account changes are denied.", nil)
			return "", "", false
		}
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		writeUserError(w, r, 415, "JSON content type required.", nil)
		return "", "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var body struct {
		Password string `json:"password"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		writeUserError(w, r, 400, "Invalid request body.", nil)
		return "", "", false
	}
	id, hash, err := g.store.localAdmin(r.Context(), session.Email)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(body.Password)) != nil {
		writeUserError(w, r, 403, "Administrator password could not be verified.", nil)
		return "", "", false
	}
	return id, hash, true
}

func (g *GoogleAuth) LinkStatus(w http.ResponseWriter, r *http.Request) {
	session, _ := SessionFromContext(r.Context())
	id, _, err := g.store.localAdmin(r.Context(), session.Email)
	if err != nil {
		writeUserError(w, r, 403, "A local administrator account is required.", nil)
		return
	}
	email, err := g.store.linkedGoogle(r.Context(), id, g.issuer)
	if err != nil {
		writeUserError(w, r, 500, "Could not load Google connection.", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"enabled": g.enabled(), "email": email, "can_manage": session.ExternalIdentityID == ""})
}

func (g *GoogleAuth) LinkBegin(w http.ResponseWriter, r *http.Request) {
	if !g.enabled() {
		http.NotFound(w, r)
		return
	}
	id, hash, ok := g.reauthenticateLocalAdmin(w, r)
	if !ok {
		return
	}
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		w.WriteHeader(401)
		return
	}
	// Return the provider URL as JSON so fetch does not follow a cross-origin
	// redirect. The actual navigation is then a browser top-level navigation.
	location, err := g.authorizationURL(w, r, id, flowHash(cookie.Value+"|"+hash))
	if err != nil {
		writeUserError(w, r, 503, "Google login is unavailable. Try again.", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"url": location})
}

func (g *GoogleAuth) Unlink(w http.ResponseWriter, r *http.Request) {
	id, hash, ok := g.reauthenticateLocalAdmin(w, r)
	if !ok {
		return
	}
	if err := g.store.unlinkGoogle(r.Context(), id, hash); err != nil {
		writeUserError(w, r, 409, "Google connection changed. Refresh and try again.", nil)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
