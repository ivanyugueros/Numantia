# PostgreSQL storage

Set DATABASE_URL to a PostgreSQL connection URI from a secret manager. The database account needs permission to create tables and read and write numantia_state, numantia_initialized and numantia_events. Use TLS in production. Every replica must share the same database, repository configuration, provider credentials and GitHub App settings.

On first use, Numantia imports the existing local state file for a repository when the database has no row. Back up that file before migration and stop all old writers. The first runner initializes the database state. Later runners use the database copy. Repository operations serialize through PostgreSQL advisory locks and each request refreshes its state. Keep policy, approval and audit backups.

Webhook deliveries are stored in the shared database, with up to 100 pending entries per repository. A worker records processing before sending a review. If the worker stops during processing, the next worker marks the delivery uncertain and records an audit event. Inspect the corresponding PR and GitHub Checks before deciding how to retry. PostgreSQL cannot make an external GitHub request transactional.

Dashboard App registration and first-run configuration still use local files. For multiple replicas, use explicit repository environment variables or INSTALLATION_FILE and provision identical App credentials through your secret manager. Keep a single replica when managing policies or configuration through files that are not consistently shared.

Run the opt-in PostgreSQL integration tests against a disposable database with NUMANTIA_TEST_DATABASE_URL set. Treat this feature as experimental until tested under your own outage, failover and backup procedures.

## Multiple replicas with Helm

Build and push this branch to a registry you control. Create a Kubernetes Secret named `numantia-env` with `DATABASE_URL`, `REPOSITORY`, `ADMIN_TOKEN`, `RUN_TOKEN` and provider credentials. Use the same values for every replica. For a new installation run

```sh
helm upgrade --install numantia deploy/helm/numantia \
  --set-string image="$YOUR_IMAGE" --set postgres=true --set replicas=2
```

This configuration uses an ephemeral data directory. Migrate existing state separately with a single writer and the original volume before switching. The chart rejects multiple local-file replicas. PostgreSQL mode requires a nonempty connection URL. Use a PostgreSQL endpoint supporting session advisory locks, with no transaction pooling. OIDC sessions are local to each process. Keep a single console instance when using native OIDC. Back up all three database tables together. Never remove the initialization marker to force a new import. A complete loss of the database, including markers, looks like a fresh installation.
