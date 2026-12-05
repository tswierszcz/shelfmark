package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tswierszcz/shelfmark/backend/internal/auth"
	"github.com/tswierszcz/shelfmark/backend/internal/catalog"
	"github.com/tswierszcz/shelfmark/backend/internal/db"
	"github.com/tswierszcz/shelfmark/backend/internal/integrations"
	"golang.org/x/crypto/bcrypt"
)

var findingBrowserEnabled = flag.Bool("finding-review-browser", false, "Run the local finding review and navigation browser fixture")
var findingBrowserArtifacts = flag.String("finding-review-artifacts", "", "Directory for browser screenshots")

// Opt-in: real production mux/SPA/Postgres, existing public application BOMs and reviewed research assignments.
func TestFindingReviewBrowser(t *testing.T) {
	if !*findingBrowserEnabled && os.Getenv("FINDING_REVIEW_BROWSER") != "1" {
		t.Skip("set FINDING_REVIEW_BROWSER=1 after building web")
	}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	name := fmt.Sprintf("shelfmark-finding-browser-%d", time.Now().UnixNano())
	out, err := exec.Command("docker", "run", "--rm", "-d", "--name", name, "-e", "POSTGRES_PASSWORD=postgres", "-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql/data", "postgres:16-alpine").CombinedOutput()
	if err != nil {
		t.Fatalf("docker: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", "-v", name).Run() })
	out, err = exec.Command("docker", "port", name, "5432/tcp").Output()
	must(err)
	address := strings.TrimSpace(string(out))
	url := "postgres://postgres:postgres@" + address + "/postgres?sslmode=disable"
	var pool *pgxpool.Pool
	for attempt := 0; attempt < 100; attempt++ {
		pool, err = pgxpool.New(ctx, url)
		if err == nil {
			err = pool.Ping(ctx)
		}
		if err == nil {
			break
		}
		if pool != nil {
			pool.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	must(err)
	t.Cleanup(pool.Close)
	must(db.Migrate(url))
	t.Setenv("SESSION_SECRET", "finding-review-browser-local-only")
	users := auth.NewUsersStore(pool)
	password := "local-finding-review-password"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	must(err)
	must(users.Create(ctx, "architect@example.test", string(hash), auth.RoleArchitect))
	must(users.Create(ctx, "viewer@example.test", string(hash), auth.RoleViewer))
	must(users.Create(ctx, "administrator.with.a.long.name@example.test", string(hash), auth.RoleAdmin))
	repo, err := filepath.Abs("../../..")
	must(err)
	dataset := filepath.Join(repo, "tools/application-portfolio")
	raw, err := os.ReadFile(filepath.Join(dataset, "manifest.json"))
	must(err)
	var manifest struct {
		Projects []struct {
			Name string `json:"name"`
			SHA  string `json:"bom_sha256"`
		} `json:"projects"`
	}
	must(json.Unmarshal(raw, &manifest))
	store := catalog.NewStore(pool)
	ids := map[string]string{}
	for _, project := range manifest.Projects {
		raw, err = os.ReadFile(filepath.Join(dataset, "boms", project.Name+".json"))
		must(err)
		digest := sha256.Sum256(raw)
		if hex.EncodeToString(digest[:]) != project.SHA {
			t.Fatal("fixture hash mismatch", project.Name)
		}
		inventory, err := catalog.ParseProjectInventory(strings.NewReader(string(raw)))
		must(err)
		result, err := store.ImportManualProject(ctx, project.Name, "architect@example.test", inventory)
		must(err)
		ids[project.Name] = result.ProjectID
	}
	var memberships int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM project_libraries`).Scan(&memberships))
	if memberships != 260 {
		t.Fatalf("memberships %d", memberships)
	}
	raw, err = os.ReadFile(filepath.Join(dataset, "classifications.json"))
	must(err)
	var assignments struct {
		Categories map[string]string                         `json:"categories"`
		Packages   []struct{ Key, Category, Summary string } `json:"packages"`
	}
	must(json.Unmarshal(raw, &assignments))
	categories := map[string]string{}
	for key, label := range assignments.Categories {
		var id string
		must(pool.QueryRow(ctx, `INSERT INTO categories(name) VALUES($1) RETURNING id`, "Applications / "+label).Scan(&id))
		categories[key] = id
	}
	for _, assignment := range assignments.Packages {
		var id string
		err = pool.QueryRow(ctx, `SELECT id FROM libraries WHERE classification_package_key(purl)=$1 ORDER BY purl LIMIT 1`, "maven:"+assignment.Key).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		must(err)
		must(store.OverrideClassification(ctx, id, "package", []string{categories[assignment.Category]}, "research-fixture", assignment.Summary))
	}
	for project, id := range ids {
		findings, err := store.ProjectFindings(ctx, id)
		must(err)
		t.Logf("%s: %d project findings", project, len(findings))
	}
	var ehcache string
	must(pool.QueryRow(ctx, `SELECT id FROM libraries WHERE classification_package_key(purl)='maven:org.ehcache:ehcache' LIMIT 1`).Scan(&ehcache))
	must(store.MarkStrategic(ctx, ehcache, categories["local-cache"], "Counterfactual research standard; no organizational approval", "research-fixture"))
	static := filepath.Join(repo, "web/build/client")
	if _, err = os.Stat(filepath.Join(static, "index.html")); err != nil {
		t.Fatal("build SPA before running browser test", err)
	}
	server := httptest.NewServer(newMux(deps{Pool: pool, Users: users, Catalog: store, Queue: catalog.NewNoopEnqueuer(), StaticDir: static, DependencyTrack: &integrations.DependencyTrack{Store: store}, PublicCatalog: &integrations.PublicCatalog{Store: store}}))
	t.Cleanup(server.Close)
	artifacts := *findingBrowserArtifacts
	if artifacts == "" {
		artifacts = os.Getenv("FINDING_REVIEW_ARTIFACTS")
	}
	if artifacts == "" {
		artifacts = t.TempDir()
	}
	must(os.MkdirAll(artifacts, 0700))
	cmd := exec.Command("npx", "playwright", "test", "--config", "playwright.findings.config.ts")
	cmd.Dir = filepath.Join(repo, "web")
	cmd.Env = append(os.Environ(), "CI=1", "FINDING_REVIEW_URL="+server.URL, "FINDING_REVIEW_PASSWORD="+password, "FINDING_REVIEW_ARTIFACTS="+artifacts)
	if out, err = cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	}
	t.Log(string(out))
	var reviews int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM finding_reviews`).Scan(&reviews))
	if reviews != 2 {
		t.Fatalf("persisted browser reviews %d", reviews)
	}
}
