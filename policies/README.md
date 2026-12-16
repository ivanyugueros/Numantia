# Embedded OPA policies

The service uses the OPA Go SDK with Rego v1. The default [gate](gate.rego) runs on every live PR review and historical simulation. Existing installations can keep using JSON checks. To compile from source, use Go 1.26 or newer. The prebuilt binaries and Docker image include OPA.

## Try a rule

1. Open **Checks → New check**. Set a name and a stable ID such as `infra-review`. Choose **OPA / Rego** to populate the [starter module](../examples/infrastructure.rego).
2. Select **Validate Rego**. This checks compilation, package name and the presence of an allow rule. The actual return types and verdict depend on the input. Save the check with **Enabled** cleared to test before enforcement.
3. In **Policy & simulation**, set the draft check's enabled field to true and increment its revision. Run the draft against PR numbers containing an infrastructure change and a small documentation change. Check each outcome before applying the draft. Simulations ignore earlier decisions and assume approval is enabled. They never submit a review. They can call enabled AI and plugin providers.
4. Apply the draft or use the [Git workflow](../GOVERNANCE.md#manage-policy-in-git). Review the outcome and individual findings in **Run history**.

The starter blocks edits under infrastructure/ and any score above 30. It uses the current filename. If a move out of the directory also requires review, check previous_path as well.

## Execution and decision contract

Every enabled Rego module runs separately against the same evidence after deterministic, AI and plugin checks. Modules cannot see each other's results or modify the embedded gate. Keep at least one enabled built-in path, added-text or line-count rule. If evidence collection fails, the runner reports an error instead of turning incomplete evidence into a persistent policy flag.

Use the package `keepitsafe.pullrequest`. Define a boolean `allow` and optionally a set or array of nonempty strings named `deny`. Prefer `default allow := false`. Nonempty deny reasons take precedence over a true allow. A denial or false allow creates a durable flag for the PR and head. Undefined allow, invalid output and evaluation failures block the run as errors. Reasons appear in GitHub reviews, so avoid sensitive details.

| Input field | Meaning |
| --- | --- |
| repository, number, head_sha, author | Repository, PR number, commit and author login |
| base_branch, target_branch, same_repository, draft | Actual and configured base branch, origin and draft status |
| files | Objects with path, previous_path, status, additions and deletions |
| additions, deletions, changed_files | GitHub totals |
| checks, ai_checks | Pre-policy findings and the AI subset. Each contains id, kind, revision and status |
| all_checks_passed, complete, has_deterministic | Evidence checks, patch completeness and built-in rule presence |
| risk_score, max_low, verified_docs | Weighted score, configured threshold and independent documentation diff verification |

Inputs exclude credentials, patch text and model-generated explanations. The runner compiles modules with a restricted [built-in allowlist](../opa.go) and evaluates with a one-second context deadline. HTTP, DNS, random numbers, system time and runtime introspection are unavailable. Policy authors are trusted administrators. An in-process timeout does not provide hard memory or CPU isolation.

The final gate also receives the Rego findings, prior flags, approval switch and previous approval attempts. Its result appears in the report's Gate field.

| Outcome | GitHub and CI behavior |
| --- | --- |
| block | Comment with findings and fail CI (HTTP 422) |
| review | Comment and leave approval to a person (HTTP 200) |
| approve | Request approval for the evaluated head only after rechecking the PR and persisting the attempt (HTTP 200 on success) |

A clean result above max_low requires manual review by default. A custom rule may instead block it. No custom allow can bypass the fixed documentation restrictions, previous flags, errors or disabled automatic approval. A changed head or base aborts delivery. Require the CI job in branch protection. The runner does not dismiss previously submitted GitHub approvals.

## YAML or JSON snapshots

Export the existing snapshot first. Add this object to its checks array in YAML, keeping repository, parent hash, risk settings and all other checks. The full snapshot must pass the [policy schema](../schemas/policy-v1.json). Rule source is limited to 16,384 characters.

```yaml
- apiVersion: v1
  id: infra-review
  revision: 1
  name: Infrastructure review
  kind: rego
  enabled: true
  rule: |
    package keepitsafe.pullrequest

    import rego.v1

    default allow := false

    deny contains "Infrastructure changes need owner review" if {
        some file in input.files
        startswith(file.path, "infrastructure/")
    }

    allow if {
        input.all_checks_passed
        count(deny) == 0
        input.risk_score <= 30
    }
```

With a repository-specific sync credential, use `./integrations/policy.sh apply policy.yaml`. The API returns JSON. An administrator may POST a JSON object with a source string to /api/v1/rego/validate to check compilation without editing state.

## Signed installation policy

For an optional mandatory policy, distribute a signed OPA snapshot through your trusted deployment pipeline. The supported profile is one self-contained Rego v1 source file, no external data, Wasm, plan or delta, one RS256 signature and a positive integer manifest revision. The bundle is read at startup. The signing key stays on the signing system.

With the OPA v1 CLI installed, build on the signing host using your own RSA private key.

```sh
mkdir -p bundle-src
cp examples/infrastructure.rego bundle-src/
opa build --bundle --revision 1 --signing-key /secure/signing.pem --signing-alg RS256 \
  -o policy.tar.gz bundle-src/
openssl pkey -in /secure/signing.pem -pubout -out verification.pem
```

Mount the archive and separately trusted public key read-only. Set OPA_BUNDLE and OPA_PUBLIC_KEY to their paths. Restart the service. Missing files, invalid signatures, malformed modules and unsupported payloads prevent startup when configured. The verified source appears as the read-only org-signed-opa rule on all repositories. Local policies and organization exceptions cannot override it. Track monotonically increasing revisions in your deployment pipeline. Signature verification alone does not prevent rollback to an older signed release.

## Tests

Run `go test ./...` to exercise the SDK, signed bundle verification, policy API, simulated reviews and [native Rego cases](gate_test.rego). With the OPA CLI you can also run `opa test policies/ -v`.
