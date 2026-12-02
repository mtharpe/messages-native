#!/usr/bin/env bash
# Fail closed unless the release directory matches its same-run evidence.
# Usage: verify-release-evidence.sh <artifact-dir> <evidence-dir> <version>
set -euo pipefail

if [[ $# -ne 3 ]]; then
  echo "usage: $0 <artifact-dir> <evidence-dir> <version>" >&2
  exit 2
fi

dist="$(cd "$1" && pwd -P)"
evidence="$(cd "$2" && pwd -P)"
version="$3"
: "${EVIDENCE_COMMIT:?required}"
: "${EVIDENCE_REF:?required}"
: "${EVIDENCE_REPOSITORY:?required}"
: "${EVIDENCE_RUN_ID:?required}"
: "${EVIDENCE_RUN_ATTEMPT:?required}"
: "${EVIDENCE_WORKFLOW:?required}"

expected_assets=(
  "messages-native_${version}_linux_amd64.tar.gz"
  "messages-native_${version}_linux_amd64.flatpak"
  "messages-native_${version}_macos_universal.dmg"
)
mapfile -t expected_assets < <(printf '%s\n' "${expected_assets[@]}" | sort)
mapfile -t actual_assets < <(find "$dist" -mindepth 1 -maxdepth 1 -printf '%f\n' | sort)
[[ "${actual_assets[*]}" == "${expected_assets[*]}" ]] || {
  echo "release directory does not contain exactly the expected versioned assets" >&2
  exit 1
}
for asset in "${expected_assets[@]}"; do
  [[ -f "$dist/$asset" && ! -L "$dist/$asset" ]] || {
    echo "release asset is missing or is not a regular file: $asset" >&2
    exit 1
  }
done

(
  cd "$dist"
  sha256sum --check "$evidence/SHA256SUMS"
)

subjects='[]'
for asset in "${expected_assets[@]}"; do
  digest="$(sha256sum "$dist/$asset" | awk '{print $1}')"
  subjects="$(jq -c --arg name "$asset" --arg digest "sha256:$digest" \
    '. + [{name: $name, digest: $digest}]' <<<"$subjects")"
done

jq -e \
  --arg version "$version" \
  --arg commit "$EVIDENCE_COMMIT" \
  --arg ref "$EVIDENCE_REF" \
  --arg repository "$EVIDENCE_REPOSITORY" \
  --arg runId "$EVIDENCE_RUN_ID" \
  --arg runAttempt "$EVIDENCE_RUN_ATTEMPT" \
  --arg workflow "$EVIDENCE_WORKFLOW" \
  --argjson subjects "$subjects" \
  '.version == $version and .commit == $commit and .ref == $ref and
   .repository == $repository and .runId == $runId and
   .runAttempt == $runAttempt and .workflow == $workflow and
   (.subjects | sort_by(.name)) == ($subjects | sort_by(.name))' \
  "$evidence/provenance.json" >/dev/null || {
  echo "provenance manifest does not match the downloaded assets or workflow run" >&2
  exit 1
}

echo "release files match the checksums and provenance for this workflow run"
