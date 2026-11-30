// catalogctl is the offline/operator control plane for the Catalog Server.
// Download clients have no access to these commands through HTTP.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
	"github.com/tswierszcz/shelfmark/backend/internal/catalogserver"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "catalogctl:", err)
		os.Exit(1)
	}
}
func writeNew(path string, data []byte, mode os.FileMode) error {
	if path == "" {
		return errors.New("an output file is required")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return errors.New("cannot create output file (it must not already exist)")
	}
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}
func keygen(privateFile, publicFile string) error {
	if privateFile == "" || publicFile == "" || privateFile == publicFile {
		return errors.New("distinct -private-file and -public-file are required")
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	priv, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return err
	}
	pub, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		return err
	}
	if err = writeNew(privateFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv}), 0600); err != nil {
		return err
	}
	if err = writeNew(publicFile, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}), 0644); err != nil {
		_ = os.Remove(privateFile)
		return err
	}
	return nil
}
func readPrivate(path string) (ed25519.PrivateKey, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open signing key")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("signing key must be a private regular file (mode 0600)")
	}
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 {
		return nil, errors.New("invalid signing key")
	}
	block, rest := pem.Decode(data)
	if block == nil || len(strings.TrimSpace(string(rest))) != 0 {
		return nil, errors.New("invalid signing key")
	}
	value, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("invalid signing key")
	}
	key, ok := value.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("Ed25519 signing key required")
	}
	return key, nil
}
func run(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" {
		fmt.Fprintln(out, "catalogctl keygen | import | proposals | review | withdraw | publish | issue-token | revoke-token | set-installation")
		return nil
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	file := flags.String("file", "", "seed JSON file")
	actor := flags.String("by", "", "operator identity")
	reason := flags.String("reason", "", "review/withdrawal reason")
	packageKey := flags.String("package", "", "canonical Maven package key")
	generation := flags.Int64("generation", 0, "proposal generation inspected by reviewer")
	releaseID := flags.String("release-id", "", "immutable release ID")
	keyID := flags.String("key-id", "", "signing key ID")
	keyFile := flags.String("key-file", "", "private PKCS8 Ed25519 PEM file")
	privateFile := flags.String("private-file", "", "new private PEM file")
	publicFile := flags.String("public-file", "", "new public PEM file")
	atRaw := flags.String("at", "", "explicit RFC3339 publication/review time")
	installation := flags.String("installation", "", "installation ID")
	tokenFile := flags.String("token-file", "", "new mode-0600 token delivery file")
	expiresRaw := flags.String("expires", "", "RFC3339 expiry")
	id := flags.String("id", "", "token or installation ID")
	enabled := flags.Bool("enabled", true, "installation enabled")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return errors.New("invalid command arguments; see docs/catalog-server.md")
	}
	if command == "keygen" {
		if err := keygen(*privateFile, *publicFile); err != nil {
			return err
		}
		fmt.Fprintln(out, "signing key files created")
		return nil
	}
	switch command {
	case "import", "proposals", "review", "withdraw", "publish", "issue-token", "revoke-token", "set-installation":
	default:
		return errors.New("unknown command")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := catalogserver.Open(ctx)
	if err != nil {
		return err
	}
	defer store.Pool.Close()
	at := func() (time.Time, error) {
		value, err := time.Parse(time.RFC3339, *atRaw)
		if err != nil {
			return time.Time{}, errors.New("-at must be an explicit RFC3339 timestamp")
		}
		return value.UTC(), nil
	}
	switch command {
	case "import":
		input, err := os.Open(*file)
		if err != nil {
			return errors.New("cannot open seed file")
		}
		defer input.Close()
		data, err := io.ReadAll(io.LimitReader(input, protocol.MaxFileBytes+1))
		if err != nil {
			return err
		}
		var seed catalogserver.Seed
		if err = protocol.DecodeStrict(data, &seed, protocol.MaxFileBytes); err != nil {
			return err
		}
		if err = store.ImportSeed(ctx, seed, *actor); err != nil {
			return err
		}
		fmt.Fprintln(out, "proposals imported; nothing published")
	case "proposals":
		proposals, err := store.Proposals(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(proposals)
	case "review", "withdraw":
		timestamp, err := at()
		if err != nil {
			return err
		}
		if err = store.Review(ctx, *packageKey, *generation, *actor, *reason, timestamp, command == "withdraw"); err != nil {
			return err
		}
		fmt.Fprintln(out, "review recorded; publish a new release to distribute it")
	case "publish":
		timestamp, err := at()
		if err != nil {
			return err
		}
		key, err := readPrivate(*keyFile)
		if err != nil {
			return err
		}
		manifest, err := store.Publish(ctx, *releaseID, *keyID, timestamp, key)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(manifest)
	case "issue-token":
		expires, err := time.Parse(time.RFC3339, *expiresRaw)
		if err != nil {
			return errors.New("-expires must be RFC3339")
		}
		token, err := catalogserver.NewToken()
		if err != nil {
			return err
		}
		if err = writeNew(*tokenFile, []byte(token+"\n"), 0600); err != nil {
			return err
		}
		tokenID, err := store.IssueToken(ctx, *installation, token, []string{"catalog:read"}, expires)
		if err != nil {
			_ = os.Remove(*tokenFile)
			return err
		}
		fmt.Fprintln(out, "token_id:", tokenID, "(secret delivered to file)")
	case "revoke-token":
		if err = store.RevokeToken(ctx, *id); err != nil {
			return err
		}
		fmt.Fprintln(out, "token revoked")
	case "set-installation":
		if err = store.SetInstallationEnabled(ctx, *id, *enabled); err != nil {
			return err
		}
		fmt.Fprintln(out, "installation state updated")
	}
	return nil
}
