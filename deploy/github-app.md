# Use a GitHub App for reviews

For webhook delivery and GitHub Checks, use [native registration](native.md) or follow its existing installation instructions. The steps below describe a CI-triggered App.
1. Register a [GitHub App](https://github.com/settings/apps/new) under the account or organization that owns the repositories. Use your project homepage, disable webhooks and leave OAuth callbacks blank. CI triggers reviews.
2. Grant repository **Contents** read and **Pull requests** read and write. GitHub adds Metadata read. Keep installation restricted to the owner. Generate and download a private key.
3. Put the key outside the source tree. With the [image Compose file](compose.image.yaml) saved as `compose.yaml`, add this adjacent `compose.override.yaml`. Ensure container UID 65532 can read the key and restrict access on the host.

```yaml
services:
  runner:
    volumes:
      - /absolute/path/github.pem:/run/secrets/github.pem:ro
```

4. Add these variables to `.env`, substituting the numeric App ID and slug from the app's public URL. Use the App ID, not the installation ID.

```dotenv
GITHUB_APP_ID=123456
GITHUB_APP_SLUG=my-review-app
GITHUB_APP_PRIVATE_KEY_FILE=/run/secrets/github.pem
```

5. Run `docker compose up -d`. In the wizard or Checks sidebar, select **Install GitHub App**, choose **Only select repositories**, grant access and return to **Verify installation**. This performs a real installation lookup and requests a short-lived token scoped to the selected repository. It posts no review. Finish [CI setup](../README.md#connect-ci) and open a test PR.

The App takes precedence over the shared `GITHUB_TOKEN`. Explicit per-project `githubTokenEnv` entries override it. Installation tokens are cached in memory and renewed before expiry. Restart after rotating the mounted key. For GitHub Enterprise Server, configure both `GITHUB_SERVER_URL` (HTTPS web origin) and `GITHUB_API_URL` (HTTPS API root including `/api/v3`).

Keep admin and provider secrets out of CI. To rotate a wizard CI token, stop the service, update only `runToken` in the private setup file with a fresh random value of at least 24 characters, update CI and restart. Explicit `REPOSITORY` with `RUN_TOKEN` or `INSTALLATION_FILE` bypasses the wizard.
