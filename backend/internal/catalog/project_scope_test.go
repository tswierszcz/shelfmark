package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func scopeInventory(t *testing.T, scopes ...string) ProjectInventory {
	t.Helper()
	components := make([]map[string]any, 0, len(scopes))
	for i, scope := range scopes {
		component := map[string]any{"type": "library", "name": "shared", "purl": "pkg:maven/example/shared@1"}
		if i%2 == 1 {
			component["purl"] = "pkg:maven/example/shared@%31" // Canonical identity must match.
		}
		if scope != "missing" {
			component["scope"] = scope
		}
		components = append(components, component)
	}
	raw, err := json.Marshal(map[string]any{"bomFormat": "CycloneDX", "specVersion": "1.5", "components": components})
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := ParseProjectInventory(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return inventory
}

func TestInventoryScopeEvidenceAndDigest(t *testing.T) {
	const purl = "pkg:maven/example/shared@1"
	digests := map[string]bool{}
	for _, tc := range []struct{ raw, value, evidence string }{
		{"required", "required", "explicit"}, {"optional", "optional", "explicit"}, {"excluded", "excluded", "explicit"},
		{"missing", "unknown", "missing"}, {"not-a-cdx-scope", "unknown", "unrecognized"},
	} {
		inventory := scopeInventory(t, tc.raw)
		if got := inventory.Scopes[purl]; got != (ComponentScope{Value: tc.value, Evidence: tc.evidence}) || len(inventory.Libraries) != 1 || inventory.Roles[purl] != "unknown" {
			t.Fatalf("scope must be retained independently of graph role: %s %+v", tc.raw, inventory)
		}
		if digests[inventory.Digest] {
			t.Fatal("scope/evidence change did not change digest")
		}
		digests[inventory.Digest] = true
	}
	for _, raw := range []string{"required", "optional", "excluded", "missing"} {
		one, duplicate := scopeInventory(t, raw), scopeInventory(t, raw, raw)
		if one.Digest != duplicate.Digest || len(duplicate.Libraries) != 1 || one.Scopes[purl] != duplicate.Scopes[purl] {
			t.Fatalf("identical duplicate changed semantic scope: %s", raw)
		}
	}
	var digest string
	for _, values := range [][]string{{"optional", "required", "optional"}, {"required", "optional", "optional"}, {"optional", "optional", "required"}} {
		inventory := scopeInventory(t, values...)
		if inventory.Scopes[purl] != (ComponentScope{Value: "unknown", Evidence: "ambiguous"}) || (digest != "" && digest != inventory.Digest) {
			t.Fatalf("ambiguity must be order-independent and sticky: %+v", inventory.Scopes)
		}
		digest = inventory.Digest
	}
	if scopeInventory(t, "optional", "missing").Scopes[purl].Evidence != "ambiguous" {
		t.Fatal("incomplete duplicates must not imply optional for every occurrence")
	}
	nested := `{"bomFormat":"CycloneDX","specVersion":"1.5","components":[{"type":"library","name":"parent","components":[{"type":"library","name":"child","purl":"pkg:maven/example/child@1","scope":"excluded"}]}]}`
	inventory, err := ParseProjectInventory(strings.NewReader(nested))
	if err != nil || inventory.Scopes["pkg:maven/example/child@1"].Value != "excluded" {
		t.Fatal("nested scope lost", inventory, err)
	}
}

func TestProjectScopeStoredPerMembershipAndReplacedAtomically(t *testing.T) {
	pool := startTestPostgres(t)
	store := NewStore(pool)
	ctx := context.Background()
	optional, err := store.ImportManualProject(ctx, "Optional project", "architect", scopeInventory(t, "optional"))
	if err != nil {
		t.Fatal(err)
	}
	required, err := store.ImportManualProject(ctx, "Required project", "architect", scopeInventory(t, "required"))
	if err != nil {
		t.Fatal(err)
	}
	assertScope := func(projectID, value, evidence string) string {
		t.Helper()
		rows, err := store.ProjectReport(ctx, projectID)
		if err != nil || len(rows) != 1 || rows[0].DependencyScope != value || rows[0].ScopeEvidence != evidence {
			t.Fatalf("scope not preserved per project: rows=%+v err=%v", rows, err)
		}
		return rows[0].LibraryID
	}
	if a, b := assertScope(optional.ProjectID, "optional", "explicit"), assertScope(required.ProjectID, "required", "explicit"); a != b {
		t.Fatal("same purl should share a library identity")
	}
	if _, err := store.ImportManualProject(ctx, "Optional project", "architect", scopeInventory(t, "missing")); err != nil {
		t.Fatal(err)
	}
	assertScope(optional.ProjectID, "unknown", "missing")
	assertScope(required.ProjectID, "required", "explicit")
	invalid := scopeInventory(t, "optional")
	invalid.Scopes[invalid.Libraries[0].Purl] = ComponentScope{Value: "optional", Evidence: "missing"}
	if _, err := store.ImportManualProject(ctx, "Required project", "architect", invalid); err == nil {
		t.Fatal("invalid evidence pair accepted")
	}
	assertScope(required.ProjectID, "required", "explicit")
	if _, err := store.ImportManualProject(ctx, "Optional project", "architect", scopeInventory(t, "excluded")); err != nil {
		t.Fatal(err)
	}
	assertScope(optional.ProjectID, "excluded", "explicit")
	req := httptest.NewRequest(http.MethodGet, "/api/projects/"+optional.ProjectID+"/report", nil)
	req.SetPathValue("projectID", optional.ProjectID)
	rec := httptest.NewRecorder()
	ProjectReportHandler(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	assertNoNullArrays(t, rec.Body.Bytes(), "github_repo", "classification_origin", "catalog_release_id", "is_direct")
	if !strings.Contains(rec.Body.String(), `"dependency_scope":"excluded"`) || !strings.Contains(rec.Body.String(), `"scope_evidence":"explicit"`) {
		t.Fatal("report contract omitted scope", rec.Body.String())
	}
}

func TestProjectScopeMigrationDownUpPreservesInventoryAndMarks(t *testing.T) {
	pool := startTestPostgres(t)
	store := NewStore(pool)
	ctx := context.Background()
	lib := createDriftLibrary(t, store, "pkg:maven/example/shared@1")
	category := newTestCategory(t, pool, "scope-category")
	attachTestCategory(t, store, category, lib)
	project := newTestProject(t, store, "Legacy project", []Library{lib}, nil)
	if err := store.MarkStrategic(ctx, lib.ID, category, "Keep", "architect"); err != nil {
		t.Fatal(err)
	}
	for _, direction := range []string{"down", "up"} {
		migration, err := os.ReadFile("../db/migrations/0012_project_dependency_scope." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.ProjectReport(ctx, project)
	if err != nil || len(rows) != 1 || rows[0].LibraryID != lib.ID || !rows[0].Strategic || rows[0].DependencyScope != "unknown" || rows[0].ScopeEvidence != "legacy" {
		t.Fatalf("historical state changed or scope guessed: %+v %v", rows, err)
	}
}
