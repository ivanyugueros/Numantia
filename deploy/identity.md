# OpenID Connect access

Configure `REPOSITORY` and `RUN_TOKEN` or `INSTALLATION_FILE` before enabling OIDC. The first-run wizard requires the admin token and cannot initialize an OIDC deployment.

Set `OIDC_ISSUER` to your provider's HTTPS issuer, `OIDC_ORIGIN` to the external HTTPS console origin, and set `OIDC_CLIENT_ID` and `OIDC_CLIENT_SECRET` from a private secret manager. Register `https://YOUR-ORIGIN/auth/callback` as the callback URL. Configure `OIDC_SUBJECT_ROLES` as a JSON object mapping stable provider subject IDs to `viewer`, `editor` or `admin`, for example `{"subject-id":"viewer"}`. Subject values are issuer-specific. Unknown subjects are denied.

Viewers can inspect checks and repository policy. Editors can also edit checks, propose or apply policies, simulate and record feedback. Administrators can perform all console operations. These roles apply to every configured repository. Treat repository membership and provider account lifecycle accordingly. Separate CI and policy synchronization bearer tokens continue to work independently. The administrator bearer token remains an emergency administrative credential and must be kept private.

The OIDC flow uses discovery, verified ID tokens, PKCE, nonce and short-lived single-use state. Sessions are held in memory and disappear when the service restarts. Session expiration is limited to the ID token expiration or eight hours, whichever is earlier. Restart after changing subject roles or revoking a user's access. Sign-out removes the local session and does not sign out of the identity provider. TLS is required for the secure cookies. Mutating requests use a session-specific CSRF token and must carry the configured origin.

Provide a reverse proxy with HTTPS and restrict access to the console. Keep OIDC credentials and the entire state volume private. Native OIDC does not restrict individual users to particular repositories and does not support distributed sessions. Deploy a single runner instance.
