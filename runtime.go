package main

import (
	"context"
	"errors"
	"net/http"
	"os"
)

// Only explicit repository installations can use distributed workers or SSO.
// The setup wizard is local and is always authenticated by the operator.
func runtimeHandler() (http.Handler, func(), error) {
	if os.Getenv("NUMANTIA_REQUIRE_POSTGRES") == "true" && os.Getenv("DATABASE_URL") == "" {
		return nil, nil, errors.New("missing required DATABASE_URL")
	}
	if os.Getenv("REPOSITORY") == "" && os.Getenv("INSTALLATION_FILE") == "" && (os.Getenv("DATABASE_URL") != "" || os.Getenv("OIDC_ISSUER") != "") {
		return nil, nil, errors.New("set REPOSITORY and RUN_TOKEN or INSTALLATION_FILE before enabling OIDC or PostgreSQL")
	}
	if os.Getenv("FORGE_PROVIDER") != "" && os.Getenv("REPOSITORY") == "" && os.Getenv("INSTALLATION_FILE") == "" {
		return nil, nil, errors.New("configure the forge repository explicitly")
	}
	mt := os.Getenv("METRICS_TOKEN")
	if mt != "" && (len(mt) < 24 || mt == os.Getenv("ADMIN_TOKEN") || mt == os.Getenv("RUN_TOKEN")) {
		return nil, nil, errors.New("set a separate METRICS_TOKEN of at least 24 characters")
	}
	service, err := newService()
	if err != nil {
		return nil, nil, err
	}
	service, err = newIdentity(service, os.Getenv("ADMIN_TOKEN"))
	if err != nil {
		return nil, nil, err
	}
	tel, err := newTelemetry()
	if err != nil {
		return nil, nil, err
	}
	return tel.wrap(service, mt), func() { _ = tel.shutdown(context.Background()) }, nil
}

func (t *telemetry) wrap(next http.Handler, token string) http.Handler {
	metrics := t.handler()
	return t.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" || token == "" {
			next.ServeHTTP(w, r)
			return
		}
		if !authorized(r, token) {
			http.Error(w, "Unauthorized", 401)
			return
		}
		metrics.ServeHTTP(w, r)
	}))
}
