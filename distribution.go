package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/bundle"
	"go.yaml.in/yaml/v3"
)

// Accept one YAML document and apply the same JSON Schema and policy checks.
func policyJSON(data []byte) ([]byte, error) {
	d := yaml.NewDecoder(bytes.NewReader(data))
	var doc any
	if err := d.Decode(&doc); err != nil {
		return nil, err
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, errors.New("expected a single YAML document")
	}
	return json.Marshal(doc)
}

const signedID = "org-signed-opa"

// A signed bundle is operator-managed and mandatory for every repository.
// Deliberately support only a single self-contained Rego v1 source file.
func signedPolicy(path, keyPath string) (*Check, error) {
	if path == "" && keyPath == "" {
		return nil, nil
	}
	if path == "" || keyPath == "" {
		return nil, errors.New("set OPA_BUNDLE and OPA_PUBLIC_KEY together")
	}
	key, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg := bundle.NewVerificationConfig(map[string]*bundle.KeyConfig{
		"keep-it-safe": {Key: string(key), Algorithm: "RS256"},
	}, "keep-it-safe", "", nil)
	b, err := bundle.NewReader(io.LimitReader(f, 2<<20)).WithSizeLimitBytes(1 << 20).
		WithRegoVersion(ast.RegoV1).WithCapabilities(policyCapabilities()).
		WithBundleVerificationConfig(cfg).Read()
	if err != nil {
		return nil, fmt.Errorf("OPA bundle: %w", err)
	}
	if len(b.Modules) != 1 || len(b.Data) != 0 || len(b.WasmModules) != 0 || len(b.PlanModules) != 0 || len(b.Patch.Data) != 0 || len(b.Signatures.Signatures) != 1 {
		return nil, errors.New("expected one signed Rego module without data, Wasm, plan or patch")
	}
	revision, err := strconv.Atoi(b.Manifest.Revision)
	if err != nil || revision < 1 {
		return nil, errors.New("signed bundle requires a positive integer manifest revision")
	}
	c := Check{"v1", signedID, revision, "Signed OPA policy", "rego", true, string(b.Modules[0].Raw)}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	if _, err := parseCheck(raw); err != nil {
		return nil, err
	}
	return &c, nil
}
