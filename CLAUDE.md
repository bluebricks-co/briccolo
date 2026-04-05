# briccolo — CLAUDE.md

IaC knowledge graph CLI. Parses Terraform, Helm, and Terragrunt repos into a SQLite graph and exposes it via MCP.

## Commands

```bash
go build ./...                          # build all packages
go test ./...                           # run all tests
go build -o /tmp/briccolo ./cmd/briccolo

briccolo index <repo-path>             # parse → SQLite (~/.briccolo/<hash>/graph.db)
briccolo start [-r <repo>]             # index + MCP stdio server + file watcher
briccolo viz [<path-or-git-url>]       # index + open browser visualization
```

## Architecture

```
cmd/briccolo/       cobra CLI: index.go, serve.go (start cmd), viz.go
pkg/parser/         Parser interface + implementations
  terraform/        .tf files → TFCodeResource, TFDataSource, TFLocal, TFVariable, TFOutput, TFCodeModule
  terraform/state.go .tfstate → TFStateResource
  helm/             Chart.yaml, values.yaml, templates/ → HelmChart, HelmValues, HelmTemplate
  terragrunt/       terragrunt.hcl → TGUnit, TGConfig, TGDependency
pkg/indexer/        Orchestrates parsing, incremental hashing, EdgeResolver pipeline
pkg/graph/sqlite/   SQLite store: BFS queries (GetDependencies, GetBlastRadius), FTS5 search
pkg/mcp/            MCP server (mcp-go v0.46.0): 7 tools, resource template, 3 prompts
pkg/viz/            HTTP server embedding cytoscape.js UI (go:embed pkg/viz/ui/)
pkg/linker/         REALIZED_AS edges between TFCodeResource and TFStateResource
pkg/pageindex/      Page tree navigation for intra-file block structure
```

## Parser interface

```go
type Parser interface {
    Extensions() []string
    Parse(path string, content []byte) (*ParseResult, error)
}
type ParseResult struct { Nodes []Node; Edges []Edge; Pages []PageNode }
```

All parsers return `*ParseResult`. Internal helpers may return 4-tuples; only the interface method returns `*ParseResult`.

## Graph model

**Node types:**
| Type | Source | Description |
|------|--------|-------------|
| TFCodeResource | resource {} | Terraform managed resource |
| TFDataSource | data {} | Terraform data source |
| TFLocal | locals {} | Terraform local value |
| TFVariable | variable {} | Terraform input variable |
| TFOutput | output {} | Terraform output value |
| TFCodeModule | module {} | Terraform module call |
| TFStateResource | .tfstate | Deployed state resource |
| HelmChart | Chart.yaml | Helm chart definition |
| HelmValues | values.yaml | Helm values file |
| HelmTemplate | templates/*.yaml | Kubernetes manifest template |
| TGUnit | terragrunt.hcl | Terragrunt deployable unit |
| TGConfig | *.hcl (non-unit) | Terragrunt shared config (root.hcl, _envcommon/*.hcl) |
| TGDependency | dependency {} | Terragrunt explicit dependency block |

**Edge types:**
- `DEPENDS_ON` — data flow / execution ordering (TF attribute references, Helm chart deps, TG unit deps)
- `INCLUDES` — containment (HelmChart→templates/values, TGUnit→TGConfig)
- `REALIZED_AS` — code↔state link (TFCodeResource→TFStateResource)

## Edge resolver pipeline

Registered in `cmd/briccolo/index.go` via `indexer.WithEdgeResolvers(...)`. All resolvers have signature:

```go
func(nodes []parser.Node, pending []parser.Edge) []parser.Edge
```

Resolvers must return `pending` appended with new edges — not a fresh slice.

| Resolver | What it does |
|----------|-------------|
| `tfparser.ResolveEdges` | Resolves cross-file `file:label` TargetIDs to actual node IDs |
| `helmparser.ResolveHelmEdges` | INCLUDES (chart→values/templates), DEPENDS_ON (chart→dep charts, helm_release→chart) |
| `tgparser.ResolveTerragruntEdges` | INCLUDES (TGUnit→TGConfig via include refs), DEPENDS_ON (TGUnit→TGUnit via dependencies.paths) |

## Terraform parser details

- Scans **all** attribute expressions in resource/module/output/data/locals blocks for HCL traversals
- `data.*.*` references are 3-part traversals — handled in `traversalToString`
- `local.*` references resolve to `TFLocal` nodes in the same file
- `helm_release` resources: `chart` and `repository` attributes stored as `chart_ref`/`chart_repository` properties for post-parse Helm linking
- Does NOT evaluate complex HCL expressions — only literal strings via `attr.Expr.Value(nil)`

## Helm parser details

- `Chart.yaml` dependencies field → `dep_chart_N` properties for post-parse chart→chart edges
- `templates/_*.tpl` files → `HelmTemplate` with `role=partial` (not rendered as K8s manifests)
- `templates/NOTES.txt` → `HelmTemplate` with `role=notes`
- `helm_release` TFCodeResource → HelmChart matching by chart name (best-effort, local charts only)

## Terragrunt parser details

- Non-`terragrunt.hcl` HCL files → `TGConfig` nodes (except `.terraform.lock.hcl`)
- `include {}` blocks: filename refs extracted via regex (tolerates Terragrunt functions like `find_in_parent_folders`)
- `dependencies {}` (plural): `paths = [...]` stored as `dep_path_N` properties, resolved to TGUnit→TGUnit DEPENDS_ON edges
- `dependency { enabled = false }` → edge suppressed
- `include { expose, merge_strategy }` → stored as unit properties

## MCP server (pkg/mcp/)

Uses `mcp-go v0.46.0`. Best practices applied per spec 2025-11-25:

- `WithRecovery()` — panics don't kill stdio process
- `WithInstructions()` — server-level node/edge type reference for LLMs
- All 7 tools use `NewTypedToolHandler` with Go struct arg binding
- All tools: `WithReadOnlyHintAnnotation(true)` + `WithOpenWorldHintAnnotation(false)` (local DB = closed world)
- Errors via `NewToolResultError` (sets `isError: true`)
- Resource template: `graph://nodes/{id}` → node lookup by ID
- Prompts: `blast_radius_analysis`, `dependency_chain`, `explain_module`

## Visualization (pkg/viz/ui/)

- `cytoscape.js` (MIT, actively maintained) — chosen over sigma.js (low commit velocity) and force-graph (perf at scale)
- All dynamic DOM content uses `textContent` — no `innerHTML` with graph data
- Assets embedded via `go:embed` in `pkg/viz/server.go`

## Semantic review methodology

Quantitative metrics (orphan rate, edge counts) tell you the graph is *connected*, not that it's *correct*. Semantic reviews verify that edges reflect real infrastructure semantics.

### How to run a semantic review

Pick a well-understood resource from an indexed repo and verify its edges match what a DevOps engineer would expect.

```bash
DB=~/.briccolo/<hash>/graph.db

# 1. Find a central resource
sqlite3 "$DB" "SELECT id, label FROM nodes WHERE label='aws_eks_cluster.this';"

# 2. Check outbound DEPENDS_ON (what does it depend on?)
sqlite3 "$DB" "
  SELECT e.type, tn.label, tn.type
  FROM edges e JOIN nodes tn ON e.target_id = tn.id
  WHERE e.source_id = '<id>'
  ORDER BY tn.type, tn.label;"

# 3. Check inbound DEPENDS_ON (what depends on it = blast radius)
sqlite3 "$DB" "
  SELECT e.type, sn.label, sn.type
  FROM edges e JOIN nodes sn ON e.source_id = sn.id
  WHERE e.target_id = '<id>'
  ORDER BY sn.type, sn.label;"
```

Then open the source file and cross-check:

```bash
# Find the file
sqlite3 "$DB" "SELECT file_path, start_line FROM nodes WHERE label='aws_eks_cluster.this';"

# Read it
cat <file_path>
```

### What to look for

**Correct patterns (should be present):**
- `resource "aws_eks_cluster" "this"` references `aws_iam_role_policy_attachment.this` in `depends_on` → DEPENDS_ON edge ✓
- `aws_eks_addon.this` references `aws_eks_cluster.this.name` → DEPENDS_ON edge ✓
- `output "cluster_endpoint"` references `aws_eks_cluster.this` → DEPENDS_ON edge ✓
- `module.eks` passes `vpc_id = aws_vpc.main.id` → DEPENDS_ON from module to resource ✓
- `HelmChart` with `dependencies` in Chart.yaml → DEPENDS_ON to dep chart ✓
- `TGUnit` with `include "root"` → INCLUDES to `TGConfig` ✓

**Wrong patterns (indicate parser bugs):**
- Central resource has 0 outbound edges despite obvious references in its body
- Edge direction reversed (A depends on B, but graph shows B depends on A)
- `data.*` references not generating edges (was a bug, now fixed)
- `local.*` references not generating edges (was a bug, now fixed)
- Large cluster of nodes with no edges to anything (entire block type being silently dropped)

**Expected orphans (not bugs):**
- `TFVariable` nodes with no outbound edges — variables are sources, not dependants
- `TGConfig` nodes with no edges — some configs are discovered implicitly by `find_in_parent_folders`
- `TFVariable`/`TFOutput` in modules with very generic names (`var.name`, `var.tags`) — may be deduplicated by label, losing cross-file resolution

### Edge semantics reference

| Scenario | Expected edge | Direction |
|----------|--------------|-----------|
| Resource A references resource B's attribute | DEPENDS_ON | A → B |
| Resource uses `depends_on = [B]` | DEPENDS_ON | A → B |
| Module block passes `x = resource.B.attr` | DEPENDS_ON | module → B |
| Output references resource | DEPENDS_ON | output → resource |
| Data source has filter referencing resource | DEPENDS_ON | data → resource |
| Local references resource | DEPENDS_ON | local → resource |
| HelmChart has Chart.yaml dependency | DEPENDS_ON | chart → dep_chart |
| helm_release resource deploys a chart | DEPENDS_ON | TFCodeResource → HelmChart |
| HelmChart → its templates/values files | INCLUDES | chart → template/values |
| TGUnit includes a config file | INCLUDES | unit → config |
| TGUnit has `dependencies { paths = [...] }` | DEPENDS_ON | unit → target_unit |
| TFCodeResource matched to TFStateResource | REALIZED_AS | code → state |

### Common false positives

- **`var.tags` edges**: Many resources reference `var.tags` — this generates lots of DEPENDS_ON edges to the variable. These are correct but noisy. Not a bug.
- **`self.*` references** in `connection`/`provisioner` blocks — `traversalToString` returns `"self.something"` which won't resolve to any node. These are dropped silently by `ResolveEdges`. Correct behavior.
- **`each.*`, `count.*` meta-references** — same, dropped silently. Correct.

## Validation baseline (10 repos)

Pass criteria: orphan rate <15% (excl TFVariable, TGConfig), HelmChart orphans = 0%, TGUnit orphans = 0%.

All 10 currently passing: terraform-aws-vpc, terraform-aws-eks, terraform-aws-rds, aws-ia/terraform-aws-eks-blueprints, aws-ia/terraform-aws-vpc, terraform-aws-consul, prometheus-community/helm-charts, bitnami/charts, terragrunt-infrastructure-live-example, terraform-aws-vault.

## Known gaps (not yet implemented)

- Terraform `dynamic` blocks in provider body (depth 2+) — expressions not scanned
- `lifecycle.precondition`/`postcondition` conditions — depth 3, currently missed
- Module local-path source → INCLUDES to in-repo files under `./` / `../` / absolute `source` (registry modules still have no in-repo edge target)
- `moved` blocks → REALIZED_AS edges between renamed resources
- `locals` blocks: not all `local.*` cross-file references resolve (variables.tf pattern works, other files may not)
- `outputSchema` on MCP tools (mcp-go supports it; deferred until client support matures)
