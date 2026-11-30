package catalogprotocol

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"
)

func fixture() (Manifest, []Category, []Classification) {
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	return Manifest{ReleaseID: "release-1", ReleaseSeq: 1, CreatedAt: at, KeyID: "key-1"}, []Category{{"public:utility", "utility"}, {"public:logging", "logging"}}, []Classification{
		{PackageKey: "maven:example:b", RevisionID: "revision-b", State: "reviewed", CategoryKeys: []string{"public:utility", "public:logging"}, Evidence: []Evidence{{"https://example.test/b", "Synthetic evidence"}, {"https://example.test/a", "Synthetic evidence"}}, ReviewedBy: "synthetic-reviewer", ReviewedAt: at, Reason: "Synthetic review"},
		{PackageKey: "maven:example:a", RevisionID: "revision-a", State: "reviewed", CategoryKeys: []string{}, Evidence: []Evidence{{"https://example.test/a", "Intentional empty category set"}}, ReviewedBy: "synthetic-reviewer", ReviewedAt: at, Reason: "Explicit empty classification"},
	}
}
func TestDeterministicSignedSnapshot(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	meta, cats, classes := fixture()
	a, err := Build(meta, cats, classes, private)
	if err != nil {
		t.Fatal(err)
	}
	cats[0], cats[1] = cats[1], cats[0]
	classes[0], classes[1] = classes[1], classes[0]
	classes[1].CategoryKeys[0], classes[1].CategoryKeys[1] = classes[1].CategoryKeys[1], classes[1].CategoryKeys[0]
	classes[1].Evidence[0], classes[1].Evidence[1] = classes[1].Evidence[1], classes[1].Evidence[0]
	b, err := Build(meta, cats, classes, private)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Envelope.Manifest, b.Envelope.Manifest) || !bytes.Equal(a.Envelope.Signature, b.Envelope.Signature) || !bytes.Equal(a.Files["classifications.json"], b.Files["classifications.json"]) {
		t.Fatal("input order changed signed output")
	}
	manifest, _, decoded, err := Verify(a, map[string]ed25519.PublicKey{"key-1": public})
	if err != nil || manifest.ReleaseSeq != 1 || len(decoded) != 2 || decoded[0].CategoryKeys == nil {
		t.Fatal(manifest, decoded, err)
	}
	// A round trip of the envelope must preserve the exact signed bytes.
	raw, _ := json.Marshal(a.Envelope)
	var envelope Envelope
	if err = json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(envelope.Manifest, a.Envelope.Manifest) {
		t.Fatal("manifest bytes changed")
	}
}
func TestSnapshotRejectsTamperingAndUnsupportedData(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	meta, cats, classes := fixture()
	for _, name := range []string{"manifest", "file", "untrusted key", "signature", "path", "schema", "hash", "null array", "automated", "reference", "duplicate package", "withdrawn categories", "unknown field"} {
		t.Run(name, func(t *testing.T) {
			b, err := Build(meta, cats, classes, private)
			if err != nil {
				t.Fatal(err)
			}
			trusted := map[string]ed25519.PublicKey{"key-1": public}
			switch name {
			case "manifest":
				b.Envelope.Manifest = append(b.Envelope.Manifest, ' ')
			case "file":
				b.Files["taxonomy.json"] = append(b.Files["taxonomy.json"], ' ')
			case "untrusted key":
				delete(trusted, "key-1")
			case "signature":
				b.Envelope.Signature = []byte("bad")
			default:
				var m Manifest
				json.Unmarshal(b.Envelope.Manifest, &m)
				switch name {
				case "path":
					m.Files[0].Name = "../taxonomy.json"
				case "schema":
					m.SchemaVersion = 999
				case "hash":
					m.Files[0].SHA256 = "bad"
				case "unknown field":
					var fields map[string]any
					json.Unmarshal(b.Envelope.Manifest, &fields)
					fields["extra"] = "rejected"
					b.Envelope.Manifest, _ = json.Marshal(fields)
					b.Envelope.Signature = ed25519.Sign(private, b.Envelope.Manifest)
				default:
					var records []Classification
					json.Unmarshal(b.Files["classifications.json"], &records)
					switch name {
					case "null array":
						records[0].CategoryKeys = nil
					case "automated":
						records[0].State = "automated"
					case "reference":
						records[0].CategoryKeys = []string{"local:secret"}
					case "duplicate package":
						records = append(records, records[0])
					case "withdrawn categories":
						records[1].State = "withdrawn"
					}
					data, _ := json.Marshal(records)
					b.Files["classifications.json"] = data
					for i := range m.Files {
						if m.Files[i].Name == "classifications.json" {
							m.Files[i].Size = len(data)
							m.Files[i].SHA256 = Digest(data)
						}
					}
				}
				if name != "unknown field" {
					b.Envelope.Manifest, _ = json.Marshal(m)
					b.Envelope.Signature = ed25519.Sign(private, b.Envelope.Manifest)
				}
			}
			if _, _, _, err := Verify(b, trusted); err == nil {
				t.Fatal("accepted", name)
			}
		})
	}
}
func TestPublicationRequiresReviewAndValidKeys(t *testing.T) {
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	meta, cats, classes := fixture()
	classes[0].State = "automated"
	if _, err := Build(meta, cats, classes, private); err == nil {
		t.Fatal("published automated proposal")
	}
	classes[0].State = "withdrawn"
	classes[0].CategoryKeys = []string{}
	classes[0].Evidence = []Evidence{}
	if _, err := Build(meta, cats, classes, private); err != nil {
		t.Fatal("withdrawal rejected", err)
	}
	for _, key := range []string{"local:internal:library", "maven::a", "maven:a/b:c", "maven:a: b"} {
		if ValidPackageKey(key) {
			t.Fatal(key)
		}
	}
	for _, id := range []string{"../release", "a/b", "..", ""} {
		if ValidID(id) {
			t.Fatal(id)
		}
	}
	if _, err := Build(meta, cats, classes, nil); err == nil {
		t.Fatal("invalid key accepted")
	}
}
