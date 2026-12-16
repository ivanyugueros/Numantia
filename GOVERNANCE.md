# Numantia operator guide

See [dashboard policy pull requests](deploy/gitops.md) for per-repository and centralized GitOps. The direct policy import and sync-token write instructions below apply to local mode.

## Upgrade an existing installation

See the [Numantia upgrade guide](deploy/upgrade.md) for existing policy paths, deployment names and GitHub branch protection.

Stop the old writer and back up the full state directory first. The new executable is `numantia`. Single-repository mode still uses REPOSITORY, RUN_TOKEN, STATE_FILE and the existing state format. Keep the same data directory and Compose project name. If upgrading an existing systemd or Kubernetes deployment, update the executable or image in your existing definition and preserve your state path, claim, service identity and secrets. The newly named templates are for fresh installs. Do not start a second writer on the same storage. Use the Go module path `github.com/ivanyugueros/Numantia` for new development. Existing tagged releases retain their original module declarations.

## Manage multiple repositories

Copy [examples/installation.json](examples/installation.json) to a trusted location. Set INSTALLATION_FILE to its path in the service. In Compose, mount it read-only and use the container path. For example, add this override to compose.override.yaml.

```yaml
services:
  runner:
    environment:
      INSTALLATION_FILE: /config/installation.json
    volumes:
      - ./installation.json:/config/installation.json:ro
```

Replace the example repositories and owner names. Remove the plugins section if unused. The file names environment variables, so keep credentials in your secret manager. Supply distinct randomly generated values of at least 24 characters for ADMIN_TOKEN, each runTokenEnv and each optional syncTokenEnv. The sample references RUN_TOKEN, BACKEND_RUN_TOKEN, SYNC_TOKEN and PLUGIN_TOKEN. Use githubTokenEnv for a per-repository bot credential or supply a shared GITHUB_TOKEN scoped to the managed repositories.

- **Admin** can switch repositories, edit policy, run simulations and download organization reports. This token has installation-wide access. Keep the dashboard private.
- **Run** can only trigger its assigned repository through POST /api/v1/run. Use the same CI templates with the corresponding value stored as RUN_TOKEN in each repository.
- **Sync** can only export and update the assigned repository's local checks and risk configuration. Treat it as a privileged deployment credential.

With INSTALLATION_FILE enabled, set branch and autoApprove per repository. They default to main and false. The repository matching REPOSITORY keeps STATE_FILE. Other repositories store their files in repositories/OWNER/NAME/state.json beside that file. Keep this mapping stable across restarts. One process can handle different repositories concurrently. Operations for a given repository serialize and conflicting requests return 409. Maintain a single application replica.

### Organization rules

The organizations map is keyed by GitHub owner. Each inherited check uses the [check schema](schemas/check-v1.json) with an ID starting with org-. Local policies cannot replace these rules. Operators manage inherited rules in the trusted installation file and restart after changes. Increment rule revisions when changing their meaning. Exceptions identify an inherited rule, a reason and a UTC expiry timestamp. The sample exception is already expired. The server reevaluates expiry when starting each review. An exception never removes a recorded flag from an earlier review.

## Manage policy in Git

Open **Policy & simulation** and download the current repository snapshot. Store it at .numantia/policy.json in a protected repository. The [policy schema](schemas/policy-v1.json) covers the entire document. Organization rules are applied separately and remain read-only.

1. Export a fresh snapshot before editing. Increment the revision of each changed check. New IDs start at revision 1. Disable old checks explicitly. Keep the parent hash unchanged.
2. Test the draft against historical PRs and submit the file through your normal Git review process.
3. Copy [integrations/policy.yml](integrations/policy.yml) to the target repository's .github/workflows directory. Configure RUNNER_URL and SYNC_TOKEN in a protected policy-admin environment. Require deployment approval and restrict it to your trusted default branch. The workflow applies policy on a push affecting that file on main.
4. Dashboard edits apply locally. To record them in Git, export the latest snapshot and commit it for review. The dashboard never pushes to your repository. An identical snapshot can be reapplied safely. A stale change is rejected. Re-export and reconcile before retrying.

For a manual GitHub export in a private repository, install [export-policy.yml](integrations/export-policy.yml) with the same environment. The resulting artifact contains your policy and is visible to repository readers. For other CI systems use a trusted copy of the sync script with a repository-specific token. Limit network access to the policy route to trusted administrators and deployment workers.

```sh
./integrations/policy.sh export > policy.json
# After review and merge
./integrations/policy.sh apply policy.json
```

Admin API clients select a repository with the X-Repository header. A sync token automatically selects its assigned repository. Both GET and POST /api/v1/policy return the current snapshot.

### Rego and YAML

The [embedded OPA guide](policies/README.md) explains how to add Rego checks to a policy snapshot, enforce a signed rule on every repository, and test decisions. The policy API accepts JSON or a single YAML document with Content-Type application/yaml. The sync script detects .yaml and .yml paths. The example GitHub workflow, browser draft and exports use JSON.

## Score and simulate changes

The risk section of a snapshot accepts weights from 0 to 100. This example adds points when billing files change and when the PR author is outside the configured owners.

```json
{
  "maxLow": 35,
  "perLine": 1,
  "perFile": 3,
  "aiFlag": 50,
  "components": [
    {"pattern":"^billing/","owners":["alex","sam"],"points":15,"nonOwner":20}
  ]
}
```

The score adds perLine times additions and deletions, perFile times changed files, each matching component once, and aiFlag for each AI flag. Component matching includes previous paths. Owners are explicit GitHub logins, with case-insensitive comparison. The score is capped at 100. Errors score 100. A score at or below maxLow is only one prerequisite for approval. A flag, missing check, or failure of the fixed documentation-only restrictions always prevents approval.

In **Policy & simulation**, edit a draft and enter one to ten comma-separated GitHub PR numbers. The server reads current GitHub snapshots of open or closed PRs and evaluates the candidate as if open. Eligible describes a candidate satisfying the policy and risk restrictions, independent of the approval switch and previous decisions. Historical patches or deleted fork metadata may be unavailable. Simulation does not reconstruct earlier Git states, publish a review, change the ledger, or save the policy. It calls configured models and plugins, which can incur costs and receive private patch contents. API clients POST /api/v1/simulate with numbers and policy.

## Add a check plugin

Register a trusted HTTPS endpoint and tokenEnv under plugins, then use **New check → External plugin**. Enter the registration name as the rule. Only registered endpoints can be selected. Plugins are shared across the installation. Grant access only to endpoints trusted for all managed repositories.

Use [the Go SDK](sdk/plugin.go) or [the Python WSGI example](examples/plugin.py). Any language can implement the protocol. Serve the handler behind TLS and verify the bearer credential. A sample Go registration follows.

```go
http.Handle("/check", sdk.Handler(os.Getenv("PLUGIN_TOKEN"), func(in sdk.Request) sdk.Response {
    for _, file := range in.Files {
        if strings.HasPrefix(file.Filename, "db/migrations/") {
            return sdk.Response{Verdict: "flag", Reason: "Review database migration"}
        }
    }
    return sdk.Response{Verdict: "pass", Reason: "No migrations"}
}))
```

The runner sends an authenticated JSON POST. Fields are apiVersion (v1), repository, number, sha, simulation, check, revision and files. File objects use Filename, previous_filename, Status, Additions, Deletions and Patch. Plugins should be read-only and idempotent. Return HTTP 200 and exactly two JSON strings, for example `{"verdict":"pass","reason":"No migrations"}`. Only pass or flag and a nonempty reason up to 500 characters are accepted. Timeouts, redirects, absent registrations and invalid responses fail the check. Plugins cannot replace the required built-in deterministic checks. Avoid including secrets in reasons because results appear on GitHub.

## Reliability and reporting

Rate AI flags in **Run history**. Labels affect reporting only. **Reliability** shows risk history, review outcomes, flag counts, errors and false positives among manually rated flags. The comparison counts use consecutive observed non-error verdicts for the same PR, head, base, effective policy and check. Same-model disagreements indicate inconsistency. Cross-model disagreements indicate possible drift and need human interpretation. Model aliases cannot identify provider changes behind an unchanged name. These are sample counts from the last 100 posted reviews per repository, not population accuracy estimates.

**Governance** lists inherited rules, exceptions and timestamped changes. Download the installation-wide JSON report there or request GET /api/v1/compliance with the admin token. It includes policy history, exceptions, reviews, feedback, aggregate metrics and audit events. Treat exports as confidential. Actor names identify credential roles. The log lives in the same mutable state file and is neither a signed audit trail nor proof of regulatory compliance. Archive exports externally when longer retention or tamper resistance is required.
