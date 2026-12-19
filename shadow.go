package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
)

func (a *App) loadShadow() error {
	path := os.Getenv("SHADOW_CHECKS_FILE")
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	var raw []json.RawMessage
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &raw) != nil || raw == nil || len(raw) > 50 {
		return errors.New("invalid SHADOW_CHECKS_FILE")
	}
	seen := map[string]bool{}
	for _, v := range raw {
		c, err := parseCheck(v)
		if err != nil || seen[c.ID] {
			return errors.New("invalid or duplicate shadow check")
		}
		seen[c.ID] = true
		a.shadowChecks = append(a.shadowChecks, c)
	}
	return nil
}
func (a *App) runShadow(engine Engine, rep *Report, p Pull, files []File, risk RiskPolicy, complete, deterministic, verified bool) {
	for _, c := range a.shadowChecks {
		if !c.Enabled {
			continue
		}
		status, detail := "error", "Incomplete PR evidence"
		if complete {
			switch c.Kind {
			case "plugin":
				status, detail = a.plugin(c, *rep, files, true)
			case "rego":
				trial := *rep
				trial.Findings = slices.Clone(rep.Findings)
				a.applyPolicies(&trial, p, files, []Check{c}, risk, complete, deterministic, verified, true)
				result := trial.Findings[len(rep.Findings)]
				status, detail = result.Status, result.Detail
			default:
				status, detail = engine.check(c, files, p.Additions+p.Deletions)
			}
		}
		rep.Shadow = append(rep.Shadow, Finding{c.ID, c.Name, c.Kind, status, detail, c.Revision})
	}
}
