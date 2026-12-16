package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestSuggestionValidation(t *testing.T) {
	valid := `{"apiVersion":"v1","id":"test-rule","revision":1,"name":"Test","kind":"path","enabled":false,"rule":"^secret/"}`
	if _, err := parseSuggestion(valid); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"apiVersion":"v1","id":"org-rule","revision":1,"name":"Test","kind":"path","enabled":false,"rule":"^secret/"}`,
		`{"apiVersion":"v1","id":"test-rule","revision":1,"name":"Test","kind":"path","enabled":true,"rule":"^secret/"}`,
		`{"apiVersion":"v1","id":"test-rule","revision":1,"name":"Test","kind":"rego","enabled":false,"rule":"package x"}`,
		`{"apiVersion":"v1","id":"test-rule","revision":1,"name":"Test","kind":"path","enabled":false,"rule":"["}`,
		`{"apiVersion":"v1","id":"test-rule","revision":1,"name":"Test","kind":"path","enabled":false,"rule":"^x","extra":1}`,
	} {
		if _, err := parseSuggestion(raw); err == nil {
			t.Error("accepted", raw)
		}
	}
	if identityRoleAllowed("viewer", "POST", "/api/v1/suggest") || !identityRoleAllowed("editor", "POST", "/api/v1/suggest") {
		t.Fatal("wrong suggestion access")
	}
}

func TestSuggestionEndpoint(t *testing.T) {
	a := testApp(t)
	a.Key = "model-key"
	calls := 0
	output := `{"apiVersion":"v1","id":"protect-secrets","revision":1,"name":"Protect secrets","kind":"path","enabled":false,"rule":"^secrets/"}`
	a.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "POST" {
			t.Fatal("wrong model request")
		}
		result, _ := json.Marshal(map[string]any{"status": "completed", "output": []any{map[string]any{"content": []any{map[string]string{"type": "output_text", "text": output}}}}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(result)), Header: make(http.Header)}, nil
	})}
	before := digest(a.state)
	if w := call(a, "suggest", "wrong", `{"goal":"Protect secrets"}`); w.Code != 401 || calls != 0 {
		t.Fatal("unauthorized suggestion")
	}
	if w := call(a, "suggest", a.trigger, `{"goal":"Protect secrets"}`); w.Code != 401 || calls != 0 {
		t.Fatal("runner can suggest")
	}
	if w := call(a, "suggest", a.admin, `{"goal":""}`); w.Code != 400 || calls != 0 {
		t.Fatal("empty goal")
	}
	w := call(a, "suggest", a.admin, `{"goal":"Protect secrets"}`)
	if w.Code != 200 || calls != 1 {
		t.Fatalf("suggestion %d: %s", w.Code, w.Body.String())
	}
	var check Check
	if json.Unmarshal(w.Body.Bytes(), &check) != nil || check.Enabled || check.ID != "protect-secrets" {
		t.Fatal("invalid response")
	}
	if digest(a.state) != before {
		t.Fatal("suggestion changed state")
	}
	output = `{"apiVersion":"v1","id":"unsafe","revision":1,"name":"Unsafe","kind":"path","enabled":true,"rule":".*"}`
	w = call(a, "suggest", a.admin, `{"goal":"test"}`)
	if w.Code != 502 || digest(a.state) != before {
		t.Fatal("unsafe provider result accepted")
	}
}
