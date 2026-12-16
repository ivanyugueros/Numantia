#!/bin/sh
set -eu
: "${RUNNER_URL:?Set RUNNER_URL}" "${RUN_TOKEN:?Set RUN_TOKEN}"
CIRCLE_PULL_REQUEST=${CIRCLE_PULL_REQUEST:-}
number=${PR_NUMBER:-${CIRCLE_PR_NUMBER:-${CIRCLE_PULL_REQUEST##*/}}}
sha=${PR_SHA:-${CIRCLE_SHA1:-}}
case "$number" in ''|*[!0-9]*) echo 'Missing or invalid PR number' >&2; exit 2;; esac
case "$sha" in ''|*[!0-9a-f]*) echo 'Missing or invalid PR SHA' >&2; exit 2;; esac
[ "${#sha}" = 40 ] || exit 2
curl --proto '=https' --max-time 600 --silent --show-error --fail-with-body \
  -H "Authorization: Bearer $RUN_TOKEN" -H 'Content-Type: application/json' \
  --data "{\"number\":$number,\"sha\":\"$sha\"}" "${RUNNER_URL%/}/api/v1/run"
