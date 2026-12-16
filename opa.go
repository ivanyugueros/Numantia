package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"
)

//go:embed policies/gate.rego
var gateSource string

const policyPackage = "data.numantia.pullrequest"

// Keep the extension language deterministic and independent of the host.
// Explicit opt-in also prevents newly added SDK builtins acquiring access.
func policyCapabilities() *ast.Capabilities {
	allowed := strings.Fields(`eq equal neq lt lte gt gte assign internal.member_2 internal.member_3
 plus minus mul div rem and or count min max sum sort concat contains startswith endswith
 lower upper trim trim_space split replace substring sprintf regex.match glob.match
 object.get object.keys array.concat is_array is_boolean is_number is_object is_set is_string
 to_number type_name`)
	caps := ast.CapabilitiesForThisVersion()
	caps.Builtins = slices.DeleteFunc(slices.Clone(caps.Builtins), func(b *ast.Builtin) bool {
		return b.Nondeterministic || !slices.Contains(allowed, b.Name)
	})
	caps.AllowNet = []string{}
	return caps
}

func compilePolicy(source string) (rego.PreparedEvalQuery, error) {
	var empty rego.PreparedEvalQuery
	caps := policyCapabilities()
	mod, err := ast.ParseModuleWithOpts("check.rego", source, ast.ParserOptions{RegoVersion: ast.RegoV1, Capabilities: caps})
	if err != nil {
		return empty, err
	}
	pkg := mod.Package.Path.String()
	if pkg != policyPackage && pkg != "data.keepitsafe.pullrequest" {
		return empty, errors.New("expected package numantia.pullrequest")
	}
	hasAllow := false
	for _, rule := range mod.Rules {
		if rule.Head.Name == "allow" && len(rule.Head.Args) == 0 {
			hasAllow = true
		}
	}
	if !hasAllow {
		return empty, errors.New("define a boolean allow rule, preferably with default allow := false")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return rego.New(rego.ParsedModule(mod), rego.Query(pkg), rego.Capabilities(caps),
		rego.Strict(true), rego.StrictBuiltinErrors(true)).PrepareForEval(ctx)
}

var gate = func() rego.PreparedEvalQuery {
	q, err := rego.New(rego.Module("gate.rego", gateSource), rego.Query("data.keepitsafe.gate.decision"),
		rego.Strict(true), rego.StrictBuiltinErrors(true)).PrepareForEval(context.Background())
	if err != nil {
		panic(err)
	}
	return q
}()

func evaluateOPA(query rego.PreparedEvalQuery, input map[string]any) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result, err := query.Eval(ctx, rego.EvalInput(input))
	if err != nil || len(result) != 1 || len(result[0].Expressions) != 1 {
		return nil, errors.New("OPA evaluation failed or undefined")
	}
	return result[0].Expressions[0].Value, nil
}

func regoCheck(c Check, input map[string]any) (string, string) {
	query, err := compilePolicy(c.Rule)
	if err != nil {
		return "error", "Rego compilation failed"
	}
	raw, err := evaluateOPA(query, input)
	if err != nil {
		return "error", err.Error()
	}
	doc, ok := raw.(map[string]any)
	if !ok {
		return "error", "Expected a Rego result object"
	}
	allow, ok := doc["allow"].(bool)
	if !ok {
		return "error", "Rego allow must be defined and boolean"
	}
	if reasons, exists := doc["deny"]; exists {
		list, ok := reasons.([]any)
		if !ok {
			return "error", "Rego deny must be a set or array of strings"
		}
		messages := []string{}
		for _, v := range list {
			msg, ok := v.(string)
			if !ok || strings.TrimSpace(msg) == "" {
				return "error", "Invalid Rego denial reason"
			}
			messages = append(messages, msg)
		}
		if len(messages) > 0 {
			slices.Sort(messages)
			detail := []rune(strings.Join(messages, " · "))
			return "flag", string(detail[:min(len(detail), 500)])
		}
	}
	if !allow {
		return "flag", "Rego policy denied this change"
	}
	return "pass", "Rego policy passed"
}

func evidence(rep Report) map[string]any {
	checks, ai := []any{}, []any{}
	for _, f := range rep.Findings {
		entry := map[string]any{"id": f.ID, "kind": f.Kind, "revision": f.Revision, "status": f.Status}
		checks = append(checks, entry)
		if f.Kind == "ai" {
			ai = append(ai, entry)
		}
	}
	return map[string]any{"checks": checks, "ai_checks": ai, "all_checks_passed": rep.passed()}
}

// Every extension receives the same pre-policy evidence regardless of order.
func (a *App) applyPolicies(rep *Report, p Pull, files []File, rules []Check, risk RiskPolicy, complete, deterministic, verified, simulate bool) string {
	input := evidence(*rep)
	paths := []any{}
	for _, f := range files {
		paths = append(paths, map[string]any{"path": f.Filename, "previous_path": f.Previous, "status": f.Status, "additions": f.Additions, "deletions": f.Deletions})
	}
	input["files"] = paths
	input["repository"] = a.Repo
	input["number"] = rep.Number
	input["head_sha"] = p.Head.SHA
	input["author"] = p.User.Login
	input["base_branch"] = p.Base.Ref
	input["target_branch"] = a.Branch
	input["same_repository"] = p.Head.Repo.FullName == a.Repo
	input["draft"] = p.Draft
	input["additions"] = p.Additions
	input["deletions"] = p.Deletions
	input["changed_files"] = p.Changed
	input["complete"] = complete
	input["has_deterministic"] = deterministic
	input["risk_score"] = rep.Score
	input["max_low"] = risk.MaxLow
	input["verified_docs"] = verified
	// A transient provider error must not turn into a durable Rego denial.
	ready := complete && !slices.ContainsFunc(rep.Findings, func(f Finding) bool { return f.Status == "error" })
	for _, c := range rules {
		status, detail := "error", "Incomplete PR evidence"
		if ready {
			status, detail = regoCheck(c, input)
		}
		rep.Findings = append(rep.Findings, Finding{c.ID, c.Name, c.Kind, status, detail, c.Revision})
	}
	for key, value := range evidence(*rep) {
		input[key] = value
	}
	input["prior_flag"] = !simulate && a.state.Blocked[rep.key()]
	input["auto_approve"] = simulate || a.Approve
	input["already_attempted"] = !simulate && a.state.Reserved[rep.key()]
	raw, err := evaluateOPA(gate, input)
	decision, _ := raw.(string)
	if err != nil || (decision != "approve" && decision != "review" && decision != "block") {
		decision = "block"
	}
	if decision == "block" && rep.passed() && input["prior_flag"] != true {
		rep.Findings = append(rep.Findings, Finding{"opa-gate", "OPA gate", "system", "error", "Approval requirements not met", 1})
	}
	for _, finding := range rep.Findings {
		if finding.Status == "error" && rep.Score != 100 {
			rep.Score = 100
			rep.Factors = append(rep.Factors, fmt.Sprintf("Incomplete review (%s)", finding.ID))
		}
	}
	return decision
}
