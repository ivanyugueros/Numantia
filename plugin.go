package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"

	"github.com/ivanyugueros/pr-runner/sdk"
)

type Plugin struct {
	URL      string `json:"url"`
	TokenEnv string `json:"tokenEnv"`
}

var pluginID = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")

func (p Plugin) validate(name string) error {
	u, err := url.Parse(p.URL)
	if !pluginID.MatchString(name) || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return errors.New("invalid plugin name or HTTPS URL")
	}
	_, err = secret(p.TokenEnv)
	return err
}
func (a *App) plugin(c Check, rep Report, files []File, simulation bool) (string, string) {
	p, ok := a.Plugins[c.Rule]
	if !ok || p.validate(c.Rule) != nil {
		return "error", "Plugin unavailable"
	}
	token, _ := secret(p.TokenEnv)
	payload, err := json.Marshal(sdk.Request{Version: "v1", Repository: a.Repo, Number: rep.Number, SHA: rep.SHA, Simulation: simulation, Check: c.ID, Revision: c.Revision, Files: files})
	if err != nil || len(payload) > 8<<20 {
		return "error", "Plugin input too large"
	}
	req, err := http.NewRequest("POST", p.URL, bytes.NewReader(payload))
	if err != nil {
		return "error", "Plugin configuration invalid"
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.Client.Do(req)
	if err != nil {
		return "error", "Plugin unavailable"
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || len(data) > 8192 || res.StatusCode != 200 {
		return "error", "Plugin failed"
	}
	status, reason := verdict(string(data))
	if status == "error" {
		return "error", "Invalid or uncertain plugin response"
	}
	return status, reason
}
