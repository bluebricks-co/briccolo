#!/usr/bin/env bash
# Automated Layer B (semantic heuristics via SQLite) + Layer C proxy (same queries MCP uses).
# Run locally or in CI after: go build -o briccolo ./cmd/briccolo
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BRICCOLO="${BRICCOLO:-$ROOT/briccolo}"
TMP="${LAYER_BC_TMP:-/tmp/briccolo-layer-bc}"
FAIL=0

log() { printf '%s\n' "$*"; }

die() { log "FAIL: $*"; FAIL=$((FAIL + 1)); }

need_sqlite() {
	command -v sqlite3 >/dev/null 2>&1 || {
		log "sqlite3 required"
		exit 1
	}
}

build_if_missing() {
	if [[ ! -x "$BRICCOLO" ]]; then
		(cd "$ROOT" && go build -o "$BRICCOLO" ./cmd/briccolo)
	fi
}

# Index repo; print DB path on stdout (last line from briccolo).
index_at() {
	local dir="$1"
	"$BRICCOLO" index "$dir" 2>&1 | sed -n 's/^Index complete\. DB: //p' | tail -1
}

sql() {
	sqlite3 -batch "$1" "$2"
}

build_if_missing
need_sqlite
rm -rf "$TMP"
mkdir -p "$TMP"

log "=== Layer B/C spot-check (tmp=$TMP) ==="

# --- 1) Terraform: VPC module ---
log "-- tf: terraform-aws-modules/terraform-aws-vpc"
git clone --depth=1 https://github.com/terraform-aws-modules/terraform-aws-vpc "$TMP/vpc"
DB="$(index_at "$TMP/vpc")"
[[ -f "$DB" ]] || { die "no DB for vpc"; DB=/dev/null; }
dep="$(sql "$DB" "SELECT COUNT(*) FROM edges WHERE type='DEPENDS_ON';")"
[[ "${dep:-0}" -ge 200 ]] || die "vpc: expected DEPENDS_ON >= 200, got $dep"
mod="$(sql "$DB" "SELECT id FROM nodes WHERE type='TFCodeModule' LIMIT 1;")"
[[ -n "$mod" ]] || die "vpc: no TFCodeModule"
out="$(sql "$DB" "SELECT COUNT(*) FROM edges WHERE type='DEPENDS_ON' AND source_id='$mod';")"
[[ "${out:-0}" -ge 1 ]] || die "vpc: module should have outbound DEPENDS_ON"
inc="$(sql "$DB" "SELECT COUNT(*) FROM edges WHERE type='INCLUDES' AND source_id='$mod';")"
[[ "${inc:-0}" -ge 1 ]] || die "vpc: local module should INCLUDES child files (got $inc)"
# Blast-radius proxy: some node has inbound DEPENDS_ON
inb="$(sql "$DB" "SELECT COUNT(*) FROM edges e JOIN nodes t ON e.target_id=t.id WHERE e.type='DEPENDS_ON' AND t.type='TFCodeResource';")"
[[ "${inb:-0}" -ge 10 ]] || die "vpc: expected inbound DEPENDS_ON to resources"
go run "$ROOT/cmd/validate-metrics" -repo "$TMP/vpc" -class terraform >/dev/null
log "   vpc: terraform Layer A PASS + module INCLUDES + DEPENDS_ON heuristics OK"

# --- 2) Helm: vault-helm ---
log "-- helm: hashicorp/vault-helm"
git clone --depth=1 https://github.com/hashicorp/vault-helm "$TMP/vh"
DB="$(index_at "$TMP/vh")"
[[ -f "$DB" ]] || die "no DB vault-helm"
charts="$(sql "$DB" "SELECT COUNT(*) FROM nodes WHERE type='HelmChart';")"
[[ "${charts:-0}" -ge 1 ]] || die "vault-helm: need HelmChart"
inc="$(sql "$DB" "SELECT COUNT(*) FROM edges WHERE type='INCLUDES';")"
[[ "${inc:-0}" -ge 1 ]] || die "vault-helm: need INCLUDES"
go run "$ROOT/cmd/validate-metrics" -repo "$TMP/vh" -class helm >/dev/null
log "   vault-helm: helm Layer A PASS + INCLUDES OK"

# --- 3) Terragrunt LIVE ---
log "-- terragrunt-live: gruntwork-io/terragrunt-infrastructure-live-example"
git clone --depth=1 https://github.com/gruntwork-io/terragrunt-infrastructure-live-example "$TMP/tg"
DB="$(index_at "$TMP/tg")"
units="$(sql "$DB" "SELECT COUNT(*) FROM nodes WHERE type='TGUnit';")"
[[ "${units:-0}" -ge 1 ]] || die "tg live: need TGUnit"
orph="$(sql "$DB" "SELECT COUNT(*) FROM nodes n WHERE n.type='TGUnit' AND n.id NOT IN (SELECT source_id FROM edges UNION SELECT target_id FROM edges);")"
[[ "${orph:-0}" -eq 0 ]] || die "tg live: TGUnit orphans=$orph"
inc="$(sql "$DB" "SELECT COUNT(*) FROM edges WHERE type='INCLUDES' AND source_id IN (SELECT id FROM nodes WHERE type='TGUnit');")"
[[ "${inc:-0}" -ge 1 ]] || die "tg live: expect TGUnit INCLUDES"
go run "$ROOT/cmd/validate-metrics" -repo "$TMP/tg" -class terragrunt-live >/dev/null
log "   gruntwork live: terragrunt-live Layer A PASS + TG INCLUDES OK"

# --- 4) Mixed: EKS karpenter example (TF + helm_release) ---
log "-- mixed: terraform-aws-modules/terraform-aws-eks (examples/karpenter)"
git clone --depth=1 https://github.com/terraform-aws-modules/terraform-aws-eks "$TMP/eks"
DB="$(index_at "$TMP/eks/examples/karpenter")"
hr="$(sql "$DB" "SELECT COUNT(*) FROM nodes WHERE type='TFCodeResource' AND label LIKE 'helm_release.%';")"
[[ "${hr:-0}" -ge 1 ]] || die "karpenter example: expected helm_release resource"
go run "$ROOT/cmd/validate-metrics" -repo "$TMP/eks/examples/karpenter" -class mixed >/dev/null
log "   karpenter example: mixed Layer A PASS + helm_release node OK"

if [[ "$FAIL" -gt 0 ]]; then
	log "=== DONE: $FAIL check(s) failed ==="
	exit 1
fi
log "=== Layer B/C spot-check: all automated checks passed ==="
log "Manual Layer C (viz, MCP interactive): see validation/LAYER_BC_RESULTS.md"
exit 0
