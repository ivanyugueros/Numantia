package main

import "testing"

func TestIdentityRoleAuthorization(t *testing.T) {
	for _, c := range []struct {
		role, method, path string
		allowed            bool
	}{
		{"viewer", "GET", "/api/v1/state", true},
		{"viewer", "POST", "/api/v1/checks", false},
		{"viewer", "GET", "/api/v1/compliance", false},
		{"editor", "POST", "/api/v1/checks", true},
		{"editor", "POST", "/api/v1/run", false},
		{"editor", "POST", "/api/v1/github/verify", false},
		{"admin", "POST", "/api/v1/github/verify", true},
		{"unknown", "GET", "/api/v1/state", false},
	} {
		if got := identityRoleAllowed(c.role, c.method, c.path); got != c.allowed {
			t.Errorf("%s %s %s: got %v", c.role, c.method, c.path, got)
		}
	}
}
