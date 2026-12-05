package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tswierszcz/shelfmark/backend/internal/catalog"
	"github.com/tswierszcz/shelfmark/backend/internal/db"
	"github.com/tswierszcz/shelfmark/backend/internal/dependencytrack"
	"github.com/tswierszcz/shelfmark/backend/internal/integrations"
)

type autoWorkerClassifier struct{ calls atomic.Int32 }

func (c *autoWorkerClassifier) FindRepo(context.Context, string, string, string) (string, bool, error) {
	return "example/library", true, nil
}
func (c *autoWorkerClassifier) Topics(context.Context, string) ([]string, error) {
	return []string{"logging"}, nil
}
func (c *autoWorkerClassifier) Categorize(context.Context, string, []string, []string) ([]string, bool, error) {
	c.calls.Add(1)
	return []string{"logging"}, true, nil
}

func TestDTSyncStartsAutomaticClassification(t *testing.T) {
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("Docker required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := fmt.Sprintf("shelfmark-auto-test-%d", time.Now().UnixNano())
	out, err := exec.Command("docker", "run", "--rm", "-d", "--name", name, "-e", "POSTGRES_PASSWORD=postgres", "-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql/data", "postgres:16-alpine").CombinedOutput()
	if err != nil {
		t.Fatalf("docker: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", "-v", name).Run() })
	out, err = exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatal(err)
	}
	url := "postgres://postgres:postgres@" + strings.TrimSpace(string(out)) + "/postgres?sslmode=disable"
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for pool.Ping(ctx) != nil {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	uuid := "11111111-1111-4111-8111-111111111111"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "test-key" {
			http.Error(w, "forbidden", 403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/project/" + uuid:
			fmt.Fprintf(w, `{"uuid":%q,"name":"Automatic service","version":"1"}`, uuid)
		case "/api/v1/bom/cyclonedx/project/" + uuid:
			fmt.Fprint(w, `{"bomFormat":"CycloneDX","specVersion":"1.5","version":1,"metadata":{"component":{"type":"application","bom-ref":"root","name":"app","purl":"pkg:maven/example/app@1"}},"components":[{"type":"library","bom-ref":"lib","group":"example","name":"library","version":"1","purl":"pkg:maven/example/library@1"}],"dependencies":[{"ref":"root","dependsOn":["lib"]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	store := catalog.NewStore(pool)
	dt, err := integrations.NewDependencyTrack(ctx, store, dependencytrack.Config{APIURL: upstream.URL, APIKey: "test-key", InstanceID: "worker-test", AllowHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	classifier := &autoWorkerClassifier{}
	queue := catalog.NewAutomaticQueue(store, []catalog.RepoFinder{classifier}, classifier, classifier, 1)
	defer queue.Shutdown(context.Background())
	dt.ClassificationQueue = queue
	if _, err := store.SelectManagedProject(ctx, dt.SourceID, uuid, "Automatic service", "1", "architect"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); dt.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for iteration := 0; iteration < 2; iteration++ {
		runID, err := store.EnqueueProjectSync(ctx, dt.SourceID, uuid, "architect", nil)
		if err != nil {
			t.Fatal(err)
		}
		for {
			projects, err := store.ListManagedProjects(ctx, dt.SourceID)
			if err != nil {
				t.Fatal(err)
			}
			if len(projects) == 1 {
				runs, err := store.ProjectSyncRuns(ctx, projects[0].ProjectID)
				if err != nil {
					t.Fatal(err)
				}
				if len(runs) > 0 && runs[0].ID == runID && runs[0].Status == "succeeded" && projects[0].Classification.Categorized == 1 {
					break
				}
			}
			if ctx.Err() != nil {
				t.Fatal("sync/classification did not complete", ctx.Err())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if classifier.calls.Load() != 1 {
		t.Fatalf("classifier calls=%d, want 1 across two syncs", classifier.calls.Load())
	}
	rec := httptest.NewRecorder()
	dt.Status(rec, httptest.NewRequest("GET", "/api/integrations/dependency-track", nil))
	var status struct {
		Automatic bool                     `json:"automatic_classification"`
		Projects  []catalog.ManagedProject `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.Automatic || len(status.Projects) != 1 || status.Projects[0].Classification.Categorized != 1 {
		t.Fatalf("unexpected status: %s", rec.Body.String())
	}
}
