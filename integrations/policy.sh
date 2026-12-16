#!/bin/sh
set -eu
: "${RUNNER_URL:?Set RUNNER_URL}" "${SYNC_TOKEN:?Set the repository policy token}"
case "${1:-}" in
  export) set -- --request GET ;;
  apply) set -- --request POST --data-binary "@${2:-policy.json}" ;;
  *) echo "Usage: $0 export | apply [policy.json]" >&2; exit 2 ;;
esac
curl --proto '=https' --max-time 60 --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $SYNC_TOKEN" -H 'Content-Type: application/json' \
  "$@" "${RUNNER_URL%/}/api/v1/policy"
