package catalogsync

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
)

func TestDownloadIntegrityAndPrivacy(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	b, err := protocol.Build(protocol.Manifest{ReleaseID: "one", ReleaseSeq: 1, KeyID: "key", CreatedAt: time.Now()}, []protocol.Category{}, []protocol.Classification{}, private)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"valid", "corrupt", "rollback pointer", "redirect", "denied", "oversize", "bad key"} {
		t.Run(mode, func(t *testing.T) {
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed with credential") }))
			defer target.Close()
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "GET" || r.URL.RawQuery != "" || r.ContentLength > 0 || r.Header.Get("Authorization") != "Bearer synthetic-secret" {
					t.Error("download leaked inventory or missed auth")
				}
				if mode == "redirect" {
					w.Header().Set("Location", target.URL)
					w.WriteHeader(302)
					return
				}
				if mode == "denied" {
					w.WriteHeader(401)
					w.Write([]byte("upstream-secret"))
					return
				}
				path := r.URL.Path
				switch path {
				case "/catalog/v1/channels/maven-reviewed/latest":
					seq := int64(1)
					if mode == "rollback pointer" {
						seq = 2
					}
					json.NewEncoder(w).Encode(protocol.Latest{ReleaseID: "one", ReleaseSeq: seq, ManifestSHA256: protocol.Digest(b.Envelope.Manifest)})
				case "/catalog/v1/releases/one/manifest":
					json.NewEncoder(w).Encode(b.Envelope)
				case "/catalog/v1/releases/one/files/taxonomy.json":
					if mode == "oversize" {
						w.Write([]byte(strings.Repeat("x", protocol.MaxFileBytes+1)))
						return
					}
					if mode == "corrupt" {
						w.Write([]byte("[invalid]"))
						return
					}
					w.Write(b.Files["taxonomy.json"])
				case "/catalog/v1/releases/one/files/classifications.json":
					w.Write(b.Files["classifications.json"])
				default:
					t.Error("unexpected catalog request", path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			keys := map[string]ed25519.PublicKey{"key": public}
			if mode == "bad key" {
				keys = map[string]ed25519.PublicKey{}
			}
			client, err := New(Config{URL: server.URL, Token: "synthetic-secret", Keys: keys, AllowHTTP: true})
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Download(context.Background())
			if mode == "valid" {
				if err != nil || calls != 4 {
					t.Fatal(err, calls)
				}
			} else if err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatal("unsafe or missing error", err)
			}
		})
	}
}
func TestCatalogConfigurationOptionalAndPrivate(t *testing.T) {
	for _, key := range []string{"PUBLIC_CATALOG_URL", "PUBLIC_CATALOG_SOURCE_ID", "PUBLIC_CATALOG_TOKEN_FILE", "PUBLIC_CATALOG_TRUSTED_KEYS_FILE", "PUBLIC_CATALOG_ALLOW_HTTP", "PUBLIC_CATALOG_CHECK_INTERVAL"} {
		t.Setenv(key, "")
	}
	if c, err := ConfigFromEnv(); err != nil || c.URL != "" {
		t.Fatal(err)
	}
	t.Setenv("PUBLIC_CATALOG_URL", "http://localhost:8082")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("partial/plain HTTP config accepted")
	}
	root := t.TempDir()
	public, _, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(public)
	publicFile := filepath.Join(root, "public.pem")
	os.WriteFile(publicFile, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0644)
	trustFile := filepath.Join(root, "trusted.json")
	raw, _ := json.Marshal(map[string]string{"key": publicFile})
	os.WriteFile(trustFile, raw, 0644)
	tokenFile := filepath.Join(root, "token")
	os.WriteFile(tokenFile, []byte("smc_"+strings.Repeat("A", 43)), 0600)
	t.Setenv("PUBLIC_CATALOG_SOURCE_ID", "central")
	t.Setenv("PUBLIC_CATALOG_TOKEN_FILE", tokenFile)
	t.Setenv("PUBLIC_CATALOG_TRUSTED_KEYS_FILE", trustFile)
	t.Setenv("PUBLIC_CATALOG_ALLOW_HTTP", "true")
	if c, err := ConfigFromEnv(); err != nil || len(c.Keys) != 1 {
		t.Fatal(err)
	}
	os.Chmod(tokenFile, 0644)
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("accepted exposed token file")
	}
	os.Chmod(tokenFile, 0600)
	t.Setenv("PUBLIC_CATALOG_CHECK_INTERVAL", "1s")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("accepted tiny interval")
	}
	t.Setenv("PUBLIC_CATALOG_CHECK_INTERVAL", "24h")
	if _, err := ConfigFromEnv(); err != nil {
		t.Fatal(err)
	}
}
