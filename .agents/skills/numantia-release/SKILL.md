---
name: numantia-release
description: Prepare and verify a Numantia release while preserving existing installations.
---

# Release Numantia

Inspect the current repository, remote, changes, tags and workflows before selecting a release. The repository is `ivanyugueros/Numantia`, subject to verification against the actual remote. Keep prior public images, releases, GitHub Action references, state formats, policies and paths usable. Follow the version's upgrade guide and document any compatibility changes.

Run relevant tests, `go vet ./...`, `go test -race ./...`, and the project evaluation. Validate Helm, Terraform and Docker changes when applicable. Exercise migrations with retained data and test security-sensitive behavior, including failure paths. Ask available Luna or Terra agents for independent evaluation when the user requests parallel review, then resolve or disclose their findings.

Before publishing, check for accidental secrets and inspect staged changes. Publish only within the user's authorization. After release, watch CI to completion, inspect release assets, verify checksums, anonymously pull the versioned image, run an image smoke test and render the published chart when those artifacts exist. Verify image signatures, SBOM and provenance if the release advertises them. Record the actual evidence and any unverified claims.

Use the existing public repository rather than creating new remote infrastructure without authorization. Never expose registry credentials. If publication or a requested action is blocked, report the exact error and finish independent verification.

## Verification commands

For Numantia v0.3.1 and later, use a clean checkout and set TAG to the published semantic version. Inspect the release workflow and compare the tag commit with the reviewed SHA before using any artifact.

```sh
set -eu
: "${TAG:?Set TAG to the verified release}"
./scripts/validate.sh
helm lint deploy/helm/numantia
gh run list --commit "$(git rev-parse "$TAG^{commit}")"
dest=$(mktemp -d)
gh release download "$TAG" --repo ivanyugueros/Numantia --dir "$dest"
(cd "$dest" && sha256sum -c SHA256SUMS)
helm template numantia "$dest/numantia-${TAG#v}.tgz" >/dev/null
image="ghcr.io/ivanyugueros/numantia:$TAG"
DOCKER_CONFIG="$(mktemp -d)" docker pull "$image"
docker run --network none --rm -i "$image" eval < evals/cases.json
```

Record whether the old and new Docker tags start with the same disposable volume and preserve policy digest, revision history and approval reservations. Production volumes must remain untouched.
