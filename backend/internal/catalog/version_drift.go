package catalog

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/package-url/packageurl-go"
)

const maxDashboardVersionDrift = 5

type VersionDriftProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type VersionUsage struct {
	Version  string                `json:"version"`
	Projects []VersionDriftProject `json:"projects"`
}

// VersionDrift contains only explicit versions used directly with graph evidence.
// Qualifiers and subpaths identify variants, not different versions.
type VersionDrift struct {
	PackageID    string         `json:"package_id"`
	PackageKey   string         `json:"package_key"`
	Name         string         `json:"name"`
	Ecosystem    string         `json:"ecosystem"`
	ProjectCount int            `json:"project_count"`
	Versions     []VersionUsage `json:"versions"`
}

func dashboardVersionDrift(ctx context.Context, tx pgx.Tx) ([]VersionDrift, int, error) {
	rows, err := tx.Query(ctx, `WITH candidates AS (
 SELECT l.package_id FROM libraries l
 WHERE EXISTS (SELECT 1 FROM project_libraries pl WHERE pl.library_id=l.id AND pl.is_direct AND pl.role_source='graph')
 GROUP BY l.package_id HAVING count(*)>1
)
 SELECT p.id,p.package_key,l.name,l.ecosystem,l.purl,project.id,project.name
 FROM candidates candidate JOIN libraries l ON l.package_id=candidate.package_id
 JOIN packages p ON p.id=l.package_id
 JOIN project_libraries pl ON pl.library_id=l.id
 JOIN projects project ON project.id=pl.project_id
 WHERE pl.is_direct AND pl.role_source='graph'
 ORDER BY p.package_key,l.purl,project.name,project.id`)
	if err != nil {
		return nil, 0, fmt.Errorf("catalog: failed to list version drift: %w", err)
	}
	defer rows.Close()
	type aggregate struct {
		entry    VersionDrift
		versions map[string]map[string]string // version -> project ID -> name
		projects map[string]bool
	}
	packages := map[string]*aggregate{}
	for rows.Next() {
		var entry VersionDrift
		var purl string
		var project VersionDriftProject
		if err := rows.Scan(&entry.PackageID, &entry.PackageKey, &entry.Name, &entry.Ecosystem, &purl, &project.ID, &project.Name); err != nil {
			return nil, 0, fmt.Errorf("catalog: failed to scan version drift: %w", err)
		}
		parsed, err := packageurl.FromString(purl)
		if err != nil || parsed.Version == "" {
			continue
		}
		group := packages[entry.PackageID]
		if group == nil {
			group = &aggregate{entry: entry, versions: map[string]map[string]string{}, projects: map[string]bool{}}
			packages[entry.PackageID] = group
		}
		if group.versions[parsed.Version] == nil {
			group.versions[parsed.Version] = map[string]string{}
		}
		group.versions[parsed.Version][project.ID] = project.Name
		group.projects[project.ID] = true
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("catalog: failed to read version drift: %w", err)
	}
	result := make([]VersionDrift, 0)
	for _, group := range packages {
		if len(group.versions) < 2 {
			continue
		}
		entry := group.entry
		entry.ProjectCount = len(group.projects)
		entry.Versions = make([]VersionUsage, 0, len(group.versions))
		for version, projects := range group.versions {
			usage := VersionUsage{Version: version, Projects: make([]VersionDriftProject, 0, len(projects))}
			for id, name := range projects {
				usage.Projects = append(usage.Projects, VersionDriftProject{ID: id, Name: name})
			}
			slices.SortFunc(usage.Projects, func(a, b VersionDriftProject) int {
				if order := cmp.Compare(a.Name, b.Name); order != 0 {
					return order
				}
				return cmp.Compare(a.ID, b.ID)
			})
			entry.Versions = append(entry.Versions, usage)
		}
		slices.SortFunc(entry.Versions, func(a, b VersionUsage) int { return cmp.Compare(a.Version, b.Version) })
		result = append(result, entry)
	}
	slices.SortFunc(result, func(a, b VersionDrift) int {
		if order := cmp.Compare(len(b.Versions), len(a.Versions)); order != 0 {
			return order
		}
		return cmp.Compare(a.PackageKey, b.PackageKey)
	})
	total := len(result)
	if len(result) > maxDashboardVersionDrift {
		result = result[:maxDashboardVersionDrift]
	}
	return result, total, nil
}
