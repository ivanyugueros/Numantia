# GitLab and Bitbucket Cloud reviews

Set FORGE_PROVIDER to gitlab or bitbucket and FORGE_TOKEN to a dedicated repository-scoped API token. Configure REPOSITORY as owner/name, BASE_BRANCH as the protected target branch, and RUN_TOKEN as a separate CI secret. The runner connects to gitlab.com or api.bitbucket.org over HTTPS and restricts Bitbucket diff redirects to the configured repository and expected commits. GitLab projects require API access sufficient to read merge requests and create notes. Bitbucket Cloud tokens require pull request read and write.

In a trusted pipeline send the pull request number and source commit SHA to POST /api/v1/run using the bearer RUN_TOKEN. Do not execute pull request code in a job carrying that token. Configure the runner HTTPS origin as RUNNER_URL. The existing integrations/run.sh script accepts PR_NUMBER and PR_SHA for both providers.

Reviews post a comment and never approve automatically. Currently only complete text patches modifying existing files are supported. New, removed, renamed, binary, large or incomplete changes fail the request and require human review. Review results are limited by the forge diff response and supported checks. The AI and plugin checks send patches to configured providers just as with GitHub.
