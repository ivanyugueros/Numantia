package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// chatReview calls an OpenAI-compatible Chat Completions endpoint. Set
// OPENAI_CHAT_BASE_URL to an HTTPS API root, including /v1. Local HTTP is
// restricted to loopback addresses so the API key cannot be sent in cleartext
// to a remote host. The request client never follows redirects.
func (e Engine) chatReview(prompt string, maxTokens int) (string, error) {
	if e.Key == "" {
		return "", errors.New("model API key is required")
	}
	if strings.TrimSpace(prompt) == "" || len(prompt) > limit {
		return "", errors.New("model prompt is empty or exceeds review limit")
	}
	if maxTokens < 1 || maxTokens > 8192 {
		return "", errors.New("max tokens must be between 1 and 8192")
	}
	model := e.Model
	if model == "" {
		model = "gpt-4.1-mini"
	}
	base, err := chatEndpoint()
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(map[string]any{"model": model, "messages": []any{map[string]string{"role": "user", "content": prompt}}, "max_tokens": maxTokens, "stream": false})
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: noRedirect}
	if e.Client != nil {
		*client = *e.Client
		client.CheckRedirect = noRedirect
	}
	req, err := http.NewRequest("POST", base+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+e.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("chat completion returned HTTP %d", res.StatusCode)
	}
	var reply struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 1<<20))
	if err = dec.Decode(&reply); err != nil {
		return "", err
	}
	if len(reply.Choices) == 0 || strings.TrimSpace(reply.Choices[0].Message.Content) == "" {
		return "", errors.New("chat completion returned no text")
	}
	return reply.Choices[0].Message.Content, nil
}

func chatEndpoint() (string, error) {
	raw := strings.TrimRight(os.Getenv("OPENAI_CHAT_BASE_URL"), "/")
	if raw == "" {
		raw = "https://api.openai.com/v1"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", errors.New("OPENAI_CHAT_BASE_URL must be an API root without credentials, query or fragment")
	}
	if u.Scheme == "https" {
		return raw, nil
	}
	if u.Scheme == "http" && (strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback()) {
		return raw, nil
	}
	return "", errors.New("Chat Completions endpoint requires HTTPS, except local loopback providers")
}
