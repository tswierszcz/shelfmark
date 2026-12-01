package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sort"

	cyclonedx "github.com/CycloneDX/cyclonedx-go"
	"github.com/package-url/packageurl-go"
)

// ProjectInventory is a completely parsed, bounded inventory. Only evidence from
// a rooted graph establishes direct/transitive roles; absence means unknown.
type ProjectInventory struct {
	Libraries      []NewLibrary
	Roles          map[string]string
	Scopes         map[string]ComponentScope
	Skipped        []SkippedRow
	ComponentCount int
	UnknownCount   int
	Digest         string
}

// ComponentScope retains only explicit source declarations. Unknown is not
// promoted to required by schema defaults or by another component's role.
type ComponentScope struct {
	Value    string
	Evidence string
}

func sourceComponentScope(scope cyclonedx.Scope) ComponentScope {
	switch scope {
	case cyclonedx.ScopeRequired, cyclonedx.ScopeOptional, cyclonedx.ScopeExcluded:
		return ComponentScope{Value: string(scope), Evidence: "explicit"}
	case "":
		return ComponentScope{Value: "unknown", Evidence: "missing"}
	default:
		return ComponentScope{Value: "unknown", Evidence: "unrecognized"}
	}
}

func ParseProjectInventory(r io.Reader) (ProjectInventory, error) {
	result := ProjectInventory{Libraries: make([]NewLibrary, 0), Roles: map[string]string{}, Scopes: map[string]ComponentScope{}, Skipped: make([]SkippedRow, 0)}
	// Reject trailing data and unsupported schemas before decoding typed components.
	raw, err := io.ReadAll(io.LimitReader(r, maxUploadBytes+1))
	if err != nil || len(raw) > maxUploadBytes {
		return result, errors.New("inventory exceeds size limit")
	}
	var header struct {
		Format string `json:"bomFormat"`
		Spec   string `json:"specVersion"`
	}
	if err = json.Unmarshal(raw, &header); err != nil {
		return result, errors.New("invalid CycloneDX JSON")
	}
	if header.Format != "CycloneDX" || (header.Spec != "1.4" && header.Spec != "1.5" && header.Spec != "1.6") {
		return result, errors.New("unsupported CycloneDX format or version")
	}
	var bom cyclonedx.BOM
	if err = json.Unmarshal(raw, &bom); err != nil {
		return result, errors.New("invalid CycloneDX inventory")
	}
	components := make([]cyclonedx.Component, 0)
	var flatten func(*[]cyclonedx.Component)
	flatten = func(cs *[]cyclonedx.Component) {
		if cs == nil {
			return
		}
		for _, c := range *cs {
			components = append(components, c)
			flatten(c.Components)
		}
	}
	flatten(bom.Components)
	result.ComponentCount = len(components)
	if result.ComponentCount > 50000 {
		return result, errors.New("too many inventory components")
	}
	graph := map[string][]string{}
	duplicates := map[string]bool{}
	if bom.Dependencies != nil {
		if len(*bom.Dependencies) > 100000 {
			return result, errors.New("too many graph nodes")
		}
		edgeCount := 0
		for _, d := range *bom.Dependencies {
			if d.Dependencies != nil {
				edgeCount += len(*d.Dependencies)
			}
		}
		if edgeCount > 200000 {
			return result, errors.New("too many graph edges")
		}
		for _, d := range *bom.Dependencies {
			if _, exists := graph[d.Ref]; exists {
				duplicates[d.Ref] = true
			}
			graph[d.Ref] = []string{}
			if d.Dependencies != nil {
				graph[d.Ref] = *d.Dependencies
			}
		}
	}
	root := ""
	if bom.Metadata != nil && bom.Metadata.Component != nil {
		root = bom.Metadata.Component.BOMRef
	}
	refs := map[string]int{}
	for _, c := range components {
		if c.BOMRef != "" {
			refs[c.BOMRef]++
		}
	}
	reached := map[string]bool{}
	direct := map[string]bool{}
	if edges, ok := graph[root]; ok && root != "" && !duplicates[root] {
		for _, ref := range edges {
			direct[ref] = true
		}
		pending := append([]string{}, edges...)
		for len(pending) > 0 {
			ref := pending[0]
			pending = pending[1:]
			if reached[ref] || ref == root {
				continue
			}
			reached[ref] = true
			if !duplicates[ref] {
				pending = append(pending, graph[ref]...)
			}
		}
	}
	// A missing/duplicate dependency node makes indirect evidence incomplete.
	complete := root != "" && !duplicates[root]
	for ref := range reached {
		if _, ok := graph[ref]; !ok || duplicates[ref] {
			complete = false
		}
	}
	byPurl := map[string]NewLibrary{}
	rank := map[string]int{"transitive": 0, "unknown": 1, "direct": 2}
	for i, c := range components {
		lib, err := ParsePurl(c.PackageURL)
		if err != nil {
			result.Skipped = append(result.Skipped, SkippedRow{Index: i, Reason: "missing, invalid or unsupported purl"})
			continue
		}
		parsed, _ := packageurl.FromString(lib.Purl)
		lib.Purl = parsed.ToString()
		scope := sourceComponentScope(c.Scope)
		if previous, exists := result.Scopes[lib.Purl]; exists && previous != scope {
			scope = ComponentScope{Value: "unknown", Evidence: "ambiguous"}
		}
		result.Scopes[lib.Purl] = scope
		role := "unknown"
		if c.BOMRef != "" && refs[c.BOMRef] == 1 && !duplicates[c.BOMRef] {
			if direct[c.BOMRef] {
				role = "direct"
			} else if reached[c.BOMRef] && complete {
				role = "transitive"
			}
		}
		previous, exists := result.Roles[lib.Purl]
		if !exists || rank[role] > rank[previous] {
			result.Roles[lib.Purl] = role
		}
		byPurl[lib.Purl] = lib
	}
	keys := make([]string, 0, len(byPurl))
	for p := range byPurl {
		keys = append(keys, p)
	}
	sort.Strings(keys)
	canonical := []any{"inventory-parser-v2-scope"}
	for _, p := range keys {
		result.Libraries = append(result.Libraries, byPurl[p])
		canonical = append(canonical, []string{p, result.Roles[p], result.Scopes[p].Value, result.Scopes[p].Evidence})
		if result.Roles[p] == "unknown" {
			result.UnknownCount++
		}
	}
	b, _ := json.Marshal(canonical)
	digest := sha256.Sum256(b)
	result.Digest = hex.EncodeToString(digest[:])
	return result, nil
}
