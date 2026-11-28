#!/usr/bin/env bash
# Prints the release version without the leading "v".
# A tag build must be vMAJOR.MINOR.PATCH with an optional -prerelease suffix.
# Any other run (manual dry run) gets 0.0.0-dev.<short sha> and is never published.
set -euo pipefail

ref_type="${GITHUB_REF_TYPE:-}"
ref_name="${GITHUB_REF_NAME:-}"
commit_sha="${GITHUB_SHA:-0000000}"
semver_tag='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'

if [[ "$ref_type" == "tag" ]]; then
  if [[ ! "$ref_name" =~ $semver_tag ]]; then
    echo "release-version: tag is not vMAJOR.MINOR.PATCH[-prerelease]" >&2
    exit 1
  fi
  echo "${ref_name#v}"
else
  echo "0.0.0-dev.${commit_sha:0:7}"
fi
