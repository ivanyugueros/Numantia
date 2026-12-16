package main

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(dir)
	if initConfig("org/repo\nEXTRA=1") == nil {
		t.Fatal("invalid repository")
	}
	if err = initConfig("owner/project"); err != nil {
		t.Fatal(err)
	}
	if initConfig("owner/other") == nil {
		t.Fatal("overwrote existing configuration")
	}
	data, err := os.ReadFile(".env")
	if err != nil {
		t.Fatal(err)
	}
	cfg := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		name, value, _ := strings.Cut(line, "=")
		cfg[name] = value
	}
	if cfg["REPOSITORY"] != "owner/project" || len(cfg["RUN_TOKEN"]) != 64 || len(cfg["ADMIN_TOKEN"]) != 64 || cfg["ADMIN_TOKEN"] == cfg["RUN_TOKEN"] || cfg["AUTO_APPROVE"] != "false" {
		t.Fatal("invalid generated settings")
	}
}

func TestPrivateEndpoints(t *testing.T) {
	t.Setenv("GITHUB_API_URL", "https://enterprise.example/api/v3/")
	t.Setenv("OPENAI_BASE_URL", "https://model.example/gateway/v1/")
	var urls []string
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		return nil, os.ErrClosed
	})}
	r := Runner{Engine: Engine{Client: client}, Repo: "owner/project"}
	_ = r.github("5", nil, nil)
	_, _ = modelCall(client, "test", "test", []byte("patch"), "review")
	if strings.Join(urls, " ") != "https://enterprise.example/api/v3/repos/owner/project/pulls/5 https://model.example/gateway/v1/responses" {
		t.Fatal(urls)
	}
	for _, bad := range []string{"http://example.org", "https://user@example.org", "https://example.org?token=bad", "/relative"} {
		t.Setenv("OPENAI_BASE_URL", bad)
		if _, err := endpoint("OPENAI_BASE_URL", ""); err == nil {
			t.Error(bad)
		}
	}
}

func TestDurableDecisions(t *testing.T) {
	a := testApp(t)
	rep := Report{Number: 9, SHA: strings.Repeat("a", 40)}
	if ok, err := a.recordDecision(&rep, true); !ok || err != nil {
		t.Fatal("initial approval", err)
	}
	if err := a.load(); err != nil {
		t.Fatal(err)
	}
	if ok, err := a.recordDecision(&rep, true); ok || err != nil {
		t.Fatal("duplicate approval", err)
	}
	rep.Findings = []Finding{{Status: "flag"}}
	if ok, err := a.recordDecision(&rep, false); ok || err != nil {
		t.Fatal("record flag", err)
	}
	b := &App{file: a.file}
	if err := b.load(); err != nil {
		t.Fatal(err)
	}
	rep.Findings = []Finding{{Status: "pass"}}
	if ok, err := b.recordDecision(&rep, true); ok || err != nil || rep.passed() {
		t.Fatal("lost flag after restart", err)
	}
}
