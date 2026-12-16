# Keep It Safe

[Governance guide](GOVERNANCE.md) · [MIT licensed](LICENSE) · [Deployment guide](deploy/README.md) · [Check schema](schemas/check-v1.json)

Run deterministic guardrails and optional AI checks against GitHub pull requests. Create policies in the web console, trigger reviews from CI, and see every enabled check in one commit-specific GitHub review.

```text
GitHub Actions / CircleCI / other CI  ── PR number + head SHA ──▶ Go service
Browser  ── versioned policies ─────────────────────────────────▶     │
                    GitHub review ◀── results and decision ─────────┤
                    OpenAI API    ◀── patches for enabled AI rules ─┘
```

The service reads the PR from GitHub. It never checks out or executes submitted code. Keep builds, tests and arbitrary commands in isolated CI jobs. One installation can manage multiple GitHub repositories with separate credentials, inherited organization rules and independent review histories.

## What you can do

- Manage multiple repositories from one console and inherit organization rules with expiring exceptions.
- Review versioned policies in Git, simulate drafts against historical PRs and configure risk weights for components and owners.
- Add language-independent HTTPS checks with the [Go SDK](sdk/plugin.go) or [Python example](examples/plugin.py).
- Rate AI flags, compare repeat verdicts and model changes, inspect risk history and export a compliance report.

See the [operator guide](GOVERNANCE.md) for setup, API contracts and migration from PR Runner.

## Choose your environment

| Target | Getting started |
| --- | --- |
| Laptop or Docker host | [Docker Compose](#start-the-web-console) |
| Native executable or Linux VM | [Go binary and systemd](deploy/README.md#native-binary-or-vm) |
| Private registry, ECS or Nomad | [AMD64 and ARM64 images](deploy/README.md#container-platform) |
| Kubernetes | [Deployment, persistent storage and internal service](deploy/kubernetes.yaml) |

Use your own infrastructure, GitHub.com or GitHub Enterprise Server, and optionally a compatible Responses API endpoint. [Configure your environment](deploy/README.md#configure-once). CI triggers reviews over HTTPS independently of where you host the service.

## Start the web console

Install Docker with Compose. From the repository root, create a local configuration with two different tokens. Keep the admin token out of CI.

```sh
umask 077
cp .env.example .env
sed -i.bak "s/^ADMIN_TOKEN=.*/ADMIN_TOKEN=$(openssl rand -hex 32)/;s/^RUN_TOKEN=.*/RUN_TOKEN=$(openssl rand -hex 32)/" .env
```

Set `REPOSITORY` in `.env` to the exact GitHub owner/name. For reviews, set `GITHUB_TOKEN` to a dedicated bot token scoped to that repository with pull requests read/write and contents read. The bot cannot approve its own PRs. Leave model credentials empty for deterministic use.

```sh
docker compose up -d --build
curl -fsS http://127.0.0.1:3000/healthz
```

Open [the console](http://127.0.0.1:3000) and enter `ADMIN_TOKEN`. Select **New check**, choose a type, write a rule and save. Select an existing check to edit it, disable it or inspect earlier revisions. **Run history** shows the last 100 posted reviews. Refresh after a CI run. The browser keeps the token in memory until reload or sign-out.

For a native installation, use Go 1.23 or newer. Export the variables from your environment manager and run `go run . serve`. The process defaults to loopback port 3000 and `data/state.json`. Override with `LISTEN` and `STATE_FILE`.

## Connect CI

Expose the service through an HTTPS reverse proxy reachable from your CI workers. Limit external access to POST /api/v1/run, keep the console on a private network, rate-limit requests and allow time for model calls. Configure `RUNNER_URL` as the HTTPS origin without a trailing slash and `RUN_TOKEN` as a masked CI secret. CI needs neither the GitHub bot token nor the OpenAI key.

| Provider | Setup |
| --- | --- |
| GitHub Actions | Copy [the workflow](integrations/github.yml) to `.github/workflows/review.yml` in the target repository. Set the Actions variable and secret above. In this repository the workflow is preinstalled and skips until the URL is configured. |
| CircleCI | Merge [the example](integrations/circleci.yml) into `.circleci/config.yml`. Use a restricted `keep-it-safe` context in trusted PR pipelines only. Supply `PR_NUMBER` when the integration omits PR metadata. |
| Other CI | Run [run.sh](integrations/run.sh) from a trusted copy with `PR_NUMBER`, `PR_SHA`, `RUNNER_URL` and `RUN_TOKEN`. Requires POSIX sh and curl 7.76+. |

Use the PR head SHA, never the temporary merge commit. The GitHub trigger uses the base workflow with no checkout. Do not execute PR code in a job carrying secrets. Fork PRs can trigger reviews and model costs. Restrict triggers or require maintainer approval when necessary.

A direct trigger posts a real review. Example for an open PR using its actual SHA in the environment:

```sh
PR_NUMBER=42 PR_SHA="$HEAD_SHA" ./integrations/run.sh
```

The service accepts `POST /api/v1/run` with a bearer run token and JSON containing `number` (integer) and `sha` (40 lowercase hex digits). HTTP 200 means checks passed, including changes requiring human review. HTTP 422 means a guardrail flagged the change or a check could not run. HTTP 409 means another operation is in progress. A stale SHA or GitHub delivery failure fails the job. Inspect the PR before retrying because each successful delivery creates a review.

## Policies and risk

Every check conforms to [JSON Schema v1](schemas/check-v1.json), also available at `/schemas/check-v1.json`. The server validates the schema and compiles Go regular expressions on save. A stable ID starts at revision 1. Each edit appends the next revision, and stale edits fail with HTTP 409. Disabled checks remain in history.

```json
{
  "apiVersion": "v1",
  "id": "migration-review",
  "revision": 1,
  "name": "Review database migrations",
  "kind": "path",
  "enabled": true,
  "rule": "^db/migrations/"
}
```

| Kind | What triggers a finding |
| --- | --- |
| lines | Additions plus deletions exceed the integer in the rule |
| path | A Go regular expression matches the old or current path |
| added | A Go regular expression matches an added line without its diff prefix |
| plugin | A registered HTTPS plugin returns a flag |
| ai | A configured model evaluates the written policy and returns a flag with evidence |

To use AI, set `OPENAI_API_KEY`, optionally set `OPENAI_MODEL`, recreate the container and enable an AI check in the console. Enabled AI checks send file paths and patches, including removed text, to the configured model endpoint (OpenAI by default). Review usage costs and data permissions first. Findings appear on the PR and may contain sensitive details. Model text is untrusted. Missing credentials, uncertain results, malformed responses and inputs beyond 60,000 serialized bytes fail the check. The runner requires at least one enabled deterministic check.

**Automatic approval defaults to off.** Set `AUTO_APPROVE=true` only after testing your policies. The runner submits an APPROVE review only when every enabled check passes and all these conditions hold.

- The configured risk score stays at or below the low-risk threshold.
- The PR is open, ready for review, from the same repository and targets `BASE_BRANCH` (default main).
- At most 30 added plus deleted lines affect up to three existing regular, non-executable Markdown files named README.md at the root or under docs/ with simple path names.
- The GitHub file list and raw diff agree, and the head and base are unchanged at the final read.

A flag blocks future automatic approval for the same PR and head SHA, even if a model later changes its verdict. A later pass still returns HTTP 422 for a previously flagged head. New commits are evaluated independently. Approval attempts are recorded before delivery so retries cannot issue duplicate approvals. Check GitHub manually after a delivery timeout. On upgrade, the ledger imports decisions from available review history. Older decisions outside that history cannot be recovered.

Other changes receive a COMMENT review. Binary, truncated or missing patches and PRs over 100 files fail closed. Reviews reference the evaluated commit. GitHub can receive another push between the final read and review submission. Enable dismissal of stale approvals and require independent CI checks in branch protection. This service does not merge PRs, inspect unrelated CI jobs, revoke earlier approvals or replace human review for sensitive repositories.

## Operate and extend

Run one replica with a durable volume and back up the state file. The service serializes runs and edits within each repository and stores revision history and review summaries in an atomically replaced JSON file. Use distinct CI credentials per repository. For concurrent workers, first replace the file store and process lock with transactional storage and a queue.

The admin API exposes `GET /api/v1/state` and `POST /api/v1/checks` with a bearer admin token. Post one check object as shown above. Seed new installations with [defaults.json](defaults.json). To add a check kind, update the schema, implement its case in [checks.go](checks.go), add the editor option and tests. Introduce a new schema version for incompatible contracts and retain a validator for stored versions.

```sh
go vet ./...
go test -race ./...
go run . eval < evals/cases.json
```

The standalone eval command tests recorded outputs with exact, required and forbidden text assertions. Replace the included examples with application outputs. The separate `go run . review < changes.diff` command provides a local free-text model review and does not post to GitHub.
