package catalog

import (
	"strings"
	"testing"
)

func TestInventoryRolesAndValidation(t *testing.T) {
	full, err := ParseProjectInventory(strings.NewReader(fixtureProjectSBOMFullGraph))
	if err != nil || full.UnknownCount != 0 || len(full.Libraries) != 3 {
		t.Fatal(full, err)
	}
	if full.Roles["pkg:maven/com.fasterxml.jackson.core/jackson-core@2.15.0"] != "transitive" {
		t.Fatal(full.Roles)
	}
	unknown, err := ParseProjectInventory(strings.NewReader(fixtureProjectSBOMNoDependencies))
	if err != nil || unknown.UnknownCount != 2 {
		t.Fatal(unknown, err)
	}
	for _, raw := range []string{`null`, `{"bomFormat":"SPDX","specVersion":"1.5"}`, `{"bomFormat":"CycloneDX","specVersion":"99"}`, `{"bomFormat":"CycloneDX","specVersion":"1.5"} {}`} {
		if _, err := ParseProjectInventory(strings.NewReader(raw)); err == nil {
			t.Fatal("accepted invalid inventory", raw)
		}
	}
	// A duplicate purl with an unreachable occurrence is unknown over transitive.
	raw := strings.Replace(fixtureProjectSBOMFullGraph, `"bom-ref": "transitive-1",`, `"bom-ref": "unreachable",`, 1)
	inventory, err := ParseProjectInventory(strings.NewReader(raw))
	if err != nil || inventory.Roles["pkg:maven/com.fasterxml.jackson.core/jackson-core@2.15.0"] != "unknown" {
		t.Fatal(inventory, err)
	}
	// Missing dependency nodes cannot create inferred transitive certainty.
	raw = strings.Replace(fixtureProjectSBOMFullGraph, `"ref": "transitive-1",`, `"ref": "missing",`, 1)
	inventory, err = ParseProjectInventory(strings.NewReader(raw))
	if err != nil || inventory.Roles["pkg:maven/com.fasterxml.jackson.core/jackson-core@2.15.0"] != "unknown" {
		t.Fatal(inventory, err)
	}
}

func TestInventoryDuplicatePriorityAndCycles(t *testing.T) {
	const purl = "pkg:maven/com.example/shared@1"
	for _, tc := range []struct{ name, components, graph, want string }{
		{"direct wins unknown", `[{"type":"library","name":"a","bom-ref":"a","purl":"` + purl + `"},{"type":"library","name":"b","bom-ref":"orphan","purl":"` + purl + `"}]`, `[{"ref":"root","dependsOn":["a"]},{"ref":"a","dependsOn":[]}]`, "direct"},
		{"unknown wins transitive", `[{"type":"library","name":"a","bom-ref":"a","purl":"pkg:maven/com.example/direct@1"},{"type":"library","name":"b","bom-ref":"b","purl":"` + purl + `"},{"type":"library","name":"c","bom-ref":"orphan","purl":"` + purl + `"}]`, `[{"ref":"root","dependsOn":["a"]},{"ref":"a","dependsOn":["b"]},{"ref":"b","dependsOn":[]}]`, "unknown"},
		{"cycles terminate", `[{"type":"library","name":"a","bom-ref":"a","purl":"pkg:maven/com.example/direct@1"},{"type":"library","name":"b","bom-ref":"b","purl":"` + purl + `"}]`, `[{"ref":"root","dependsOn":["a"]},{"ref":"a","dependsOn":["b"]},{"ref":"b","dependsOn":["a"]}]`, "transitive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"bomFormat":"CycloneDX","specVersion":"1.5","metadata":{"component":{"type":"application","name":"app","bom-ref":"root"}},"components":` + tc.components + `,"dependencies":` + tc.graph + `}`
			result, err := ParseProjectInventory(strings.NewReader(raw))
			if err != nil || result.Roles[purl] != tc.want {
				t.Fatal(result.Roles, err)
			}
		})
	}
}
