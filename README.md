![Briccolo Logo](pkg/viz/ui/logo.svg)

# Briccolo

[![Go 1.22+](https://img.shields.io/badge/go-1.22%2B-blue)](https://go.dev)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue)](LICENSE)

**The open source knowledge graph for IaC.**

Your `.tf` files are a graph. Briccolo indexes them so your tools can query it.

Starting with IaC. Built to grow.

## Why Briccolo?

Your `.tf` files are not a bag of text. They're a graph.

Modules depend on outputs. Resources reference variables. Environments compose stacks. But every tool - linters, planners, AI agents - treats them as flat files. They miss the structure.

Briccolo builds a property graph from your code, stores it in SQLite, and exposes it over MCP so any AI agent or CLI can query it semantically:

- *"Which modules depend on this VPC output?"*
- *"What resources would change if I modify this variable?"*
- *"Show me all environments that use this Helm chart version."*
- *"What's the blast radius of rotating this IAM role?"*

## Quickstart

**Requirements:** Go 1.22+

```bash
# Install
git clone https://github.com/bluebricks-co/briccolo
cd briccolo
go build -o /usr/local/bin/briccolo ./cmd/briccolo

# Start the MCP server — indexes on startup, watches for file changes
cd ./infra && briccolo start

# One-off index without starting the server
briccolo index ./infra

# Open the interactive graph explorer
briccolo viz ./infra

# Or point at a remote repo
briccolo viz https://github.com/terraform-aws-modules/terraform-aws-vpc
```

![briccolo graph explorer — aws-ia/terraform-aws-eks-blueprints (881 nodes, 1416 edges)](docs/screenshot.jpg)

## Features

- **Zero-infra graph store** - SQLite at `~/.briccolo/<hash>/graph.db`, no server to run
- **Multi-dialect parsing** - Terraform / OpenTofu (`.tf`, `.tfstate`), Helm (`Chart.yaml`, `values.yaml`, templates), Terragrunt (`terragrunt.hcl`)
- **Dependency traversal** - follow `DEPENDS_ON` edges forward and backward, up to 20 hops
- **Blast radius analysis** - find every node affected by changing a resource
- **Code-to-state linking** - `REALIZED_AS` edges connect static `.tf` code to runtime `.tfstate`
- **PageIndex** - hierarchical intra-file navigation; agents drill into specific blocks without loading full files into context
- **Full-text search** - FTS5 over node labels and properties
- **MCP server** - stdio transport, works with Claude Code, Cursor, and any MCP-compatible agent
- **Interactive visualization** - Cytoscape.js graph explorer in the browser

## MCP Server

Briccolo exposes a standard MCP server over stdio transport:

```json
{
  "mcpServers": {
    "briccolo": {
      "command": "briccolo",
      "args": ["start"],
      "cwd": "/path/to/your/infra"
    }
  }
}
```

### Tools

| Tool | Description |
|------|-------------|
| `find_resources` | Filter nodes by type and name |
| `get_dependencies` | Transitive dependency traversal from a node |
| `get_blast_radius` | All nodes affected by changing a given resource |
| `get_code_location` | File path and line numbers for any node |
| `search` | Full-text search across node labels and properties |
| `get_resource_detail` | Node detail plus its full PageIndex block tree |
| `navigate_page` | Drill into a specific sub-block of a resource |

### PageIndex

Instead of dumping entire files into LLM context, Briccolo breaks each file into a hierarchical tree of pages. Agents navigate structure incrementally - "show me the `network_interfaces` block of this resource" - without paying for context they don't need.

## Graph Model

### Edge types

| Edge | Description |
|------|-------------|
| `DEPENDS_ON` | Resolved cross-reference between resources or modules |
| `INCLUDES` | Helm chart-to-template, Terragrunt include relationships |
| `REALIZED_AS` | Code node linked to its runtime state resource |

### Node types

| Type | Description |
|------|-------------|
| `TFCodeResource` | A Terraform `resource {}` block |
| `TFStateResource` | A resource found in `.tfstate` |
| `TFDataSource` | A `data {}` source |
| `TFLocal` | A Terraform `local` value |
| `TFVariable` | An input variable |
| `TFOutput` | A module output |
| `TFCodeModule` | A Terraform `module {}` call |
| `HelmChart` | A Helm chart (`Chart.yaml`) |
| `HelmValues` | A values file |
| `HelmTemplate` | A template file |
| `TGUnit` | A Terragrunt unit (`terragrunt.hcl`) |
| `TGConfig` | A Terragrunt config (`.hcl`) |
| `TGDependency` | A Terragrunt dependency |

## Architecture

```
briccolo index ./infra
    │
    ├── Parser layer (HCL / YAML)
    │   ├── Terraform parser     (.tf, .tfstate)
    │   ├── Helm parser          (Chart.yaml, values, templates)
    │   └── Terragrunt parser    (terragrunt.hcl, .hcl configs)
    │
    ├── Edge resolution phase
    │   └── EdgeResolvers link pending cross-references
    │       after all nodes are identified
    │
    ├── Linker
    │   └── REALIZED_AS edges — code nodes → state resources
    │
    ├── SQLite store (~/.briccolo/<hash>/graph.db)
    │   ├── nodes, edges, files, pages
    │   ├── FTS5 full-text search index
    │   └── communities table (reserved)
    │
    └── Output layer
        ├── MCP server (stdio)
        ├── Interactive viz (Cytoscape.js)
        └── JSON API (/api/graph)
```

## Contributing

### Dev setup

```bash
go build ./...
go test ./...
```

Briccolo validates parser accuracy against 10 real-world repositories including `terraform-aws-vpc`, `terraform-aws-eks`, and `bitnami/charts`. Pass criteria: orphan rate <15% (excluding `TFVariable` and `TGConfig`), HelmChart orphans = 0%, TGUnit orphans = 0%.

### Where help is wanted

- Real-world IaC repos that expose parser edge cases
- MCP tool design feedback from AI agent developers
- Complex HCL expression patterns that defeat current resolution
- New dialect parsers (CloudFormation, Pulumi)

Open an issue or start a discussion if you work on infrastructure and care about this problem.

## Roadmap

### Now
- [x] Terraform parsing (`.tf`, `.tfstate`)
- [x] Helm parsing
- [x] Terragrunt parsing
- [x] SQLite graph store with FTS5
- [x] MCP server (stdio)
- [x] PageIndex intra-file navigation
- [x] Code-to-state linking (`REALIZED_AS`)
- [x] Interactive Cytoscape.js visualization
- [x] OpenTofu support

### Next
- [ ] Cross-repo linking
- [ ] Full HCL expression evaluation in Terragrunt includes

### Future
- [ ] CloudFormation parser
- [ ] Pulumi parser
- [ ] General-purpose code graph (beyond IaC)
- [ ] CI/CD integration (GitHub Actions, ArgoCD)

## Scope

Briccolo is a **knowledge layer**. It understands code structure, relationships, and dependencies. It does not make decisions, enforce policies, or orchestrate deployments.

That boundary is intentional.

```
┌─────────────────────────────────────────────────┐
│                  Bluebricks                      │
│  cloud state · guardrails · decision trees       │
│  orchestration · environments · approvals        │
├─────────────────────────────────────────────────┤
│                   Briccolo                       │
│  code parsing · knowledge graph · MCP server    │
│  dependency resolution · blast radius · queries  │
└─────────────────────────────────────────────────┘
```

[Bluebricks](https://bluebricks.dev) is the commercial platform built on top of Briccolo. It adds the operational context: cloud state reconciliation, guardrails, decision trees, and environment orchestration.

Briccolo is the open source knowledge layer. It exists independently and is free to use, extend, and build on.

## License

[Apache 2.0](LICENSE)
