package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var hunkStart = regexp.MustCompile(`^@@ -[0-9]+(,[0-9]+)? \+([0-9]+)`)

func annotationLine(c Check, file File) int {
	if c.Kind == "path" {
		return 1
	}
	if c.Kind != "added" {
		return 0
	}
	re, err := regexp.Compile(c.Rule)
	if err != nil {
		return 0
	}
	line := 0
	for _, s := range strings.Split(file.Patch, "\n") {
		if m := hunkStart.FindStringSubmatch(s); m != nil {
			line, _ = strconv.Atoi(m[2])
			continue
		}
		if line == 0 || len(s) == 0 {
			continue
		}
		if s[0] == '+' && re.MatchString(s[1:]) {
			return line
		}
		if s[0] == '+' || s[0] == ' ' {
			line++
		}
	}
	return 0
}

func (r Runner) finishCheck(id int64, rep Report, checks []Check, files []File, failed bool) error {
	conclusion := "success"
	if failed || !rep.passed() || rep.Gate == "block" {
		conclusion = "failure"
	}
	summary := rep.comment()
	if failed {
		summary = "Review did not complete. Check the runner logs and retry."
	}
	if len(summary) > 64000 {
		summary = summary[:64000]
		for !utf8.ValidString(summary) {
			summary = summary[:len(summary)-1]
		}
	}
	annotations := []map[string]any{}
	for _, f := range rep.Findings {
		if failed || len(annotations) >= 50 || f.Status != "flag" || (f.Kind != "path" && f.Kind != "added") {
			continue
		}
		for _, file := range files {
			if file.Filename != f.Detail || file.Status == "removed" {
				continue
			}
			for _, c := range checks {
				if c.ID != f.ID {
					continue
				}
				line := annotationLine(c, file)
				if line > 0 {
					annotations = append(annotations, map[string]any{"path": file.Filename, "start_line": line, "end_line": line, "annotation_level": "failure", "message": f.Name + " · " + f.ID})
				}
			}
			break
		}
	}
	output := map[string]any{"title": "Keep It Safe · " + conclusion, "summary": summary, "annotations": annotations}
	return r.repoAPI("PATCH", fmt.Sprintf("check-runs/%d", id), map[string]any{"status": "completed", "conclusion": conclusion, "output": output}, nil)
}
