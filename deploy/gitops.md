# Dashboard policy pull requests

Choose one storage mode per runner installation. Local mode works without Git write credentials. Use GitOps for team deployments where changes need independent review.

| POLICY_MODE | Destination | Activation |
| --- | --- | --- |
| `local` (default) | Persistent runner state | Save immediately |
| `gitops` | `.keep-it-safe/policy.json` in each managed repository | Sync from that project's configured base branch |
| `central` | `.keep-it-safe/repositories/OWNER/REPO/policy.json` in POLICY_REPOSITORY | Sync from POLICY_BRANCH, default main |

Each file is one [v1 JSON snapshot](../schemas/policy-v1.json) with checks, inline Rego, risk weights and a parent digest. This keeps policy changes atomic. The central repository can hold separate policies for every project in [an installation](../GOVERNANCE.md). Organization rules, signed bundles, exceptions, plugins, credentials and automatic approval settings remain operator-controlled. Review history, audit records, the approval ledger and a validated policy cache still require a persistent volume.

## Configure GitHub

1. Choose the policy repository and create its base branch. Protect that branch with a GitHub ruleset requiring pull requests, code owner approval and dismissal of stale approvals. Disallow force pushes and bypasses, including for the writer. For example, put `/.keep-it-safe/ @your-org/security` in `.github/CODEOWNERS`. The runner trusts the branch contents. **GitHub enforces human approval**. Direct pushes could change active policy if the branch is unprotected.
2. Create a dedicated fine-grained GitHub token restricted to the destination repositories with **Contents** and **Pull requests** set to read and write. Keep the existing review App or bot separate. Use a private central repository for confidential rules. Policy files include prompts and code and are visible to repository readers. Never embed credentials in rules.
3. Back up the data volume. Set these values in the runner's secret manager or private Compose `.env`. Leave the last two variables out for per-repository `gitops` mode.

```dotenv
POLICY_MODE=central
POLICY_GITHUB_TOKEN=replace-with-policy-writer-token
POLICY_REPOSITORY=your-org/review-policies
POLICY_BRANCH=main
```

With the [image Compose file](compose.image.yaml), run `docker compose up -d`. For Enterprise Server configure both GITHUB_API_URL and GITHUB_SERVER_URL. Never put the writer token into CI or a dashboard form.

## Initialize and review

- Sign in and check the destination shown under **Checks**. For a new file, open **Policy & simulation → Open policy PR** with the existing snapshot. Alternatively edit a check and choose **Open policy PR**. The first PR contains the whole repository policy. **Initialize before making the runner a required status check.** Reviews return HTTP 503 until the first policy is available.
- Follow **View pull request**. Each proposal gets a separate branch. The PR contains synthetic simulation results for a documentation edit and an infrastructure edit. The preview excludes AI and external plugins. Use **Simulate draft** to exercise those against actual PRs before proposing. GitHub reviewers should inspect the final diff, including later commits.
- After human review and merge, the runner syncs at startup, every minute and before each review. Select **Sync now** for an immediate fetch. Use **Refresh data** to reload the console. Closing a PR without merging leaves the active policy unchanged. The runner never merges proposals.
- Keep one outstanding policy change per project. Edit the latest exported snapshot, preserve its parent and increment each changed check's revision by one. Disable a rule through a new revision. For rollback, copy earlier rule values into a new revision and propose another PR. Every snapshot must fit within 1 MiB.
- A fresh volume can initialize from an existing versioned Git snapshot. Subsequent changes must match the active parent and revisions. If a stale edit, skipped revision, invalid document, repository outage or deletion prevents synchronization, reviews stop. Restore the last accepted snapshot or rebase your intended edits on the dashboard export and merge the correction. Retain the volume to preserve prior decisions.

In Git modes, admin POSTs to `/api/v1/checks` and `/api/v1/policy` return a `pullRequest` URL. Admin POST `/api/v1/git/sync` fetches the configured branch. Legacy sync-token writes are disabled to prevent bypassing Git review. Use the existing CI push-based policy importer only in local mode.
