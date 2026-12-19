# Numantia supply chain

The release workflow tests the source, builds Linux AMD64 and ARM64 images, publishes the multi-architecture GHCR manifest, and signs the image digest with a short-lived Sigstore keyless signature using GitHub Actions OIDC. BuildKit attaches provenance and SBOM attestations to the image. Tagged releases also include a standalone SPDX JSON SBOM, checksummed offline images for both architectures, a Helm chart, Compose file and CircleCI orb. GitHub signs provenance attestations for the published release assets.

## Verify image signature, provenance and SBOM

Install Docker, Cosign and GitHub CLI from their official sources. These examples assume a future v1.0.0 release signed by this workflow. Substitute the actual published tag.

```sh
repo=ivanyugueros/Numantia
tag=v1.0.0
image="ghcr.io/ivanyugueros/numantia:$tag"
cosign verify "$image" \
  --certificate-identity "https://github.com/$repo/.github/workflows/image.yml@refs/tags/$tag" \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'
gh attestation verify "oci://$image" --repo "$repo"
docker buildx imagetools inspect "$image"
```

The certificate identity binds the image signature to the tagged release workflow in this repository. For a build from main, use the corresponding `refs/heads/main` identity. Verify the identity and issuer shown by Cosign against your expected workflow before deploying.

Download and verify the release assets:

```sh
gh release download v1.0.0 --repo ivanyugueros/Numantia --dir release
cd release
sha256sum -c SHA256SUMS
gh attestation verify numantia-1.0.0.tgz --repo ivanyugueros/Numantia
gh attestation verify numantia.spdx.json --repo ivanyugueros/Numantia
```

The standalone SPDX file is `numantia.spdx.json`. The image's BuildKit SBOM and provenance are also attached to the OCI image. After verifying, pin the image by digest in production. Checksums show that a downloaded file matches its release manifest. They do not authenticate the publisher on their own.

Main publishes latest and a commit-SHA tag. Strict vX.Y.Z tags publish the versioned multi-platform image, a commit-SHA-tagged image, verified AMD64 and ARM64 Docker archives, the Helm chart, Compose file, inline CircleCI orb, SPDX SBOM, checksum manifest and provenance attestations. Release archives are separately built and verified for their labeled architectures. Their bytes differ from the registry build, so verify their release provenance separately. Digest-pinned references are recommended because registry tags can be moved.
