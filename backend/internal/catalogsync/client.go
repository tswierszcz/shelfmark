// Package catalogsync downloads the whole public channel only. No package keys,
// project names, PURLs or inventory are sent to the catalog service.
package catalogsync

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
)

type Config struct {
	URL, Token, SourceID string
	Keys                 map[string]ed25519.PublicKey
	AllowHTTP            bool
	Interval             time.Duration
}
type Error struct{ Code string }

func (e *Error) Error() string { return "public catalog: " + e.Code }
func ErrorCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "catalog_unavailable"
}
func readFile(path string, limit int64, private bool) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open catalog credential/trust file")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || (private && info.Mode().Perm()&0077 != 0) {
		return nil, errors.New("catalog token file must be private; trust files must be regular")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("catalog configuration file exceeds limit")
	}
	return b, nil
}
func validURL(raw string, allow bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(allow && u.Scheme == "http")) {
		return nil, errors.New("invalid public catalog URL; HTTPS required")
	}
	return u, nil
}
func ConfigFromEnv() (Config, error) {
	c := Config{URL: os.Getenv("PUBLIC_CATALOG_URL"), SourceID: os.Getenv("PUBLIC_CATALOG_SOURCE_ID")}
	tokenFile := os.Getenv("PUBLIC_CATALOG_TOKEN_FILE")
	keyFile := os.Getenv("PUBLIC_CATALOG_TRUSTED_KEYS_FILE")
	rawHTTP := os.Getenv("PUBLIC_CATALOG_ALLOW_HTTP")
	interval := os.Getenv("PUBLIC_CATALOG_CHECK_INTERVAL")
	if c.URL == "" && c.SourceID == "" && tokenFile == "" && keyFile == "" && (rawHTTP == "" || rawHTTP == "false") && (interval == "" || interval == "0") {
		return c, nil
	}
	if rawHTTP != "" && rawHTTP != "true" && rawHTTP != "false" {
		return c, errors.New("PUBLIC_CATALOG_ALLOW_HTTP must be boolean")
	}
	c.AllowHTTP = rawHTTP == "true"
	if _, err := validURL(c.URL, c.AllowHTTP); err != nil {
		return c, err
	}
	if !protocol.ValidID(c.SourceID) || tokenFile == "" || keyFile == "" {
		return c, errors.New("public catalog requires a stable source ID, token file and trusted-key file")
	}
	token, err := readFile(tokenFile, 256, true)
	if err != nil {
		return c, err
	}
	c.Token = strings.TrimSpace(string(token))
	decodedToken, tokenErr := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(c.Token, "smc_"))
	if len(c.Token) != 47 || !strings.HasPrefix(c.Token, "smc_") || tokenErr != nil || len(decodedToken) != 32 {
		return c, errors.New("invalid catalog token file")
	}
	raw, err := readFile(keyFile, 64<<10, false)
	if err != nil {
		return c, err
	}
	var paths map[string]string
	if protocol.DecodeStrict(raw, &paths, 64<<10) != nil || len(paths) == 0 || len(paths) > 16 {
		return c, errors.New("trusted-key file must map key IDs to public PEM file paths")
	}
	c.Keys = map[string]ed25519.PublicKey{}
	for id, path := range paths {
		if !protocol.ValidID(id) {
			return c, errors.New("invalid trusted catalog key ID")
		}
		b, err := readFile(path, 4096, false)
		if err != nil {
			return c, err
		}
		block, rest := pem.Decode(b)
		if block == nil || strings.TrimSpace(string(rest)) != "" {
			return c, errors.New("invalid trusted public PEM")
		}
		value, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return c, errors.New("invalid trusted public key")
		}
		key, ok := value.(ed25519.PublicKey)
		if !ok {
			return c, errors.New("catalog public key must be Ed25519")
		}
		c.Keys[id] = key
	}
	if interval != "" && interval != "0" {
		v, err := time.ParseDuration(interval)
		if err != nil || v < 5*time.Minute || v > 30*24*time.Hour {
			return c, errors.New("PUBLIC_CATALOG_CHECK_INTERVAL must be 0 or between 5m and 720h")
		}
		c.Interval = v
	}
	return c, nil
}

type Client struct {
	base  *url.URL
	token string
	keys  map[string]ed25519.PublicKey
	http  *http.Client
}

func New(c Config) (*Client, error) {
	u, err := validURL(c.URL, c.AllowHTTP)
	if err != nil {
		return nil, err
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return &Client{u, c.Token, c.Keys, &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) get(ctx context.Context, path string, limit int) ([]byte, error) {
	u := *c.base
	u.Path += path
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, &Error{"catalog_unavailable"}
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, &Error{"catalog_unavailable"}
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		if res.StatusCode == 401 || res.StatusCode == 403 {
			return nil, &Error{"catalog_access_denied"}
		}
		return nil, &Error{"catalog_unavailable"}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil || len(b) > limit {
		return nil, &Error{"catalog_invalid_snapshot"}
	}
	return b, nil
}
func (c *Client) Download(ctx context.Context) (protocol.Bundle, error) {
	b, err := c.get(ctx, "/catalog/v1/channels/"+protocol.Channel+"/latest", 4096)
	if err != nil {
		return protocol.Bundle{}, err
	}
	var latest protocol.Latest
	if protocol.DecodeStrict(b, &latest, 4096) != nil || !protocol.ValidID(latest.ReleaseID) || latest.ReleaseSeq < 1 {
		return protocol.Bundle{}, &Error{"catalog_invalid_snapshot"}
	}
	path := "/catalog/v1/releases/" + latest.ReleaseID
	b, err = c.get(ctx, path+"/manifest", 2*protocol.MaxManifestBytes)
	if err != nil {
		return protocol.Bundle{}, err
	}
	var result protocol.Bundle
	if protocol.DecodeStrict(b, &result.Envelope, 2*protocol.MaxManifestBytes) != nil || protocol.Digest(result.Envelope.Manifest) != latest.ManifestSHA256 {
		return result, &Error{"catalog_invalid_snapshot"}
	}
	key := c.keys[result.Envelope.KeyID]
	if len(key) != ed25519.PublicKeySize || len(result.Envelope.Manifest) > protocol.MaxManifestBytes || !ed25519.Verify(key, result.Envelope.Manifest, result.Envelope.Signature) {
		return protocol.Bundle{}, &Error{"catalog_invalid_snapshot"}
	}
	// File paths are fixed locally; never follow names supplied by a manifest.
	result.Files = map[string][]byte{}
	for _, name := range []string{"taxonomy.json", "classifications.json"} {
		b, err = c.get(ctx, path+"/files/"+name, protocol.MaxFileBytes)
		if err != nil {
			return protocol.Bundle{}, err
		}
		result.Files[name] = b
	}
	meta, _, _, err := protocol.Verify(result, c.keys)
	if err != nil || meta.ReleaseID != latest.ReleaseID || meta.ReleaseSeq != latest.ReleaseSeq {
		return protocol.Bundle{}, &Error{"catalog_invalid_snapshot"}
	}
	return result, nil
}
