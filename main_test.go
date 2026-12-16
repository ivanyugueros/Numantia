package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestEval(t *testing.T) {
	for _, tc := range []struct {
		input string
		pass  bool
	}{
		{`[{"name":"a","output":"ok","exact":"ok","contains":["o"],"forbidden":["x"]}]`, true},
		{`[{"name":"a","output":"ok","exact":"OK"}]`, false},
		{`[{"name":"a","output":"ok","contains":["x"]}]`, false},
		{`[{"name":"a","output":"ok","forbidden":["ok"]}]`, false},
		{`[{"name":"a","output":"ok"}]`, false},
		{`[{"name":"a","output":"ok","exact":"ok","typo":1}]`, false},
		{`[]`, false},
	} {
		if (evaluate(strings.NewReader(tc.input)) == nil) != tc.pass {
			t.Error(tc.input)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestReview(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer test" || !strings.Contains(string(body), `"input":"patch"`) {
			t.Fatal("bad request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":"completed","output":[{"content":[{"type":"output_text","text":"finding"}]}]}`))}, nil
	})}
	if _, err := review(client, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := review(client, "test", "", strings.NewReader(strings.Repeat("x", limit+1))); err == nil {
		t.Fatal("oversize accepted")
	}
	got, err := review(client, "test", "", strings.NewReader("patch"))
	if err != nil || got != "finding" || calls != 1 {
		t.Fatal(got, err, calls)
	}
}
