// Package catalogprotocol defines the signed, full-snapshot wire format shared
// by the catalog publisher and organization clients. It has no database/session
// or inventory dependencies.
package catalogprotocol

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	Channel          = "maven-reviewed"
	SchemaVersion    = 1
	MaxManifestBytes = 64 << 10
	MaxFileBytes     = 16 << 20
	MaxRecords       = 100000
)

var ErrInvalid = errors.New("invalid catalog snapshot")
var identifier = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var taxonomyKey = regexp.MustCompile(`^public:[a-z][a-z0-9-]{0,63}$`)

func ValidID(id string) bool           { return identifier.MatchString(id) && !strings.Contains(id, "..") }
func ValidTaxonomyKey(key string) bool { return taxonomyKey.MatchString(key) }
func ValidPackageKey(key string) bool {
	p := strings.Split(key, ":")
	return len(key) <= 512 && len(p) == 3 && p[0] == "maven" && p[1] != "" && p[2] != "" && !strings.ContainsAny(p[1]+p[2], "/\\") && !strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

type Category struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}
type Evidence struct {
	URL     string `json:"url"`
	Summary string `json:"summary"`
}
type Classification struct {
	PackageKey   string     `json:"package_key"`
	RevisionID   string     `json:"revision_id"`
	State        string     `json:"state"`
	CategoryKeys []string   `json:"category_keys"`
	Evidence     []Evidence `json:"evidence"`
	ReviewedBy   string     `json:"reviewed_by"`
	ReviewedAt   time.Time  `json:"reviewed_at"`
	Reason       string     `json:"reason"`
}
type File struct {
	Name   string `json:"name"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}
type Manifest struct {
	SchemaVersion   int       `json:"schema_version"`
	ReleaseID       string    `json:"release_id"`
	ReleaseSeq      int64     `json:"release_seq"`
	Channel         string    `json:"channel"`
	TaxonomyVersion string    `json:"taxonomy_version"`
	MinClientSchema int       `json:"min_client_schema"`
	CreatedAt       time.Time `json:"created_at"`
	KeyID           string    `json:"key_id"`
	Files           []File    `json:"files"`
}

// Envelope preserves the exact signed manifest bytes using JSON base64 fields.
// Trust comes from a preconfigured key, never from a key shipped with a release.
type Envelope struct {
	Manifest  []byte `json:"manifest"`
	Signature []byte `json:"signature"`
	KeyID     string `json:"key_id"`
}
type Bundle struct {
	Envelope Envelope
	Files    map[string][]byte
}
type Latest struct {
	ReleaseID      string `json:"release_id"`
	ReleaseSeq     int64  `json:"release_seq"`
	ManifestSHA256 string `json:"manifest_sha256"`
}

func Digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func ValidateData(categories []Category, classifications []Classification) error {
	if categories == nil || classifications == nil || len(categories) > 1000 || len(classifications) > MaxRecords {
		return ErrInvalid
	}
	keys := map[string]bool{}
	for _, c := range categories {
		if !ValidTaxonomyKey(c.Key) || strings.TrimSpace(c.Name) == "" || len(c.Name) > 200 || keys[c.Key] {
			return ErrInvalid
		}
		keys[c.Key] = true
	}
	packages := map[string]bool{}
	for _, c := range classifications {
		if !ValidPackageKey(c.PackageKey) || packages[c.PackageKey] || !ValidID(c.RevisionID) || strings.TrimSpace(c.ReviewedBy) == "" || len(c.ReviewedBy) > 200 || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 2000 || c.ReviewedAt.IsZero() || c.CategoryKeys == nil || c.Evidence == nil || len(c.CategoryKeys) > 100 || len(c.Evidence) > 20 {
			return ErrInvalid
		}
		packages[c.PackageKey] = true
		if c.State != "reviewed" && c.State != "withdrawn" {
			return ErrInvalid
		}
		if c.State == "withdrawn" && len(c.CategoryKeys) != 0 {
			return ErrInvalid
		}
		seen := map[string]bool{}
		for _, key := range c.CategoryKeys {
			if !keys[key] || seen[key] {
				return ErrInvalid
			}
			seen[key] = true
		}
		if c.State == "reviewed" && len(c.Evidence) == 0 {
			return ErrInvalid
		}
		for _, e := range c.Evidence {
			u, err := url.Parse(e.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || len(e.URL) > 2000 || strings.TrimSpace(e.Summary) == "" || len(e.Summary) > 2000 {
				return ErrInvalid
			}
		}
	}
	return nil
}

// Build is deterministic for identical metadata/data, regardless of input order.
func Build(meta Manifest, categories []Category, classifications []Classification, private ed25519.PrivateKey) (Bundle, error) {
	result := Bundle{}
	if len(private) != ed25519.PrivateKeySize || !ValidID(meta.ReleaseID) || !ValidID(meta.KeyID) || meta.ReleaseSeq < 1 || meta.CreatedAt.IsZero() {
		return result, ErrInvalid
	}
	if err := ValidateData(categories, classifications); err != nil {
		return result, err
	}
	cats := slices.Clone(categories)
	slices.SortFunc(cats, func(a, b Category) int { return strings.Compare(a.Key, b.Key) })
	classes := slices.Clone(classifications)
	for i := range classes {
		classes[i].CategoryKeys = append(make([]string, 0), classes[i].CategoryKeys...)
		slices.Sort(classes[i].CategoryKeys)
		classes[i].Evidence = append(make([]Evidence, 0), classes[i].Evidence...)
		slices.SortFunc(classes[i].Evidence, func(a, b Evidence) int {
			if n := strings.Compare(a.URL, b.URL); n != 0 {
				return n
			}
			return strings.Compare(a.Summary, b.Summary)
		})
		classes[i].ReviewedAt = classes[i].ReviewedAt.UTC()
	}
	slices.SortFunc(classes, func(a, b Classification) int { return strings.Compare(a.PackageKey, b.PackageKey) })
	result.Files = map[string][]byte{}
	meta.SchemaVersion = SchemaVersion
	meta.Channel = Channel
	meta.TaxonomyVersion = ""
	meta.MinClientSchema = SchemaVersion
	meta.CreatedAt = meta.CreatedAt.UTC()
	meta.Files = make([]File, 0, 2)
	for _, item := range []struct {
		name string
		data any
	}{{"taxonomy.json", cats}, {"classifications.json", classes}} {
		data, err := json.Marshal(item.data)
		if err != nil || len(data) > MaxFileBytes {
			return Bundle{}, ErrInvalid
		}
		result.Files[item.name] = data
		meta.Files = append(meta.Files, File{item.name, len(data), Digest(data)})
	}
	meta.TaxonomyVersion = "sha256:" + Digest(result.Files["taxonomy.json"])
	manifest, err := json.Marshal(meta)
	if err != nil || len(manifest) > MaxManifestBytes {
		return Bundle{}, ErrInvalid
	}
	result.Envelope = Envelope{manifest, ed25519.Sign(private, manifest), meta.KeyID}
	return result, nil
}

func DecodeStrict(data []byte, into any, limit int) error {
	if len(data) > limit {
		return ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return ErrInvalid
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return ErrInvalid
	}
	return nil
}

// Verify checks signature over original bytes, the complete file allowlist,
// hashes, size/record limits and references before returning decoded content.
func Verify(bundle Bundle, trusted map[string]ed25519.PublicKey) (Manifest, []Category, []Classification, error) {
	var meta Manifest
	fail := func() (Manifest, []Category, []Classification, error) { return Manifest{}, nil, nil, ErrInvalid }
	key := trusted[bundle.Envelope.KeyID]
	if len(key) != ed25519.PublicKeySize || len(bundle.Envelope.Manifest) > MaxManifestBytes || !ed25519.Verify(key, bundle.Envelope.Manifest, bundle.Envelope.Signature) {
		return fail()
	}
	if DecodeStrict(bundle.Envelope.Manifest, &meta, MaxManifestBytes) != nil || meta.SchemaVersion != SchemaVersion || meta.MinClientSchema != SchemaVersion || meta.Channel != Channel || !ValidID(meta.ReleaseID) || !ValidID(meta.KeyID) || meta.KeyID != bundle.Envelope.KeyID || meta.ReleaseSeq < 1 || meta.CreatedAt.IsZero() || len(meta.Files) != 2 || len(bundle.Files) != 2 {
		return fail()
	}
	seen := map[string]bool{}
	for _, f := range meta.Files {
		if (f.Name != "taxonomy.json" && f.Name != "classifications.json") || seen[f.Name] || f.Size < 2 || f.Size > MaxFileBytes {
			return fail()
		}
		seen[f.Name] = true
		data, ok := bundle.Files[f.Name]
		if !ok || len(data) != f.Size || Digest(data) != f.SHA256 {
			return fail()
		}
	}
	if meta.TaxonomyVersion != "sha256:"+Digest(bundle.Files["taxonomy.json"]) {
		return fail()
	}
	var cats []Category
	var classes []Classification
	if DecodeStrict(bundle.Files["taxonomy.json"], &cats, MaxFileBytes) != nil || DecodeStrict(bundle.Files["classifications.json"], &classes, MaxFileBytes) != nil || ValidateData(cats, classes) != nil {
		return fail()
	}
	return meta, cats, classes, nil
}
