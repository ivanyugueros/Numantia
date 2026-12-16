# Review PRs directly from GitHub

Choose one trigger per repository. The native integration receives signed GitHub webhooks and publishes check runs. [CI](../README.md#connect-ci) remains available when a public webhook endpoint is impractical. Enabling both can post duplicate reviews.

## First installation on GitHub.com

1. Deploy one runner with persistent storage, a random `ADMIN_TOKEN` and `PUBLIC_URL=https://review.example.org` set to your real HTTPS origin. For [Docker](../README.md#start-the-web-console), add `-e PUBLIC_URL=https://review.example.org` before the image. Leave REPOSITORY, INSTALLATION_FILE and preconfigured App variables unset for first-run registration.
2. Route **POST /github/webhook** from GitHub through your HTTPS proxy. Preserve the request body, X-Hub-Signature-256 and X-GitHub-Event headers. Keep the console private. The registering admin's browser needs access to **GET /github/app/callback** on the configured origin. Exclude callback query strings from proxy logs.
3. Sign in, enter the exact repository and base branch, and choose **Register GitHub App**. For an organization, enter its GitHub login first. Confirm the private App on GitHub within ten minutes. Install it on the intended repository and return to the original tab. Select **Save repository** and **Verify installation**.
4. Choose **Open dashboard**. Pick a template under Checks or use the default checks. Save the rule or propose it through [GitOps](gitops.md). Open a small test PR. Look for **Keep It Safe** in GitHub Checks and a review comment. Review the result in **Run history** before requiring the check in branch protection. Enable automatic approval separately only after reviewing the approval rules.

The App requests Contents read, Pull requests write and Checks write. Registration keeps only the App ID, slug, private key and webhook secret in a mode-0600 file beside STATE_FILE ending in `.github-app`. Encrypt and restrict the volume and backups. If registration expires, restart it from the wizard. Remove any abandoned App in GitHub settings. To rotate credentials, switch to an operator-mounted key and matching webhook secret and restart.

## Existing installations and Enterprise Server

Follow [manual App setup](github-app.md). Enable webhooks, configure the endpoint above, select **Pull request** events, grant **Checks** read and write, and approve any new installation permissions. Generate a dedicated random secret with `openssl rand -hex 32`. Put the same value in the App webhook secret and the server's GITHUB_WEBHOOK_SECRET. Set GITHUB_CHECKS=true and restart. For multiple repositories use [INSTALLATION_FILE](../GOVERNANCE.md), grant the App access to each and keep the configured repository names in sync with GitHub.

The runner accepts opened, synchronize, reopened and ready_for_review events. It verifies the HMAC over the original request body and matches the managed repository. HTTP 202 acknowledges a persisted queue entry, not a completed review. Each repository has a serial worker and a queue of up to 100 pending events. The worker rechecks the head on GitHub. Completed payloads are deduplicated for approximately 24 hours. An interruption after posting can repeat a comment. Failed processing is logged under Governance. Inspect the PR and logs before manually redelivering from GitHub. The runner does not retry failed deliveries automatically.

The check shows progress and a final summary. Matching added text is annotated at the first matching line and protected paths at line one when available. Up to 50 annotations are sent. Findings without a reliable location appear in the summary. Passing checks still allow a manual-review decision. GitHub permissions, fork access and branch protection can affect publication.

## Optional CI integrations

The [composite GitHub Action](../action.yml) can run in a trusted base workflow without checkout. Set the repository variable RUNNER_URL and secret RUN_TOKEN. Pin the action to a reviewed commit in production.

```yaml
name: Review
on:
  pull_request_target:
    types: [opened, synchronize, reopened, ready_for_review]
permissions: {}
jobs:
  review:
    runs-on: ubuntu-latest
    steps:
      - uses: ivanyugueros/pr-runner@v0.3.0
        with:
          runner-url: ${{ vars.RUNNER_URL }}
          run-token: ${{ secrets.RUN_TOKEN }}
```

The [CircleCI orb source](../integrations/orb.yml) is available as an [inline orb](../integrations/circleci.yml). Copy the inline example into a trusted pipeline and restrict the keep-it-safe context. No registry namespace is required. Set PR_NUMBER and PR_SHA if CircleCI omits PR metadata. Keep credentials away from fork-controlled steps.

## Live validation

Use **Actions → Read-only GitHub integration → Run workflow** with a controlled fixture repository and open PR number. For private repositories configure KIS_TEST_READ_TOKEN with read access to that repository only. The test only sends GET requests to the GitHub PR API. For a local test, use `KIS_TEST_REPO=owner/fixture KIS_TEST_PR=1 go test -count=1 -run '^TestLiveSimulation$' -v .`. The offline suite tests signed events, duplicate handling, review publication, annotations and the manifest exchange using simulated GitHub responses.
