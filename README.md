<p align="center">
  <img src="docs/assets/banner.svg" width="100%" alt="Numantia — self-hosted pull request reviews">
</p>

<p align="center">
  <a href="https://github.com/ivanyugueros/Numantia/actions/workflows/pr.yml"><img alt="Build and test status" src="https://github.com/ivanyugueros/Numantia/actions/workflows/pr.yml/badge.svg?branch=main"></a>
  <a href="go.mod"><img alt="Go 1.26 or newer" src="https://img.shields.io/badge/Go-1.26%2B-087e97?logo=go&amp;logoColor=white"></a>
  <a href="deploy/README.md"><img alt="Docker and Kubernetes" src="https://img.shields.io/badge/Docker-Kubernetes-315fc2?logo=docker&amp;logoColor=white"></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/badge/license-MIT-147655"></a>
</p>

<p align="center">
  <a href="#start-the-web-console"><strong>Quick start</strong></a> ·
  <a href="deploy/README.md">Deploy</a> ·
  <a href="GOVERNANCE.md">Manage policies</a> ·
  <a href="#roadmap">Roadmap</a> ·
  <a href="schemas/check-v1.json">JSON Schema</a> ·
  <a href="https://github.com/ivanyugueros/Numantia/actions/workflows/pr.yml">Download builds</a>
</p>

**Numantia** (formerly Keep It Safe) reviews GitHub pull requests on your infrastructure. Define rules in a dashboard or Git, add optional AI checks, and get one review showing what passed, what was flagged, and why.

![Numantia dashboard showing four checks and manual approval for an example repository](docs/assets/dashboard.png)

## Native GitHub reviews

[Register a GitHub App](deploy/native.md) to start reviews with signed webhooks and publish GitHub Checks with inline annotations. Choose a dashboard template for security, infrastructure, engineering or AI. Deploy with [Helm or Terraform](deploy/README.md#helm-and-terraform), or use the [GitHub Action](action.yml) or [CircleCI inline orb](integrations/circleci.yml) for CI-triggered reviews.

## Review dashboard changes in Git

Choose **local**, **per-repository GitOps** or **centralized GitOps**. In Git modes, dashboard edits open pull requests with simulation results. The runner activates policies from the protected branch after merge. [Configure policy storage and approval rules](deploy/gitops.md).

## Policy decisions with Open Policy Agent

Numantia embeds [OPA](https://www.openpolicyagent.org/) in the Go binary. AI and plugins provide evidence. A [Rego v1 policy](policies/gate.rego) decides whether to block, request human review or approve. Existing JSON checks work without migration. No separate OPA server is required.

To try a rule, select **New check → OPA / Rego**, validate the starter module and save it disabled. Enable it in a simulation draft first. See the [Rego guide](policies/README.md) for the input contract, YAML, signed bundles and tests.

## What you can do

| | Capability | Example |
|:--:|:--|:--|
| <img src="docs/assets/rules.svg" alt="" width="32"> | **Deterministic checks** | Flag protected paths, large diffs or debug statements before merge. |
| <img src="docs/assets/spark.svg" alt="" width="32"> | **AI review** | Ask a model to identify regressions, rate its findings and compare repeat verdicts. |
| <img src="docs/assets/policy.svg" alt="" width="32"> | **Policy as code** | Share rules across repositories and test a draft against closed PRs. |
| <img src="docs/assets/risk.svg" alt="" width="32"> | **Risk scoring** | Weight ownership and file changes. Opt in to automatic approval for small documentation edits. |
| <img src="docs/assets/plugin.svg" alt="" width="32"> | **Custom plugins** | Add your own HTTPS check with the [Go SDK](sdk/plugin.go) or [Python example](examples/plugin.py). |

See the [operator guide](GOVERNANCE.md) for rule inheritance, exceptions, compliance reporting and migration from PR Runner.

## Choose your environment

| Target | Getting started |
| --- | --- |
| Laptop or Docker host | [Docker Compose](#start-the-web-console) |
| Native executable or Linux VM | [Go binary and systemd](deploy/README.md#native-binary-or-vm) |
| Private registry, ECS or Nomad | [AMD64 and ARM64 images](deploy/README.md#container-platform) |
| Kubernetes | [Deployment, persistent storage and internal service](deploy/kubernetes.yaml) |

Use your own infrastructure, GitHub.com or GitHub Enterprise Server, and optionally a compatible Responses API endpoint. [Configure your environment](deploy/README.md#configure-once). CI triggers reviews over HTTPS independently of where you host the service.

## Start the web console

### Run a prebuilt Docker image

Run Numantia directly from the public GitHub Container Registry. Docker selects the image for your CPU. No GitHub login or Go installation is required.

```sh
export ADMIN_TOKEN="$(openssl rand -hex 32)"
docker run -d --name numantia --restart unless-stopped \
  -p 127.0.0.1:3000:3000 -v numantia-data:/data \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  -e ADMIN_TOKEN ghcr.io/ivanyugueros/numantia:v0.3.1
```

Open [the console](http://127.0.0.1:3000). Use `printf '%s\n' "$ADMIN_TOKEN"` in a private terminal to get your sign-in token and store it in a password manager. Enter your repository and branch, save the CI token, then [connect CI](#connect-ci). For live reviews, configure a [GitHub App](deploy/github-app.md) or pass a dedicated bot token with `-e GITHUB_TOKEN` when creating the container. To enable AI checks, also pass `-e OPENAI_API_KEY` from your environment.

### Docker Compose and offline installs

Download [the public release](https://github.com/ivanyugueros/Numantia/releases/tag/v0.3.1) without a registry account. In an empty directory on Linux with Docker Compose, curl and OpenSSL, run the following. Choose `arm64` for ARM servers and Apple Silicon.

```sh
set -eu
arch=amd64
url=https://github.com/ivanyugueros/Numantia/releases/download/v0.3.1
archive=numantia-linux-$arch.tar.gz
for file in "$archive" SHA256SUMS compose.yaml; do
  curl -fsSLO "$url/$file"
done
sha256sum --check --ignore-missing SHA256SUMS
docker load -i "$archive"
umask 077
printf 'ADMIN_TOKEN=%s\nNUMANTIA_IMAGE=numantia:v0.3.1-%s\n' "$(openssl rand -hex 32)" "$arch" > .env
docker compose up -d
```

Open [the console](http://127.0.0.1:3000), sign in with the admin token from `.env` and enter your repository and base branch. Save the generated **RUN_TOKEN** in CI and download the workflow. Only the admin sees this token during setup. Keep the data volume private. It holds the repository binding and CI token in `/data/state.json.setup`. Back up this file alongside the state. Keep the same volume when upgrading.

To post reviews, [connect a GitHub App](deploy/github-app.md) or add a dedicated `GITHUB_TOKEN` to `.env` and run `docker compose up -d` again. [Connect CI](#connect-ci) over HTTPS. Localhost is only reachable on your own machine. Automatic approval and AI checks are opt-in.

**Registry users** can set `NUMANTIA_IMAGE=ghcr.io/ivanyugueros/numantia:v0.3.1` to pull directly. The [publish workflow](.github/workflows/image.yml) builds Linux amd64 and arm64 for main (`latest`), release tags and commit SHAs. Pin a digest for production. Release archives also work offline after download.

### Build from source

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

For a native installation, use Go 1.26 or newer. Export the variables from your environment manager and run `go run . serve`. The process defaults to loopback port 3000 and `data/state.json`. Override with `LISTEN` and `STATE_FILE`.

## Connect CI

GitHub Actions, CircleCI or any HTTPS client sends the PR number and head commit. Numantia reads the patch from GitHub and posts a review against that commit. It never checks out or executes submitted code. Keep builds and tests in isolated CI jobs.

Expose the service through an HTTPS reverse proxy reachable from your CI workers. Limit external access to POST /api/v1/run, keep the console on a private network, rate-limit requests and allow time for model calls. Configure `RUNNER_URL` as the HTTPS origin without a trailing slash and `RUN_TOKEN` as a masked CI secret. CI needs neither the GitHub bot token nor the OpenAI key.

| Provider | Setup |
| --- | --- |
| GitHub Actions | Copy [the workflow](integrations/github.yml) to `.github/workflows/review.yml` in the target repository. Set the Actions variable and secret above. In this repository the workflow is preinstalled and skips until the URL is configured. |
| CircleCI | Merge [the example](integrations/circleci.yml) into `.circleci/config.yml`. Use a restricted `numantia` context in trusted PR pipelines only. Supply `PR_NUMBER` when the integration omits PR metadata. |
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
| rego | An isolated Rego v1 module returns a denial or false allow |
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

## Continuous evaluation

[GitHub Actions](.github/workflows/pr.yml) runs formatting checks, Go vet, race tests and recorded output evaluations on pull requests, pushes to main and daily at 03:17 UTC. Use **Run workflow** for a manual check. The scheduled job has read-only repository permissions and does not publish releases.

Contributors can use the [review skill](.agents/skills/numantia-review/SKILL.md) and [release skill](.agents/skills/numantia-release/SKILL.md) to check policy safety, compatibility and distribution. The [local validation command](scripts/validate.sh) runs the same checks without GitHub credentials.

## Roadmap

**Next up is v0.4.0**, focused on access control, reliability and release security. Our adoption goal is to get a first pull request reviewed within five minutes of installation.

### Released

| Version | What shipped |
| --- | --- |
| [v0.3.1](https://github.com/ivanyugueros/Numantia/releases/tag/v0.3.1) | Numantia branding, CLI, container and chart. [Upgrade from Keep It Safe](deploy/upgrade.md). |
| [v0.3.0](https://github.com/ivanyugueros/Numantia/releases/tag/v0.3.0) | GitHub App registration, signed webhooks, GitHub Checks with inline annotations, policy templates, Helm, Terraform, a GitHub Action and a CircleCI inline orb. |
| [v0.2.0](https://github.com/ivanyugueros/Numantia/releases/tag/v0.2.0) | Dashboard edits can open policy PRs in each project or a central repository. The runner syncs policies after merge. |
| [v0.1.0](https://github.com/ivanyugueros/Numantia/releases/tag/v0.1.0) | Self-hosted Go runner, dashboard, deterministic and optional AI checks, OPA policies, Docker images and CI integrations. |

### Planned milestones

Scope and sequencing may change as we learn from deployments.

| Milestone | Goals |
| --- | --- |
| **v0.4.0 · Governance and security** | Add OIDC single sign-on, role-based access and mandatory policy approvals. Support PostgreSQL, distributed workers and high availability. Add Prometheus metrics, OpenTelemetry, signed images, software bills of materials and build attestations. |
| **v0.5.0 · AI review quality** | Support more providers and local models, use repository context, suggest policies and track false positives. Set cost and token limits and test rules in shadow mode without affecting approvals. |
| **v0.6.0 · Community and integrations** | Publish versioned policy packs, a community policy registry, a plugin marketplace and a documentation site. Extend reviews to GitLab and Bitbucket. |
| **v1.0.0 · Stable release** | Deliver a production-ready release with stable policy and integration interfaces. |

### Try the 1.0 development preview

Build this checkout with `docker build -t numantia:preview .`. To start with a fresh, isolated volume, create a private `deploy/.env` from [.env.example](.env.example), supply distinct random admin and run tokens and configure a test repository. Run the following from the repository root.

```sh
NUMANTIA_IMAGE=numantia:preview docker compose -p numantia-preview \
  -f deploy/compose.image.yaml --env-file deploy/.env up -d
```

Open [the dashboard](http://127.0.0.1:3000/) or browse [the included catalog](http://127.0.0.1:3000/docs/). Leave automatic approval off for initial trials. The public v0.3.1 image predates these features.

| Capability | Preview behavior |
| --- | --- |
| [OIDC and roles](deploy/identity.md) · [Policy approvals](deploy/approval.md) | Viewer, editor and administrator sessions. Optional independent approval of Git-backed changes. |
| [Shared storage](deploy/postgres.md) · [Telemetry](deploy/telemetry.md) | PostgreSQL coordination, durable webhook queue, Prometheus and OTLP. Single-process OIDC sessions. |
| [Model configuration](deploy/ai.md) | Responses and compatible Chat Completions, operator context, budget estimates, disabled suggestions and shadow findings. |
| [Pack and plugin catalog](deploy/catalog.md) | Self-hosted site, versioned starter policies and a reference plugin. Operators control installation. |
| [GitLab and Bitbucket](deploy/forges.md) | CI-triggered comments on supported text modifications. Automatic approval remains GitHub-only. |
| [Release verification](deploy/supply-chain.md) | Signing, provenance and SBOM workflow awaiting a live release rehearsal. |

See the [compatibility and release checklist](docs/readiness.md) for what still needs verification before a 1.0 tag.
