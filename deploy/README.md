# Deploy on your infrastructure

The same Go executable serves the web console and processes reviews. Use one process per installation with persistent, writable storage. Every option below uses the same REST API and environment variables. No hosted Keep It Safe account is involved.

## Configure once

From the repository root, run `go run . init owner/project` to create a private `.env` with independent random admin and CI credentials. It refuses to overwrite an existing file. With Docker alone, use the [Compose instructions](../README.md#start-the-web-console). See [.env.example](../.env.example) for settings. Keep secrets in a local secret manager and outside version control.

| Variable | Purpose |
| --- | --- |
| REPOSITORY | Exact GitHub owner/name |
| ADMIN_TOKEN, RUN_TOKEN | Separate random values of at least 24 characters. Only the run token belongs in CI. |
| GITHUB_TOKEN | Dedicated GitHub bot with PR read/write and contents read on the target repository |
| GITHUB_API_URL | GitHub REST API root. Defaults to https://api.github.com. For Enterprise Server use https://github.example.org/api/v3 |
| OPENAI_BASE_URL | Responses API root, including the version prefix. Defaults to https://api.openai.com/v1. The runner appends /responses. |
| OPENAI_API_KEY, OPENAI_MODEL | Optional bearer token and model name for AI checks. The default model is gpt-4.1-mini. |
| LISTEN | Native default 127.0.0.1:3000. Container default :3000. |
| STATE_FILE | Native default data/state.json. Container default /data/state.json. Mount the directory so atomic renames work. |
| BASE_BRANCH, AUTO_APPROVE | Default main and false. Read the approval limits before enabling. |

Only use trusted HTTPS endpoints. They receive the corresponding credentials and code. For internal PKI, mount a combined CA bundle read-only and set SSL_CERT_FILE to its path. Keep GitHub and model egress restricted. A model server must support the OpenAI Responses request and response format with bearer authentication. Chat Completions alone is insufficient.

## Native binary or VM

For a prebuilt executable, open a successful **Keep It Safe** push run under **Actions** in your repository. Download the matching artifact, unzip it and extract the tar archive. Choose darwin for macOS, amd64 for x86-64, or arm64 for ARM. CI artifacts require a GitHub login and expire according to repository settings. Check the binary with `sha256sum -c SHA256SUMS` or your platform equivalent. Run `./keep-it-safe init owner/project` to generate .env before configuring your service.

Alternatively, build on the target with Go 1.26+ or cross-compile from another machine.

```sh
CGO_ENABLED=0 go build -trimpath -o keep-it-safe .
# Example cross-build
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o keep-it-safe-arm64 .
```

Export settings using your service manager, then run `./keep-it-safe serve`. The binary reads environment variables. Compose and the systemd example load the configuration file for you. On Windows use `keep-it-safe.exe serve` and restrict the configuration file with Windows ACLs.

For Linux with systemd, install the matching binary and a populated configuration.

```sh
sudo install -m 0755 keep-it-safe /usr/local/bin/keep-it-safe
sudo install -m 0600 .env /etc/keep-it-safe.env
sudo install -m 0644 deploy/keep-it-safe.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now keep-it-safe
curl -fsS http://127.0.0.1:3000/healthz
```

The service uses a dynamic account and /var/lib/keep-it-safe for state.

## Container platform

Build a Linux image for your platform and push to your own registry. Use an immutable release tag or image digest. With a multi-platform Buildx builder, run the following from the repository root after setting IMAGE to your registry path and tag.

```sh
docker buildx build --platform linux/amd64,linux/arm64 -t "${IMAGE:?set IMAGE}" --push .
```

Alternatively use `docker build -t "$IMAGE" .` and `docker push "$IMAGE"` for the local architecture. On ECS, Nomad or another scheduler, run a single instance, mount /data writable by UID 65532, supply the settings above, and route traffic to port 3000. Use a stop-before-start deployment strategy. Ephemeral storage loses policies and approval history. Avoid scale-to-zero environments without durable storage or sufficient request timeouts.

## Kubernetes, including EKS, GKE, AKS and on-premises

Use the desired kubectl context and namespace. The manifest expects a default StorageClass and a registry accessible to your nodes. Configure an image pull secret if needed. Create the secret from a simple unquoted KEY=value file with no shell substitutions. Avoid putting tokens in the manifest.

```sh
kubectl create secret generic keep-it-safe-env --from-env-file=.env
sed "s|registry.example.com/keep-it-safe:local|${IMAGE:?set IMAGE}|g" deploy/kubernetes.yaml | kubectl apply -f -
kubectl rollout status deployment/keep-it-safe
kubectl port-forward service/keep-it-safe 3000:3000
```

Open http://127.0.0.1:3000. The ClusterIP service has no public ingress. After rotating secrets restart the deployment. Keep the claim when upgrading. Back up the entire state directory before moving an instance and stop the old writer first.

## Network and go-live checks

- Terminate HTTPS at your proxy or ingress. Keep the console private. Allow CI to reach only POST /api/v1/run with its bearer header. A private endpoint requires CI workers with network access.
- Verify /healthz, sign in, create a check and restart the service. Confirm the revision persists. Health probes verify the process only.
- Start with automatic approval off. Verify a passing and a failing PR in a test repository before enabling real reviews. Use GitHub branch rules for independent build checks and stale approvals.
- Do not share one state file between repositories or replicas. The decision ledger grows with flagged commits and attempted approvals. Monitor disk usage and preserve the ledger during migrations.

## Helm and Terraform

Use an existing Kubernetes cluster with a default storage class or set `storageClass`. Create a namespace and provision a Secret named `keep-it-safe-env` there using your secret manager. Supply ADMIN_TOKEN and, for [native registration](native.md), PUBLIC_URL. Set REPOSITORY and RUN_TOKEN instead for preconfigured installations. Keep credentials out of Terraform state and Helm values.

```sh
helm upgrade --install keep-it-safe ./deploy/helm/keep-it-safe \
  --namespace review --set existingSecret=keep-it-safe-env --wait
kubectl -n review port-forward service/keep-it-safe 3000:3000
```

The chart creates a private ClusterIP service, a single non-root runner with a read-only root filesystem and a persistent volume claim retained on uninstall. Configure TLS and routing separately. To use a manual GitHub App key, set privateKeySecret to a Secret containing github.pem and set GITHUB_APP_PRIVATE_KEY_FILE=/run/secrets/github.pem in the environment Secret.

Alternatively use the [Terraform module](terraform/keep-it-safe/main.tf) from the repository root with the Helm provider configured for your cluster. The module installs the same chart. Use a single deployment manager per release.

```hcl
provider "helm" {
  kubernetes {
    config_path = "~/.kube/config"
  }
}

module "reviews" {
  source          = "./deploy/terraform/keep-it-safe"
  namespace       = "review"
  existing_secret = "keep-it-safe-env"
}
```
