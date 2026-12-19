# Numantia 1.0 readiness

The development branch is for evaluation. The compatibility target covers [check v1](../schemas/check-v1.json), [policy v1](../schemas/policy-v1.json), the [plugin SDK](../sdk), the CI request and the command-line interface. Versioned packs have their own versions independent of the runner. A future breaking schema change needs a new version, migration instructions and a compatibility test using prior data.

| Surface | Regression check |
| --- | --- |
| CI | Send a positive PR number and a 40-character head SHA to `POST /api/v1/run` using a dedicated bearer credential. Check successful, blocked (422), unauthorized and changed-head cases. Treat every non-2xx as a failed CI job. |
| Policy | Preserve revision history, repository binding, parent digest, GitOps path and prior Rego package compatibility through an upgrade. Reject stale or incomplete evidence. |
| Review | Require complete evidence, enabled deterministic checks and a verified low-risk GitHub diff. Preserve previous blocks and approval reservations across restarts. Shadow findings must leave the decision unchanged. |
| Deployment | Keep the local-file default. Test the database mode with a disposable PostgreSQL 17 service. Retain the previous image and an independent pre-upgrade backup. |
| AI and plugins | Test model errors, costs, unknown verdicts, untrusted input and disabled drafts with test transports. Review provider data handling before enabling. |

## Before tagging

1. Run `./scripts/validate.sh` with `NUMANTIA_TEST_DATABASE_URL` set to a disposable database. Confirm PostgreSQL cases ran. Run the dashboard through setup, policy editing, import, feedback, SSO roles and sign-out.
2. Run the live read-only GitHub workflow against a dedicated fixture. On opt-in test repositories verify comment delivery, stale heads, final-head policy approvals, GitHub App permissions, and behavior on forks. Repeat supported comment cases on GitLab and Bitbucket.
3. Exercise an actual IdP and telemetry collector. Test the intended models against a labeled dataset, including provider outages, before adopting blocking checks.
4. Rehearse database backup, restore, failover under concurrent webhook delivery, interrupted external writes and rolling upgrades. Reconcile uncertain deliveries with the forge before retrying. Do not mix local and shared writers.
5. Validate Helm, Compose and CI examples on clean infrastructure, including both image architectures. Verify signed images, standalone assets and provenance from an isolated release rehearsal. Review dependencies and security findings. Record results and blockers before a stable release.

The catalog is self-hosted and curated in Git. A public community submission service and automated plugin installation are outside this preview. Keep policies and plugin credentials under operator control.
