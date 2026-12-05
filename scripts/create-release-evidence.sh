#!/usr/bin/env bash
# Create checksums and a run-bound provenance manifest for exact release assets.
# Usage: create-release-evidence.sh <artifact-dir> <validation-dir> <evidence-dir>
# RELEASE_MACOS=true expects the Linux and macOS installers; false expects Linux only.
set -euo pipefail

if [[ $# -ne 3 ]]; then
  echo "usage: $0 <artifact-dir> <validation-dir> <evidence-dir>" >&2
  exit 2
fi

dist="$1"
validation="$2"
evidence="$3"
: "${EVIDENCE_COMMIT:?required}"
: "${EVIDENCE_REF:?required}"
: "${EVIDENCE_VERSION:?required}"
: "${EVIDENCE_REPOSITORY:?required}"
: "${EVIDENCE_RUN_ID:?required}"
: "${EVIDENCE_RUN_ATTEMPT:?required}"
: "${EVIDENCE_WORKFLOW:?required}"
case "${RELEASE_MACOS:?required}" in
  true) platforms='["linux","macos"]' ;;
  false) platforms='["linux"]' ;;
  *)
    echo "RELEASE_MACOS must be 'true' or 'false'" >&2
    exit 2
    ;;
esac

expected_tarball="messages-native_${EVIDENCE_VERSION}_linux_amd64.tar.gz"
expected_flatpak="messages-native_${EVIDENCE_VERSION}_linux_amd64.flatpak"
expected_dmg="messages-native_${EVIDENCE_VERSION}_macos_universal.dmg"
expected_assets=("$expected_tarball" "$expected_flatpak")
if [[ "$RELEASE_MACOS" == true ]]; then
  expected_assets+=("$expected_dmg")
fi

mkdir -p "$evidence"
mapfile -t assets < <(find "$dist" -maxdepth 1 -type f -print | sort)
[[ "${#assets[@]}" -eq "${#expected_assets[@]}" ]] || {
  echo "expected exactly ${#expected_assets[@]} release assets, found ${#assets[@]}" >&2
  exit 1
}
for expected in "${expected_assets[@]}"; do
  [[ -f "$dist/$expected" ]] || {
    echo "missing expected release asset: $expected" >&2
    exit 1
  }
done
mapfile -t asset_names < <(printf '%s\n' "${assets[@]##*/}" | sort)
mapfile -t expected_asset_names < <(printf '%s\n' "${expected_assets[@]}" | sort)
[[ "${asset_names[*]}" == "${expected_asset_names[*]}" ]] || {
  echo "release assets do not match version $EVIDENCE_VERSION" >&2
  exit 1
}

platform_count="$(jq 'length' <<<"$platforms")"
validation_count="$(find "$validation" -maxdepth 1 -type f -name '*.json' | wc -l)"
[[ "$validation_count" -eq "$platform_count" ]] || {
  echo "expected $platform_count validation summaries ($platforms), found $validation_count" >&2
  exit 1
}
validation_json="$(jq -s 'sort_by(.platform)' "$validation"/*.json)"
jq -e --argjson platforms "$platforms" '([.[].platform] | sort) == $platforms' \
  <<<"$validation_json" >/dev/null || {
  echo "validation summaries must contain exactly these platforms: $platforms" >&2
  exit 1
}
linux_validation="$(jq -c '.[] | select(.platform == "linux")' <<<"$validation_json")"
jq -e --arg tarball "$expected_tarball" --arg flatpak "$expected_flatpak" '
  .artifacts.tarball == $tarball and .artifacts.flatpak == $flatpak and
  .checks.archiveContents == "passed" and .checks.sharedLibraries == "passed" and
  .checks.tarballInstallAndWindowLaunch == "passed" and
  .checks.flatpakInstallAndWindowLaunch == "passed"
' <<<"$linux_validation" >/dev/null || {
  echo "Linux validation summary does not match selected release assets" >&2
  exit 1
}
if [[ "$RELEASE_MACOS" == true ]]; then
  macos_validation="$(jq -c '.[] | select(.platform == "macos")' <<<"$validation_json")"
  jq -e --arg dmg "$expected_dmg" '
    .artifacts.dmg == $dmg and .checks.imageMount == "passed" and
    .checks.appCopyInstall == "passed" and .checks.universalArchitectures == "passed" and
    .checks.minimumOS == "passed" and .checks.signatureIntegrity == "passed"
  ' <<<"$macos_validation" >/dev/null || {
    echo "macOS validation summary does not match selected release assets" >&2
    exit 1
  }
fi

(
  cd "$dist"
  sha256sum -- "${assets[@]##*/}" >"$evidence/SHA256SUMS"
)

files='[]'
for asset in "${assets[@]}"; do
  digest="$(sha256sum "$asset" | awk '{print $1}')"
  files="$(jq -c --arg name "$(basename "$asset")" --arg digest "sha256:$digest" \
    '. + [{name: $name, digest: $digest}]' <<<"$files")"
done

jq -n \
  --arg repository "$EVIDENCE_REPOSITORY" \
  --arg commit "$EVIDENCE_COMMIT" \
  --arg ref "$EVIDENCE_REF" \
  --arg version "$EVIDENCE_VERSION" \
  --arg workflow "$EVIDENCE_WORKFLOW" \
  --arg runId "$EVIDENCE_RUN_ID" \
  --arg runAttempt "$EVIDENCE_RUN_ATTEMPT" \
  --argjson platforms "$platforms" \
  --argjson subjects "$files" \
  --argjson validation "$validation_json" \
  '{schemaVersion: 1, repository: $repository, commit: $commit, ref: $ref, version: $version,
    workflow: $workflow, runId: $runId, runAttempt: $runAttempt, platforms: $platforms,
    subjects: $subjects, validation: $validation}' >"$evidence/provenance.json"

cat "$evidence/SHA256SUMS"
cat "$evidence/provenance.json"
