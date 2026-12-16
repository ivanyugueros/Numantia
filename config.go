package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
)

var repositoryName = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)

// initConfig writes only non-provider credentials. Never replace an existing configuration.
func initConfig(repo string) error {
	if !repositoryName.MatchString(repo) {
		return errors.New("expected owner/repository")
	}
	var admin, run [32]byte
	if _, err := rand.Read(admin[:]); err != nil {
		return err
	}
	if _, err := rand.Read(run[:]); err != nil {
		return err
	}
	f, err := os.OpenFile(".env", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "REPOSITORY=%s\nADMIN_TOKEN=%x\nRUN_TOKEN=%x\nGITHUB_TOKEN=\nOPENAI_API_KEY=\nAUTO_APPROVE=false\nBASE_BRANCH=main\n", repo, admin, run)
	return errors.Join(err, f.Close())
}

// Accept a path prefix for enterprise installations and private API gateways.
func endpoint(key, fallback string) (string, error) {
	raw := strings.TrimRight(env(key, fallback), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return "", fmt.Errorf("%s must be an HTTPS base URL without credentials, query or fragment", key)
	}
	return raw, nil
}
