package main

import (
	"bytes"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeyFilesArePrivateAndNeverOverwritten(t *testing.T) {
	root := t.TempDir()
	privatePath := filepath.Join(root, "signing.pem")
	publicPath := filepath.Join(root, "public.pem")
	var output bytes.Buffer
	if err := run([]string{"keygen", "-private-file", privatePath, "-public-file", publicPath}, &output); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "PRIVATE KEY") {
		t.Fatal("secret printed")
	}
	key, err := readPrivate(privatePath)
	if err != nil || len(key) != ed25519.PrivateKeySize {
		t.Fatal(err)
	}
	info, err := os.Stat(privatePath)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	before, _ := os.ReadFile(privatePath)
	if err := run([]string{"keygen", "-private-file", privatePath, "-public-file", publicPath}, &output); err == nil {
		t.Fatal("overwrote existing signing key")
	}
	after, _ := os.ReadFile(privatePath)
	if !bytes.Equal(before, after) {
		t.Fatal("existing key changed")
	}
	if err = os.Chmod(privatePath, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = readPrivate(privatePath); err == nil {
		t.Fatal("accepted world-readable signing key")
	}
}
func TestKeygenDoesNotLeavePrivateKeyWhenPublicOutputExists(t *testing.T) {
	root := t.TempDir()
	privatePath := filepath.Join(root, "signing.pem")
	publicPath := filepath.Join(root, "public.pem")
	if err := os.WriteFile(publicPath, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := keygen(privatePath, publicPath); err == nil {
		t.Fatal("replaced public key")
	}
	if _, err := os.Stat(privatePath); !os.IsNotExist(err) {
		t.Fatal("left an undelivered private key")
	}
	data, _ := os.ReadFile(publicPath)
	if string(data) != "existing" {
		t.Fatal("existing file changed")
	}
}
