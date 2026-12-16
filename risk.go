package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type RiskPolicy struct {
	MaxLow     int         `json:"maxLow"`
	PerLine    int         `json:"perLine"`
	PerFile    int         `json:"perFile"`
	AIFlag     int         `json:"aiFlag"`
	Components []Component `json:"components"`
}
type Component struct {
	Pattern  string   `json:"pattern"`
	Owners   []string `json:"owners"`
	Points   int      `json:"points"`
	NonOwner int      `json:"nonOwner"`
}

func (a *App) risk() RiskPolicy {
	if a.state.Risk != nil {
		return *a.state.Risk
	}
	return RiskPolicy{MaxLow: 40, PerLine: 1, PerFile: 3, AIFlag: 50, Components: []Component{}}
}
func (r RiskPolicy) validate() error {
	valid := func(n int) bool { return n >= 0 && n <= 100 }
	if !valid(r.MaxLow) || !valid(r.PerLine) || !valid(r.PerFile) || !valid(r.AIFlag) || len(r.Components) > 100 {
		return errors.New("risk weights must be 0–100 with at most 100 components")
	}
	for _, c := range r.Components {
		if _, err := regexp.Compile(c.Pattern); err != nil || c.Pattern == "" || !valid(c.Points) || !valid(c.NonOwner) {
			return errors.New("invalid component expression or weight")
		}
	}
	return nil
}
func (r RiskPolicy) score(p Pull, files []File, rep *Report) {
	add := func(reason string, n int) {
		if n > 0 {
			rep.Score = min(100, rep.Score+n)
			rep.Factors = append(rep.Factors, fmt.Sprintf("%s +%d", reason, n))
		}
	}
	add("Lines", (p.Additions+p.Deletions)*r.PerLine)
	add("Files", p.Changed*r.PerFile)
	for _, c := range r.Components {
		re := regexp.MustCompile(c.Pattern)
		for _, file := range files {
			if !re.MatchString(file.Filename) && (file.Previous == "" || !re.MatchString(file.Previous)) {
				continue
			}
			add("Component "+c.Pattern, c.Points)
			owner := false
			for _, login := range c.Owners {
				if login != "" && strings.EqualFold(login, p.User.Login) {
					owner = true
				}
			}
			if !owner && len(c.Owners) > 0 {
				add("Outside component owners", c.NonOwner)
			}
			break
		}
	}
	for _, f := range rep.Findings {
		if f.Kind == "ai" && f.Status == "flag" {
			add("AI "+f.ID, r.AIFlag)
		}
		if f.Status == "error" {
			add("Incomplete review", 100)
			break
		}
	}
}
func digest(v any) string {
	data, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
