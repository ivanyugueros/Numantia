package main

import "net/http"

// identityRoleAllowed is the central route authorization matrix for an
// authenticated interactive identity. CI and synchronization credentials
// continue to use their dedicated bearer-token paths.
func identityRoleAllowed(role, method, path string) bool {
	if role != "viewer" && role != "editor" && role != "admin" {
		return false
	}
	if role == "admin" {
		return true
	}
	if method == http.MethodGet {
		switch path {
		case "/api/v1/state", "/api/v1/policy":
			return true
		}
		return false
	}
	if role != "editor" || method != http.MethodPost {
		return false
	}
	switch path {
	case "/api/v1/checks", "/api/v1/policy", "/api/v1/rego/validate", "/api/v1/simulate", "/api/v1/feedback", "/api/v1/suggest":
		return true
	}
	return false
}
