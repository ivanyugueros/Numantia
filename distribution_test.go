package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/bundle"
)

func TestSignedPolicy(t *testing.T) {
	dir := t.TempDir()
	path, key := filepath.Join(dir, "bundle.tar.gz"), filepath.Join(dir, "public.pem")
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&private.PublicKey)})
	if err := os.WriteFile(key, public, 0600); err != nil {
		t.Fatal(err)
	}
	signing := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)})
	source := "package keepitsafe.pullrequest\nallow := true\n"
	b := bundle.Bundle{Data: map[string]any{}, Manifest: bundle.Manifest{Revision: "3"}, Modules: []bundle.ModuleFile{{Path: "guard.rego", URL: "guard.rego", Raw: []byte(source), Parsed: ast.MustParseModule(source)}}}
	write := func() {
		var buf bytes.Buffer
		if err := bundle.NewWriter(&buf).Write(b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if _, err := signedPolicy(path, key); err == nil {
		t.Fatal("unsigned policy accepted")
	}
	if err := b.GenerateSignature(bundle.NewSigningConfig(string(signing), "RS256", ""), "keep-it-safe", false); err != nil {
		t.Fatal(err)
	}
	write()
	c, err := signedPolicy(path, key)
	if err != nil || c.Revision != 3 || c.ID != signedID {
		t.Fatal(c, err)
	}
	b.Modules[0].Raw = []byte("package keepitsafe.pullrequest\nallow := false\n")
	write()
	if _, err := signedPolicy(path, key); err == nil {
		t.Fatal("modified policy accepted")
	}
}
