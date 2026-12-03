package catalogserver_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
	server "github.com/tswierszcz/shelfmark/backend/internal/catalogserver"
	organizationdb "github.com/tswierszcz/shelfmark/backend/internal/db"
)

func postgres(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("Docker unavailable")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	name := fmt.Sprintf("shelfmark-public-catalog-test-%d", time.Now().UnixNano())
	if out, err := exec.Command("docker", "run", "--rm", "-d", "--name", name, "-p", fmt.Sprintf("127.0.0.1:%d:5432", port), "-e", "POSTGRES_PASSWORD=postgres", "--tmpfs", "/var/lib/postgresql/data", "postgres:16-alpine").CombinedOutput(); err != nil {
		t.Fatalf("postgres: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", "-v", name).Run() })
	raw := fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/postgres?sslmode=disable", port)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for pool.Ping(ctx) != nil {
		if ctx.Err() != nil {
			t.Fatal("Postgres startup timeout")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := server.Migrate(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if err := server.Migrate(ctx, raw); err != nil {
		t.Fatal("migration not idempotent", err)
	}
	return pool, raw
}
func syntheticSeed() server.Seed {
	return server.Seed{Categories: []protocol.Category{{Key: "public:utility", Name: "utility"}}, Proposals: []server.Proposal{
		{PackageKey: "maven:example:a", CategoryKeys: []string{"public:utility"}, Evidence: []protocol.Evidence{{URL: "https://example.test/a", Summary: "Synthetic fixture"}}},
		{PackageKey: "maven:example:b", CategoryKeys: []string{}, Evidence: []protocol.Evidence{{URL: "https://example.test/b", Summary: "Intentional empty fixture"}}},
	}}
}
func TestCatalogPublicationAuthorizationAndIsolation(t *testing.T) {
	pool, raw := postgres(t)
	store := &server.Store{Pool: pool}
	ctx := context.Background()
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	seed := syntheticSeed()
	if err := store.ImportSeed(ctx, seed, "synthetic-author"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Publish(ctx, "drafts-excluded", "key-1", at, private); err != nil {
		t.Fatal(err)
	}
	bundle, err := store.Bundle(ctx, "drafts-excluded")
	if err != nil {
		t.Fatal(err)
	}
	_, _, records, err := protocol.Verify(bundle, map[string]ed25519.PublicKey{"key-1": public})
	if err != nil || len(records) != 0 {
		t.Fatal("drafts leaked", records, err)
	}
	if err := store.Review(ctx, "maven:example:a", 1, "synthetic-reviewer", "Fixture review", at, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Publish(ctx, "reviewed-1", "key-1", at, private); err != nil {
		t.Fatal(err)
	}
	first, err := store.Bundle(ctx, "reviewed-1")
	if err != nil {
		t.Fatal(err)
	}
	_, _, records, err = protocol.Verify(first, map[string]ed25519.PublicKey{"key-1": public})
	if err != nil || len(records) != 1 || records[0].PackageKey != "maven:example:a" {
		t.Fatal(records, err)
	}
	// An edited proposal neither changes a reviewed head nor permits stale review.
	seed.Proposals[0].CategoryKeys = []string{}
	if err := store.ImportSeed(ctx, seed, "synthetic-author"); err != nil {
		t.Fatal(err)
	}
	if err := store.Review(ctx, "maven:example:a", 1, "reviewer", "Stale review", at, false); err == nil {
		t.Fatal("stale generation approved")
	}
	proposals, err := store.Proposals(ctx)
	if err != nil || len(proposals) != 2 || proposals[0].Generation != 2 {
		t.Fatal(proposals, err)
	}
	if _, err := store.Publish(ctx, "proposals-pending", "key-1", at, private); err != nil {
		t.Fatal(err)
	}
	pending, _ := store.Bundle(ctx, "proposals-pending")
	_, _, records, err = protocol.Verify(pending, map[string]ed25519.PublicKey{"key-1": public})
	if err != nil || len(records) != 1 || len(records[0].CategoryKeys) != 1 {
		t.Fatal("proposal replaced reviewed head", records, err)
	}
	if err := store.Review(ctx, "maven:example:a", 0, "reviewer", "Withdraw invalid public knowledge", at, true); err != nil {
		t.Fatal(err)
	}
	// Competing publishers cannot overwrite an ID or issue the same sequence twice.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() { _, errs[i] = store.Publish(ctx, "withdrawn-1", "key-1", at, private) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatal(errs)
	}
	withdrawn, _ := store.Bundle(ctx, "withdrawn-1")
	meta, _, records, err := protocol.Verify(withdrawn, map[string]ed25519.PublicKey{"key-1": public})
	if err != nil || meta.ReleaseSeq != 4 || len(records) != 1 || records[0].State != "withdrawn" || len(records[0].CategoryKeys) != 0 {
		t.Fatal(meta, records, err)
	}
	unchanged, _ := store.Bundle(ctx, "reviewed-1")
	if !bytes.Equal(unchanged.Envelope.Manifest, first.Envelope.Manifest) {
		t.Fatal("old release changed")
	}
	if _, err := pool.Exec(ctx, `UPDATE catalog_published_releases SET manifest=manifest WHERE release_id='reviewed-1'`); err == nil {
		t.Fatal("published release mutable")
	}

	tokenA, _ := server.NewToken()
	idA, err := store.IssueToken(ctx, "installation-a", tokenA, []string{"catalog:read"}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	tokenB, _ := server.NewToken()
	_, err = store.IssueToken(ctx, "installation-b", tokenB, []string{"catalog:read"}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	noScope, _ := server.NewToken()
	if _, err = store.IssueToken(ctx, "limited", noScope, []string{}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	expired, _ := server.NewToken()
	expiredID, err := store.IssueToken(ctx, "expired", expired, []string{"catalog:read"}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE catalog_tokens SET expires_at=now()-interval '1 second' WHERE id=$1`, expiredID); err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(server.NewHandler(store))
	defer host.Close()
	get := func(path, token, etag string, want int) ([]byte, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", host.URL+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s status %d want %d", path, res.StatusCode, want)
		}
		if strings.Contains(string(body), tokenA) || strings.Contains(string(body), "installation-b") {
			t.Fatal("credential or account metadata leaked")
		}
		return body, res.Header.Get("ETag")
	}
	paths := []string{"/catalog/v1/channels/maven-reviewed/latest", "/catalog/v1/releases/reviewed-1/manifest", "/catalog/v1/releases/reviewed-1/files/taxonomy.json", "/catalog/v1/releases/reviewed-1/files/classifications.json"}
	for _, path := range paths {
		a, etag := get(path, tokenA, "", 200)
		b, _ := get(path, tokenB, "", 200)
		if !bytes.Equal(a, b) {
			t.Fatal("installation-specific package")
		}
		get(path, tokenA, "W/"+etag, 304)
		get(path, "", etag, 401)
		get(path, "invalid", etag, 401)
		get(path, expired, etag, 401)
		get(path, noScope, etag, 403)
	}

	// Reassemble the actual HTTP response bytes and verify against an out-of-band key.
	wireManifest, _ := get(paths[1], tokenB, "", 200)
	var envelope protocol.Envelope
	if err := json.Unmarshal(wireManifest, &envelope); err != nil {
		t.Fatal(err)
	}
	taxonomy, _ := get(paths[2], tokenB, "", 200)
	classes, _ := get(paths[3], tokenB, "", 200)
	if _, _, records, err := protocol.Verify(protocol.Bundle{Envelope: envelope, Files: map[string][]byte{"taxonomy.json": taxonomy, "classifications.json": classes}}, map[string]ed25519.PublicKey{"key-1": public}); err != nil || len(records) != 1 {
		t.Fatal("wire verification", records, err)
	}
	get(paths[0]+"?package=maven:private:secret", tokenA, "", 400)
	get("/catalog/v1/installations/installation-b", tokenA, "", 404)
	get("/api/projects", tokenA, "", 404)
	get("/catalog/v1/releases/reviewed-1/files/other.json", tokenA, "", 404)
	get("/catalog/v1/releases/unknown/manifest", tokenA, "", 404)
	if err = store.RevokeToken(ctx, tokenA); err != protocol.ErrInvalid {
		t.Fatal("invalid revocation identifier must not reach SQL", err)
	}
	if err = store.RevokeToken(ctx, idA); err != nil {
		t.Fatal(err)
	}
	get(paths[0], tokenA, "*", 401)
	get(paths[0], tokenB, "", 200)
	// Rotation permits coexistence; revoking an old token does not revoke the new one.
	rotated, _ := server.NewToken()
	_, err = store.IssueToken(ctx, "installation-a", rotated, []string{"catalog:read"}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	get(paths[0], rotated, "", 200)
	if err = store.SetInstallationEnabled(ctx, "installation-a", false); err != nil {
		t.Fatal(err)
	}
	get(paths[0], rotated, "", 401)
	var storedHash []byte
	if err = pool.QueryRow(ctx, `SELECT token_hash FROM catalog_tokens WHERE id=$1`, idA).Scan(&storedHash); err != nil || len(storedHash) != 32 || bytes.Equal(storedHash, []byte(tokenA)) {
		t.Fatal("token storage must contain a 32-byte digest only", err)
	}

	// An explicitly reviewed empty set is valid knowledge, distinct from unknown.
	if err = store.Review(ctx, "maven:example:b", 2, "reviewer", "Intentional empty fixture", at, false); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Publish(ctx, "explicit-empty", "key-1", at, private); err != nil {
		t.Fatal(err)
	}
	emptyBundle, _ := store.Bundle(ctx, "explicit-empty")
	_, _, emptyRecords, err := protocol.Verify(emptyBundle, map[string]ed25519.PublicKey{"key-1": public})
	if err != nil || len(emptyRecords) != 2 || emptyRecords[1].State != "reviewed" || emptyRecords[1].CategoryKeys == nil || len(emptyRecords[1].CategoryKeys) != 0 {
		t.Fatal("reviewed empty set lost", emptyRecords, err)
	}
	// Different IDs publish successfully with distinct, serialized sequences.
	for i := range 2 {
		wg.Go(func() { _, errs[i] = store.Publish(ctx, fmt.Sprintf("concurrent-%d", i), "key-1", at, private) })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatal("concurrent publication", errs)
	}
	latest, err := store.Latest(ctx)
	if err != nil || latest.ReleaseSeq != 7 {
		t.Fatal(latest, err)
	}

	// Both migration directions refuse the other application's database.
	if err = organizationdb.Migrate(raw); err == nil {
		t.Fatal("organization migrated catalog DB")
	}
	if _, err = pool.Exec(ctx, `CREATE DATABASE organization`); err != nil {
		t.Fatal(err)
	}
	orgURL, _ := url.Parse(raw)
	orgURL.Path = "/organization"
	if err = organizationdb.Migrate(orgURL.String()); err != nil {
		t.Fatal(err)
	}
	if err = server.Migrate(ctx, orgURL.String()); err == nil {
		t.Fatal("catalog migrated organization DB")
	}
	// Down/up removes only catalog data and preserves the separate migration ledger.
	down, err := os.ReadFile("migrations/0001_catalog_server.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile("migrations/0001_catalog_server.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(down)); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(up)); err != nil {
		t.Fatal(err)
	}
	result, err := store.Proposals(ctx)
	if err != nil || result == nil || len(result) != 0 {
		t.Fatal(result, err)
	}
	var tables []string
	if err = pool.QueryRow(ctx, `SELECT array_agg(table_name ORDER BY table_name) FROM information_schema.tables WHERE table_schema='public'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if slicesContain(tables, "projects") || slicesContain(tables, "users") || slicesContain(tables, "libraries") {
		t.Fatal("organization tables leaked into catalog DB", tables)
	}
}
func slicesContain(s []string, value string) bool {
	for _, v := range s {
		if v == value {
			return true
		}
	}
	return false
}

func TestConcurrentMigrationIdentity(t *testing.T) {
	pool, raw := postgres(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE DATABASE identity_race`); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	u.Path = "/identity_race"
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Go(func() { errs[0] = server.Migrate(ctx, u.String()) })
	wg.Go(func() { errs[1] = organizationdb.Migrate(u.String()) })
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatal("exactly one application must initialize a fresh database", errs)
	}
}

func TestNoOrganizationRoutes(t *testing.T) {
	// A nil store can never reach a body handler on a route that does not exist.
	recorder := httptest.NewRecorder()
	server.NewHandler(nil).ServeHTTP(recorder, httptest.NewRequest("POST", "/api/projects/upload", strings.NewReader(`{}`)))
	if recorder.Code != 404 {
		t.Fatal(recorder.Code)
	}
}

func TestIdentityGuardIncludesNondefaultSchemas(t *testing.T) {
	pool, raw := postgres(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE DATABASE namespaced`); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	u.Path = "/namespaced"
	other, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err = other.Exec(ctx, `CREATE SCHEMA alternate; CREATE TABLE alternate.catalog_server_schema_migrations(version integer)`); err != nil {
		t.Fatal(err)
	}
	if err = organizationdb.Migrate(u.String()); err == nil {
		t.Fatal("organization accepted catalog ledger outside public schema")
	}
	if _, err = other.Exec(ctx, `DROP TABLE alternate.catalog_server_schema_migrations; CREATE TABLE alternate.projects(id integer)`); err != nil {
		t.Fatal(err)
	}
	if err = server.Migrate(ctx, u.String()); err == nil {
		t.Fatal("catalog accepted organization tables outside public schema")
	}
}
