package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestPublishedCatalog(t *testing.T) {
	root := "docs/site"
	data, err := os.ReadFile(filepath.Join(root, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		Version string `json:"apiVersion"`
		Packs   []struct{ ID, Version, URL, Name, Description string }
		Plugins string
	}
	if err = strict(data, &index); err != nil || index.Version != "v1" || len(index.Packs) == 0 {
		t.Fatal("invalid index", err)
	}
	seen := map[string]bool{}
	for _, entry := range index.Packs {
		if !regexp.MustCompile(`^packs/[a-z0-9-]+/[0-9]+\.[0-9]+\.[0-9]+/pack\.json$`).MatchString(entry.URL) || seen[entry.ID+entry.Version] {
			t.Fatal("invalid or duplicate catalog entry")
		}
		seen[entry.ID+entry.Version] = true
		raw, err := os.ReadFile(filepath.Join(root, entry.URL))
		if err != nil {
			t.Fatal(err)
		}
		var pack struct {
			APIVersion, ID, Version, Name, Description string
			Checks                                     []json.RawMessage
		}
		if err = strict(raw, &pack); err != nil || pack.APIVersion != "v1" || pack.ID != entry.ID || pack.Version != entry.Version || pack.Name == "" || len(pack.Checks) == 0 {
			t.Fatal("invalid pack", entry.URL, err)
		}
		ids := map[string]bool{}
		for _, check := range pack.Checks {
			c, err := parseCheck(check)
			if err != nil || c.Enabled || c.Revision != 1 || ids[c.ID] {
				t.Fatal("invalid pack check", entry.URL, err)
			}
			ids[c.ID] = true
		}
	}
	var catalog struct {
		APIVersion string `json:"apiVersion"`
		Plugins    []json.RawMessage
		Note       string
	}
	b, err := os.ReadFile(filepath.Join(root, index.Plugins))
	if err != nil {
		t.Fatal(err)
	}
	if err = strict(b, &catalog); err != nil || catalog.APIVersion != "v1" || len(catalog.Plugins) == 0 {
		t.Fatal("invalid plugin catalog", err)
	}
}
