#!/usr/bin/env bash
# Clone all repos from repos.tsv, index, run validate-metrics. Requires git, go, network.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TSV="${ROOT}/validation/repos.tsv"
TMP="${VALIDATION_TMP:-/tmp/briccolo-validation}"
mkdir -p "$TMP"

echo "tmp dir: $TMP"
echo "repo root: $ROOT"
echo ""

failures=0
while IFS= read -r line || [[ -n "$line" ]]; do
	[[ -z "$line" || "$line" =~ ^# ]] && continue
	id="$(printf '%s' "$line" | cut -f1)"
	class="$(printf '%s' "$line" | cut -f2)"
	url="$(printf '%s' "$line" | cut -f3)"
	subpath="$(printf '%s' "$line" | cut -f4)"
	if [[ -z "${id:-}" || -z "${class:-}" || -z "${url:-}" ]]; then
		continue
	fi
	dest="${TMP}/${id}"
	echo "======== ${id} (${class}) ========"
	rm -rf "$dest"
	if ! git clone --depth=1 "$url" "$dest"; then
		echo "CLONE_FAIL ${id}"
		failures=$((failures + 1))
		continue
	fi
	sha="$(git -C "$dest" rev-parse HEAD)"
	echo "pinned_sha=${sha}"
	index_root="$dest"
	if [[ -n "${subpath:-}" ]]; then
		index_root="${dest}/${subpath}"
	fi
	if [[ ! -d "$index_root" ]]; then
		echo "MISSING_SUBPATH ${index_root}"
		failures=$((failures + 1))
		continue
	fi
	if ! go run -C "$ROOT" ./cmd/briccolo index "$index_root"; then
		echo "INDEX_FAIL ${id}"
		failures=$((failures + 1))
		continue
	fi
	if ! go run -C "$ROOT" ./cmd/validate-metrics -repo "$index_root" -class "$class"; then
		echo "METRICS_FAIL ${id}"
		failures=$((failures + 1))
	fi
	echo ""
done < "$TSV"

echo "done. clone/index/metric failures (approx): ${failures}"
exit 0
