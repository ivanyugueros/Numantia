package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

type Event struct{ Time, Actor, Action, Detail string }

func (s *State) log(actor, action, detail string) {
	s.Audit = append(s.Audit, Event{time.Now().UTC().Format(time.RFC3339Nano), actor, action, detail})
}

type Policy struct {
	Version    string     `json:"apiVersion"`
	Repository string     `json:"repository"`
	Parent     string     `json:"parent"`
	Checks     []Check    `json:"checks"`
	Risk       RiskPolicy `json:"risk"`
}

func (a *App) policy() Policy {
	p := Policy{"v1", a.Repo, "", latest(a.state.History), a.risk()}
	p.Parent = digest(p)
	return p
}
func (a *App) validatePolicy(p Policy) ([]Check, error) {
	if p.Version != "v1" || p.Repository != a.Repo {
		return nil, errors.New("expected v1 policy for this repository")
	}
	if err := p.Risk.validate(); err != nil {
		return nil, err
	}
	old := map[string]Check{}
	for _, c := range latest(a.state.History) {
		old[c.ID] = c
	}
	var changes []Check
	seen := map[string]bool{}
	for _, c := range p.Checks {
		raw, _ := json.Marshal(c)
		if _, err := parseCheck(raw); err != nil {
			return nil, err
		}
		if seen[c.ID] || strings.HasPrefix(c.ID, "org-") {
			return nil, errors.New("duplicate or reserved check id")
		}
		seen[c.ID] = true
		prior := old[c.ID]
		if prior != c {
			if c.Revision != prior.Revision+1 {
				return nil, fmt.Errorf("%s requires revision %d", c.ID, prior.Revision+1)
			}
			changes = append(changes, c)
		}
		delete(old, c.ID)
	}
	if len(old) > 0 {
		return nil, errors.New("retain all checks, disable by creating a revision")
	}
	return changes, nil
}

func (a *App) manage(w http.ResponseWriter, r *http.Request, data []byte) {
	next := a.state
	bad := func(err error) { http.Error(w, err.Error(), 400) }
	switch r.URL.Path {
	case "/api/v1/policy":
		if strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]) == "application/yaml" {
			raw, err := policyJSON(data)
			if err != nil {
				bad(err)
				return
			}
			data = raw
		}
		var p Policy
		if err := strict(data, &p); err != nil {
			bad(err)
			return
		}
		if a.git != nil {
			if !authorized(r, a.admin) {
				http.Error(w, "Use the protected Git branch to deploy policies", 403)
				return
			}
			a.propose(w, p)
			return
		}
		changes, err := a.validatePolicy(p)
		if err != nil {
			bad(err)
			return
		}
		current := a.policy()
		if len(changes) == 0 && digest(current.Risk) == digest(p.Risk) {
			send(w, current)
			return
		}
		if p.Parent != current.Parent {
			http.Error(w, "Stale policy. Export the latest snapshot.", 409)
			return
		}
		next.PolicyBlob = ""
		next.History = append(next.History, changes...)
		next.Risk = &p.Risk
		actor := "admin"
		if authorized(r, a.syncToken) {
			actor = "git"
		}
		next.log(actor, "policy", fmt.Sprintf("%s · %d revisions · risk %s", digest(p), len(changes), mustJSON(p.Risk)))
	case "/api/v1/simulate":
		var input struct {
			Numbers []int
			Policy  Policy
		}
		if err := strict(data, &input); err != nil {
			bad(err)
			return
		}
		if len(input.Numbers) < 1 || len(input.Numbers) > 10 {
			bad(errors.New("provide 1–10 PR numbers"))
			return
		}
		if _, err := a.validatePolicy(input.Policy); err != nil {
			bad(err)
			return
		}
		for _, n := range input.Numbers {
			if n < 1 {
				bad(errors.New("invalid PR number"))
				return
			}
		}
		checks := a.effective(input.Policy.Checks)
		results := []Report{}
		for _, n := range input.Numbers {
			rep, err := a.reviewPR(n, "", checks, input.Policy.Risk, true)
			if err != nil {
				http.Error(w, fmt.Sprintf("PR %d: %s", n, err), 502)
				return
			}
			results = append(results, rep)
		}
		send(w, results)
		return
	case "/api/v1/feedback":
		var input struct{ Report, Check, Label string }
		if strict(data, &input) != nil || !slices.Contains([]string{"valid", "false-positive", "unrated"}, input.Label) {
			bad(errors.New("invalid feedback"))
			return
		}
		found := false
		for _, rep := range next.Reports {
			if rep.ID == "" || rep.ID != input.Report {
				continue
			}
			for _, f := range rep.Findings {
				if f.ID == input.Check && f.Kind == "ai" && f.Status == "flag" {
					found = true
				}
			}
		}
		if !found {
			bad(errors.New("AI flag not found"))
			return
		}
		next.Labels = maps.Clone(next.Labels)
		if next.Labels == nil {
			next.Labels = map[string]string{}
		}
		key := input.Report + "/" + input.Check
		next.Labels[key] = input.Label
		next.log("admin", "feedback", key+" "+input.Label)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.save(next); err != nil {
		http.Error(w, "Cannot persist changes", 500)
		return
	}
	send(w, a.policy())
}

type Stats struct {
	Runs, Passed, Approved, MeanRisk                             int
	Models                                                       map[string]*ModelStats
	Comparisons, Disagreements, ModelChanges, ModelDisagreements int
}
type ModelStats struct{ Total, Flags, Errors, Rated, FalsePositives int }

func metrics(s State) Stats {
	out := Stats{Runs: len(s.Reports), Models: map[string]*ModelStats{}}
	type observation struct{ model, status string }
	previous := map[string]observation{}
	for _, rep := range s.Reports {
		if rep.passed() {
			out.Passed++
		}
		if rep.Decision == "Approved" {
			out.Approved++
		}
		out.MeanRisk += rep.Score
		for _, f := range rep.Findings {
			if f.Kind != "ai" {
				continue
			}
			model := rep.Model
			if model == "" {
				model = "unknown"
			}
			if out.Models[model] == nil {
				out.Models[model] = &ModelStats{}
			}
			m := out.Models[model]
			m.Total++
			if f.Status == "error" {
				m.Errors++
				continue
			}
			if f.Status == "flag" {
				m.Flags++
				switch s.Labels[rep.ID+"/"+f.ID] {
				case "false-positive":
					m.FalsePositives++
					m.Rated++
				case "valid":
					m.Rated++
				}
			}
			if rep.PolicyHash == "" {
				continue
			}
			key := rep.key() + "/" + rep.BaseSHA + "/" + rep.PolicyHash + "/" + f.ID
			if prior, ok := previous[key]; ok {
				if prior.model != model {
					out.ModelChanges++
					if prior.status != f.Status {
						out.ModelDisagreements++
					}
				} else {
					out.Comparisons++
					if prior.status != f.Status {
						out.Disagreements++
					}
				}
			}
			previous[key] = observation{model, f.Status}
		}
	}
	if out.Runs > 0 {
		out.MeanRisk /= out.Runs
	}
	return out
}

//go:embed schemas/policy-v1.json
var policySchema []byte

var policyValidator = func() *jsonschema.Schema {
	compiler := jsonschema.NewCompiler()
	const root = "https://pr-runner.example/schemas/"
	for name, raw := range map[string][]byte{"check-v1.json": schema, "policy-v1.json": policySchema} {
		var doc any
		if err := json.Unmarshal(raw, &doc); err != nil {
			panic(err)
		}
		if err := compiler.AddResource(root+name, doc); err != nil {
			panic(err)
		}
	}
	result, err := compiler.Compile(root + "policy-v1.json")
	if err != nil {
		panic(err)
	}
	return result
}()

func (p *Policy) UnmarshalJSON(data []byte) error {
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	if err := policyValidator.Validate(doc); err != nil {
		return err
	}
	type raw Policy
	return strict(data, (*raw)(p))
}

func mustJSON(v RiskPolicy) string { b, _ := json.Marshal(v); return string(b) }
