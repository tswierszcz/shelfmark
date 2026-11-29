package catalog

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/tswierszcz/shelfmark/backend/internal/auth"
)

func classificationError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidReference):
		writeCatalogError(w, r, http.StatusBadRequest, "library or category does not exist", nil)
	case errors.Is(err, ErrClassificationInput):
		writeCatalogError(w, r, http.StatusBadRequest, "scope and a nonblank reason are required", nil)
	default:
		writeCatalogError(w, r, http.StatusInternalServerError, "failed to update classification", err)
	}
}

func ClassificationHandler(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := store.Classification(r.Context(), r.PathValue("libraryID"))
		if err != nil {
			classificationError(w, r, classificationWriteError(err))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	}
}

type classificationRequest struct {
	Scope       string    `json:"scope"`
	CategoryIDs *[]string `json:"category_ids"`
	Reason      string    `json:"reason"`
}

func OverrideClassificationHandler(store *Store, restore bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := auth.SessionFromContext(r.Context())
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		var req classificationRequest
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			writeCatalogError(w, r, http.StatusBadRequest, "malformed classification", nil)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeCatalogError(w, r, http.StatusBadRequest, "malformed classification", nil)
			return
		}
		var err error
		if restore {
			err = store.RestoreClassification(r.Context(), r.PathValue("libraryID"), req.Scope, session.Email, req.Reason)
		} else {
			// Require [] explicitly: omission/null must never accidentally clear a decision.
			if req.CategoryIDs == nil {
				writeCatalogError(w, r, http.StatusBadRequest, "category_ids must be an array (use [] for an empty override)", nil)
				return
			}
			err = store.OverrideClassification(r.Context(), r.PathValue("libraryID"), req.Scope, *req.CategoryIDs, session.Email, req.Reason)
		}
		if err != nil {
			classificationError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
