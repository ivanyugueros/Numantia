# Require an approved policy pull request

> Development preview. Build from this branch to use this feature. The v0.3.1 image predates it.

Set POLICY_REQUIRE_APPROVAL=true on the runner to require an independent GitHub review before activating a changed policy file. The policy writer credential needs read access to pull requests and reviews. GitHub branch protection should also require reviews, dismiss stale approvals and restrict bypasses.

The runner checks the latest commit touching the policy file at the configured branch head. That commit must be a merge commit associated with a merged pull request into that branch, with an approval from a separate human reviewer with write, maintain or admin access on the final PR head submitted before merge. Missing or invalid timestamps and ambiguous merge associations fail closed. Squash and merge commits are supported when GitHub reports the merged commit as the PR merge commit. Rebase merges and direct pushes fail closed. Dismissed or subsequently changed reviews do not count. When validation fails, reviews remain blocked until an eligible policy is merged. Existing synced policy files are checked when their blob changes, when enabling mandatory approval or when changing the configured policy source.
