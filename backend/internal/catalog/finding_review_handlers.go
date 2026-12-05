package catalog

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"

	"github.com/tswierszcz/shelfmark/backend/internal/auth"
)

var reviewUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func findingError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrProjectNotFound):
		writeCatalogError(w, r, 404, "project not found", nil)
	case errors.Is(err, ErrReviewInput):
		writeCatalogError(w, r, 400, "choose a decision and provide a reason (up to 4000 characters)", nil)
	case errors.Is(err, ErrReviewConflict):
		writeCatalogError(w, r, 409, "The finding or decision changed. Refresh findings and review the current context before saving.", nil)
	case errors.Is(err, ErrReviewActor):
		writeCatalogError(w, r, 403, "only an architect can review findings", nil)
	default:
		writeCatalogError(w, r, 500, "failed to process finding review", err)
	}
}

func ProjectFindingsHandler(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !reviewUUID.MatchString(r.PathValue("projectID")) {
			writeCatalogError(w, r, 400, "invalid project ID", nil)
			return
		}
		result, err := store.ProjectFindings(r.Context(), r.PathValue("projectID"))
		if err != nil {
			findingError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	}
}

func ReviewFindingHandler(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := auth.SessionFromContext(r.Context())
		if !ok || session.Role != auth.RoleArchitect || session.UserID == "" {
			writeCatalogError(w, r, 403, "only an architect can review findings", nil)
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			writeCatalogError(w, r, 403, "cross-origin review denied", nil)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			scheme := "http"
			if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
				scheme = "https"
			}
			if err != nil || u.Host != r.Host || u.Scheme != scheme || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
				writeCatalogError(w, r, 403, "cross-origin review denied", nil)
				return
			}
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			writeCatalogError(w, r, 415, "JSON content type required", nil)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
		var in FindingReviewInput
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF || !reviewUUID.MatchString(r.PathValue("projectID")) || !reviewUUID.MatchString(in.CategoryID) {
			writeCatalogError(w, r, 400, "invalid finding review", nil)
			return
		}
		if err = store.ReviewFinding(r.Context(), r.PathValue("projectID"), session.UserID, in); err != nil {
			findingError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
