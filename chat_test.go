package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestChatReviewHostedAndLocal(t *testing.T) {
	for _, tc := range []struct{ name, base string }{
		{"hosted", "https://api.example.test/v1"},
		{"local", "http://127.0.0.1:11434/v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OPENAI_CHAT_BASE_URL", tc.base)
			var calls int
			client := &http.Client{CheckRedirect: noRedirect, Transport: transport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "POST" || r.URL.String() != tc.base+"/chat/completions" || r.Header.Get("Authorization") != "Bearer test-secret" {
					t.Fatalf("unexpected request %s %s", r.Method, r.URL)
				}
				var body struct {
					Model    string                           `json:"model"`
					Max      int                              `json:"max_tokens"`
					Stream   bool                             `json:"stream"`
					Messages []struct{ Role, Content string } `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Model != "local-model" || body.Max != 256 || body.Stream || len(body.Messages) != 1 || body.Messages[0].Content != "review this" {
					t.Fatalf("unexpected payload %+v", body)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":" raw model answer "}}]}`))}, nil
			})}
			got, err := (Engine{Key: "test-secret", Model: "local-model", Client: client}).chatReview("review this", 256)
			if err != nil || got != " raw model answer " || calls != 1 {
				t.Fatalf("got %q, err %v, calls %d", got, err, calls)
			}
		})
	}
}

func TestChatReviewRejectsRedirect(t *testing.T) {
	t.Setenv("OPENAI_CHAT_BASE_URL", "https://chat.example/v1")
	calls := 0
	client := &http.Client{CheckRedirect: noRedirect, Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": []string{"https://evil.example/"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
	if _, err := (Engine{Key: "secret", Client: client}).chatReview("review", 10); err == nil || calls != 1 {
		t.Fatalf("err %v calls %d", err, calls)
	}
}

func TestChatEndpointSafety(t *testing.T) {
	for _, tc := range []struct {
		url string
		ok  bool
	}{
		{"https://api.openai.com/v1", true}, {"http://127.0.0.1:11434/v1", true}, {"http://localhost:11434/v1", true}, {"http://192.168.1.9/v1", false}, {"http://model.example/v1", false}, {"https://user:pass@api.example/v1", false}, {"https://api.example/v1?foo=x", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			t.Setenv("OPENAI_CHAT_BASE_URL", tc.url)
			_, err := chatEndpoint()
			if (err == nil) != tc.ok {
				t.Fatalf("endpoint error %v", err)
			}
		})
	}
}

func TestChatReviewRejectsBoundsAndFailures(t *testing.T) {
	t.Setenv("OPENAI_CHAT_BASE_URL", "https://api.example/v1")
	for _, tc := range []struct {
		key, prompt string
		max         int
	}{{"", "ok", 20}, {"x", " ", 20}, {"x", strings.Repeat("a", limit+1), 20}, {"x", "ok", 0}, {"x", "ok", 8193}} {
		if _, err := (Engine{Key: tc.key}).chatReview(tc.prompt, tc.max); err == nil {
			t.Error("expected argument error")
		}
	}
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[]}`))}, nil
	})}
	if _, err := (Engine{Key: "x", Client: client}).chatReview("ok", 20); err == nil {
		t.Fatal("accepted empty completion")
	}
}
