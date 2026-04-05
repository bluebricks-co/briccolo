# Briccolo validation harness (50-repo program)

This directory implements the **systematic (Layer A)** checks and templates for **semantic (Layer B)** and **value (Layer C)** validation described in the product validation plan.

## Contents

| Artifact | Purpose |
|----------|---------|
| [repos.tsv](repos.tsv) | Machine-oriented catalog: 20 terraform, 10 helm, 10 terragrunt-live, 10 mixed |
| [VALIDATION_MATRIX.md](VALIDATION_MATRIX.md) | Human tracker: SHAs, metrics columns, Layer B/C status, triage log |
| [semantic-audit.template.md](semantic-audit.template.md) | Copy per repo for Layer B samples |
| [layer-c-scenarios.md](layer-c-scenarios.md) | Layer C scoring rubric |
| [layer-bc-spotcheck.sh](layer-bc-spotcheck.sh) | Fast Layer B/C automation (used in CI) |
| [LAYER_BC_RESULTS.md](LAYER_BC_RESULTS.md) | What automation covers + manual viz/MCP follow-up |
| [run-matrix.sh](run-matrix.sh) | Clone → `briccolo index` → `validate-metrics` for all rows (needs network) |

## Layer A — one repo

From the repository root:

```bash
go build -o /tmp/briccolo ./cmd/briccolo
/tmp/briccolo index /path/to/clone   # or a subpath from repos.tsv
go run ./cmd/validate-metrics -repo /path/to/clone -class terraform
```

**Classes**: `terraform` | `helm` | `terragrunt-live` | `mixed` (must match [repos.tsv](repos.tsv)).

**Gates** (summary):

- **Policy orphan %**: nodes with `type NOT IN ('TFVariable','TGConfig')` and no incident edges; report as `orphan_pct_policy`. **Registry-only `TFCodeModule`** nodes (module `source` not starting with `./`, `../`, or `/`) are excluded from this metric — they have no in-repo body to connect.
- **terraform**: orphan % &lt; 15%; if TF semantic nodes exist, `DEPENDS_ON` count / TF semantic nodes ≥ 0.5.
- **helm**: if any `HelmChart`, `INCLUDES` &gt; 0 and zero `HelmChart` orphans (no incident edges).
- **terragrunt-live**: zero `TGUnit` orphans; orphan % &lt; 15%.
- **mixed**: terraform-style gates when TF nodes exist; helm gates when charts exist; TG unit orphan gate when units exist.

JSON to stdout (default). Text: `-json=false`.

## CI (GitHub Actions)

- **[.github/workflows/ci.yml](../.github/workflows/ci.yml)** — on each PR/push to `main` or `master`: `go test`, `go build`, and [layer-bc-spotcheck.sh](layer-bc-spotcheck.sh) (four gold repos: TF, Helm, Terragrunt, mixed).
- **[.github/workflows/validation-matrix.yml](../.github/workflows/validation-matrix.yml)** — weekly (Sunday 06:00 UTC) and **workflow_dispatch**: full [run-matrix.sh](run-matrix.sh); uploads `validation-matrix.log` as an artifact.

## Full matrix (optional)

```bash
./validation/run-matrix.sh
```

Uses `/tmp/briccolo-validation` for clones unless `VALIDATION_TMP` is set. Continues on metric failure; check exit summaries in the script output.

**Note:** Very small Terragrunt sandboxes (e.g. a single `terragrunt.hcl` leaf with no `dependencies` / `include`) can fail **terragrunt-live** gates (`TGUnit` orphan, orphan %) even when the parser is correct. Treat those as **EXPECTED_GAP** for gate design or exclude them from the LIVE bucket.

**Indexer:** The default walk skips `.boilerplate`, `test/fixtures`, `docs/src/fixtures`, and `testdata` trees so upstream and Go test inputs (often intentionally invalid HCL) do not pollute the graph or crash indexing.

**Graph:** Local Terraform module sources (`./…`, `../…`, absolute paths) get **INCLUDES** from `TFCodeModule` into nodes under that directory. Terragrunt `terraform { source = "./dir" }` links **TGUnit** the same way.

## Pinning

Record `git rev-parse HEAD` for each clone in [VALIDATION_MATRIX.md](VALIDATION_MATRIX.md) **pinned_sha** after each run.

## Triage

Use the **Smoke / triage log** table in [VALIDATION_MATRIX.md](VALIDATION_MATRIX.md) for `EXPECTED_GAP` ([CLAUDE.md](../CLAUDE.md) known gaps) vs parser bugs.
