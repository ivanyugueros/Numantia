package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// verifyPolicyApproval requires the latest commit that touched the policy file
// to be a PR merge commit, with an independent approval on its final head.
func (a *App) verifyPolicyApproval(head string) error {
	if flag := os.Getenv("POLICY_REQUIRE_APPROVAL"); flag != "" && flag != "true" && flag != "false" {
		return errors.New("invalid policy approval setting")
	} else if flag != "true" {
		return nil
	}
	if !shaPattern.MatchString(head) {
		return errors.New("invalid policy head")
	}
	var commits []struct{ SHA string }
	path := "commits?sha=" + url.QueryEscape(head) + "&path=" + url.QueryEscape(a.git.Path) + "&per_page=1"
	if err := a.gitRequest("GET", path, nil, &commits); err != nil {
		return err
	}
	if len(commits) != 1 || !shaPattern.MatchString(commits[0].SHA) {
		return errors.New("policy commit unavailable")
	}
	commit := commits[0].SHA
	var pulls []struct {
		Number   int
		MergedAt *string `json:"merged_at"`
		MergeSHA string  `json:"merge_commit_sha"`
		State    string
		User     struct{ Login string }
		Head     struct{ SHA string }
		Base     struct {
			Ref  string
			Repo struct {
				FullName string `json:"full_name"`
			}
		}
	}
	if err := a.gitRequest("GET", "commits/"+commit+"/pulls?per_page=100", nil, &pulls); err != nil {
		return err
	}
	if len(pulls) == 100 {
		return errors.New("too many associated pull requests")
	}
	matches := 0
	for _, p := range pulls {
		if p.Number > 0 && p.State == "closed" && p.MergedAt != nil && p.MergeSHA == commit && p.Base.Ref == a.git.Branch && strings.EqualFold(p.Base.Repo.FullName, a.git.Repository) {
			matches++
		}
	}
	if matches != 1 {
		return errors.New("ambiguous or missing policy pull request")
	}
	for _, p := range pulls {
		if p.Number <= 0 || p.State != "closed" || p.MergedAt == nil || p.MergeSHA != commit || p.Base.Ref != a.git.Branch || !strings.EqualFold(p.Base.Repo.FullName, a.git.Repository) || !shaPattern.MatchString(p.Head.SHA) || p.User.Login == "" {
			continue
		}
		mergedAt, err := time.Parse(time.RFC3339Nano, *p.MergedAt)
		if err != nil {
			return errors.New("invalid PR merge time")
		}
		type review struct {
			SubmittedAt *string `json:"submitted_at"`
			State       string
			CommitID    string `json:"commit_id"`
			User        struct{ Login, Type string }
		}
		latest := map[string]review{}
		complete := false
		for page := 1; page <= 10; page++ {
			var reviews []review
			if err := a.gitRequest("GET", fmt.Sprintf("pulls/%d/reviews?per_page=100&page=%d", p.Number, page), nil, &reviews); err != nil {
				return err
			}
			for _, r := range reviews {
				if r.User.Login != "" {
					if r.SubmittedAt == nil {
						return errors.New("missing review submission time")
					}
					submitted, err := time.Parse(time.RFC3339Nano, *r.SubmittedAt)
					if err != nil {
						return errors.New("invalid review submission time")
					}
					if !submitted.Before(mergedAt) {
						continue
					}
					latest[strings.ToLower(r.User.Login)] = r
				}
			}
			if len(reviews) < 100 {
				complete = true
				break
			}
		}
		if !complete {
			return errors.New("too many policy reviews")
		}
		for user, r := range latest {
			if user != strings.ToLower(p.User.Login) && r.User.Type == "User" && r.State == "APPROVED" && r.CommitID == p.Head.SHA && !strings.HasSuffix(user, "[bot]") {
				var access struct{ Permission string }
				if err := a.gitRequest("GET", "collaborators/"+url.PathEscape(user)+"/permission", nil, &access); err != nil {
					return err
				}
				switch access.Permission {
				case "admin", "maintain", "write":
					return nil
				}
			}
		}
	}
	return errors.New("policy requires an independent approval on the final PR head and a merge commit")
}

func (a *App) approvalBinding() string {
	if os.Getenv("POLICY_REQUIRE_APPROVAL") != "true" {
		return ""
	}
	return digest([]string{a.git.Repository, a.git.Branch, a.git.Path})
}
