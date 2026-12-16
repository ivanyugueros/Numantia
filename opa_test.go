package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/rego"
	"go.yaml.in/yaml/v3"
)

func TestRegoChecks(t *testing.T) {
	example, err := os.ReadFile("examples/infrastructure.rego")
	if err != nil {
		t.Fatal(err)
	}
	c := Check{Kind: "rego", Rule: string(example)}
	if _, err := compilePolicy(c.Rule); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"all_checks_passed": true, "risk_score": 12}
	for _, tc := range []struct{ path, status string }{{"docs/a.md", "pass"}, {"infrastructure/app", "flag"}} {
		input["files"] = []any{map[string]any{"path": tc.path}}
		status, detail := regoCheck(c, input)
		if status != tc.status {
			t.Fatalf("%s: %s %s", tc.path, status, detail)
		}
	}
	const prefix = "package keepitsafe.pullrequest\n"
	for _, source := range []string{"package invalid\nallow := true", prefix + "foo := true", prefix + "allow := ", prefix + "allow if { http.send({}) }", prefix + "allow if { time.now_ns() > 0 }", prefix + "allow if { opa.runtime() }"} {
		if _, err := compilePolicy(source); err == nil {
			t.Fatal("unexpected compilation", source)
		}
	}
	for _, source := range []string{"allow := input.missing", "allow := 1", "allow := true\ndeny := 42", "allow := true\ndeny := [false]", "allow := 2 / input.zero"} {
		input["zero"] = 0
		c.Rule = prefix + source
		if status, _ := regoCheck(c, input); status != "error" {
			t.Fatal(source, status)
		}
	}
	c.Rule = prefix + "allow := true\ndeny contains \"forced review\" if { input.all_checks_passed }"
	if status, detail := regoCheck(c, input); status != "flag" || !strings.Contains(detail, "forced review") {
		t.Fatal(status, detail)
	}
}

func TestEmbeddedGateRules(t *testing.T) {
	raw, err := os.ReadFile("policies/gate_test.rego")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"test_eligible", "test_manual", "test_blocked", "test_empty"} {
		t.Run(name, func(t *testing.T) {
			q, err := rego.New(rego.Module("gate.rego", gateSource), rego.Module("gate_test.rego", string(raw)), rego.Query("data.keepitsafe.gate_test."+name)).PrepareForEval(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			result, err := evaluateOPA(q, map[string]any{})
			if err != nil || result != true {
				t.Fatal(result, err)
			}
		})
	}
}

func TestPolicyYAML(t *testing.T) {
	a := testApp(t)
	a.Repo = "sample/project"
	p := a.policy()
	p.Checks = append(p.Checks, Check{"v1", "policy", 1, "Rego", "rego", true, "package keepitsafe.pullrequest\nallow := true"})
	raw, _ := json.Marshal(p)
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/v1/policy", bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer admin")
	r.Header.Set("Content-Type", "application/yaml")
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	if w.Code != 200 || len(a.state.History) != 5 {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, err := policyJSON([]byte("one: 1\n---\ntwo: 2")); err == nil {
		t.Fatal("multiple documents")
	}
}

func TestRegoEvidenceIsolation(t *testing.T) {
	a := testApp(t)
	p := Pull{}
	report := Report{Findings: []Finding{{Kind: "lines", Status: "pass"}, {Kind: "ai", Status: "pass", Detail: "private narrative"}}}
	code := `package keepitsafe.pullrequest
 default allow := false
 allow if {
    count(input.checks) == 2
    count(input.ai_checks) == 1
    input.ai_checks[0].status == "pass"
    not input.ai_checks[0].detail
    not input.files[0].patch
 }`
	rules := []Check{{Kind: "rego", Rule: code}, {Kind: "rego", Rule: code}}
	decision := a.applyPolicies(&report, p, []File{{Patch: "private diff"}}, rules, a.risk(), true, true, false, false)
	if decision != "review" || !report.passed() {
		t.Fatal(report)
	}
	report = Report{Findings: []Finding{{Kind: "lines", Status: "pass"}, {Kind: "ai", Status: "error"}}}
	if a.applyPolicies(&report, p, nil, rules, a.risk(), true, true, false, false) != "block" {
		t.Fatal("provider error must block")
	}
	for _, f := range report.Findings {
		if f.Status == "flag" {
			t.Fatal("transient error persisted as flag")
		}
	}
}
