package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/pageindex"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Serve starts the MCP server in stdio mode.
func Serve(store *sqlite.Store) error {
	srv := server.NewMCPServer(
		"briccolo",
		"0.2.0",
		server.WithToolCapabilities(false),
		server.WithResourceCapabilities(false, false),
		server.WithPromptCapabilities(false),
		server.WithRecovery(),
		server.WithInstructions(`briccolo is an IaC knowledge graph for Terraform, Helm, and Terragrunt repos.

Node types available:
  TFCodeResource  – Terraform managed resource (e.g. aws_instance.web)
  TFDataSource    – Terraform data source (e.g. data.aws_ami.ubuntu)
  TFLocal         – Terraform local value (e.g. local.vpc_id)
  TFVariable      – Terraform input variable (e.g. var.region)
  TFOutput        – Terraform output value (e.g. output.cluster_endpoint)
  TFCodeModule    – Terraform module call (e.g. module.vpc)
  TFStateResource – Terraform state resource (from tfstate files)
  HelmChart       – Helm Chart.yaml (e.g. chart.nginx)
  HelmValues      – Helm values.yaml (e.g. values.nginx)
  HelmTemplate    – Helm template manifest (e.g. Deployment.app)
  TGUnit          – Terragrunt unit (a deployable terragrunt.hcl)
  TGConfig        – Terragrunt shared config (root.hcl, _envcommon/*.hcl)
  TGDependency    – Terragrunt explicit dependency block

Edge types: DEPENDS_ON (data flow / ordering), INCLUDES (containment), REALIZED_AS (code↔state).

Workflow: use search or find_resources to locate nodes, then get_dependencies or get_blast_radius to traverse the graph, and get_resource_detail to inspect source.`),
	)

	registerTools(srv, store)
	registerResources(srv, store)
	registerPrompts(srv, store)

	return server.ServeStdio(srv)
}

func registerTools(s *server.MCPServer, store *sqlite.Store) {
	s.AddTool(
		mcpgo.NewTool("find_resources",
			mcpgo.WithDescription(`Find IaC nodes by type or name.

type can be a node type (TFCodeResource, HelmChart, TGUnit…) or a Terraform resource_type (aws_instance, helm_release…).
name filters by node label or Terraform resource name using substring matching.
Leave both empty to list all nodes.

Returns a JSON array of node objects with id, type, label, file_path, start_line, properties.`),
			mcpgo.WithString("type", mcpgo.Description("Node type or Terraform resource_type to filter by.")),
			mcpgo.WithString("name", mcpgo.Description(`Node label or resource-name substring to match (e.g. "module.vpc", "aws_instance", "main")`)),
			mcpgo.WithReadOnlyHintAnnotation(true),
			mcpgo.WithOpenWorldHintAnnotation(false),
			mcpgo.WithTitleAnnotation("Find Resources"),
		),
		mcpgo.NewTypedToolHandler(func(ctx context.Context, req mcpgo.CallToolRequest, args struct {
			Type string `json:"type"`
			Name string `json:"name"`
		}) (*mcpgo.CallToolResult, error) {
			return marshalToolResult(store.FindResources(args.Type, args.Name))
		}),
	)

	s.AddTool(
		mcpgo.NewTool("get_dependencies",
			mcpgo.WithTitleAnnotation("Get Dependencies"),
			mcpgo.WithDescription(`Return all nodes that the given node depends on, transitively (BFS, max depth 20).

Follows DEPENDS_ON edges: Terraform resource/module/data/local attribute references,
Helm chart dependencies, and Terragrunt unit dependencies.

Use this to understand what must exist before deploying a resource.
Returns a JSON array of node objects.`),
			mcpgo.WithString("id", mcpgo.Description("Node ID (from find_resources or search)"), mcpgo.Required()),
			mcpgo.WithReadOnlyHintAnnotation(true),
			mcpgo.WithOpenWorldHintAnnotation(false),
		),
		mcpgo.NewTypedToolHandler(func(ctx context.Context, req mcpgo.CallToolRequest, args struct {
			ID string `json:"id"`
		}) (*mcpgo.CallToolResult, error) {
			return marshalToolResult(store.GetDependencies(args.ID))
		}),
	)

	s.AddTool(
		mcpgo.NewTool("get_blast_radius",
			mcpgo.WithDescription(`Return all nodes that transitively depend on the given node (reverse DEPENDS_ON, max depth 20).

Everything in the result would be affected if the given node changed or were removed.
Use this before modifying a shared resource (VPC, IAM role, base module) to understand impact.
Returns a JSON array of node objects.`),
			mcpgo.WithString("id", mcpgo.Description("Node ID (from find_resources or search)"), mcpgo.Required()),
			mcpgo.WithReadOnlyHintAnnotation(true),
			mcpgo.WithOpenWorldHintAnnotation(false),
		),
		mcpgo.NewTypedToolHandler(func(ctx context.Context, req mcpgo.CallToolRequest, args struct {
			ID string `json:"id"`
		}) (*mcpgo.CallToolResult, error) {
			return marshalToolResult(store.GetBlastRadius(args.ID))
		}),
	)

	s.AddTool(
		mcpgo.NewTool("get_code_location",
			mcpgo.WithDescription(`Return the source file path and line range where a node is declared.

Returns JSON: { id, label, file_path, start_line, end_line }
Returns an error if the ID does not exist.`),
			mcpgo.WithString("id", mcpgo.Description("Node ID (from find_resources or search)"), mcpgo.Required()),
			mcpgo.WithReadOnlyHintAnnotation(true),
			mcpgo.WithOpenWorldHintAnnotation(false),
		),
		mcpgo.NewTypedToolHandler(func(ctx context.Context, req mcpgo.CallToolRequest, args struct {
			ID string `json:"id"`
		}) (*mcpgo.CallToolResult, error) {
			node, err := store.GetCodeLocation(args.ID)
			if err != nil {
				return mcpgo.NewToolResultError(err.Error()), nil
			}
			if node == nil {
				return notFoundResult("node", args.ID), nil
			}
			return marshalValue(map[string]any{
				"id":         node.ID,
				"label":      node.Label,
				"file_path":  node.FilePath,
				"start_line": node.StartLine,
				"end_line":   node.EndLine,
			})
		}),
	)

	s.AddTool(
		mcpgo.NewTool("search",
			mcpgo.WithDescription(`Full-text search across all node labels and properties.

Supports FTS5 syntax: prefix wildcards (vpc*), AND/OR, exact phrases ("security group").
Searches TFCodeResource, TFCodeModule, HelmChart, TGUnit, and all other node types.
Returns up to 50 matching nodes as a JSON array.`),
			mcpgo.WithString("query", mcpgo.Description(`Search terms. Examples: "karpenter", "aws_eks*", "module.vpc"`), mcpgo.Required()),
			mcpgo.WithReadOnlyHintAnnotation(true),
			mcpgo.WithOpenWorldHintAnnotation(false),
		),
		mcpgo.NewTypedToolHandler(func(ctx context.Context, req mcpgo.CallToolRequest, args struct {
			Query string `json:"query"`
		}) (*mcpgo.CallToolResult, error) {
			if args.Query == "" {
				return marshalValue([]any{})
			}
			return marshalToolResult(store.Search(args.Query))
		}),
	)

	s.AddTool(
		mcpgo.NewTool("get_resource_detail",
			mcpgo.WithDescription(`Return a node plus its full intra-file block tree (HCL arguments, nested blocks, raw content).

Use after find_resources or search to inspect the exact configuration of a resource.
Returns JSON: { node: {...}, pages: [{id, content, children: [...]}] }

Call navigate_page with a page_id from the pages array to drill deeper into nested blocks.`),
			mcpgo.WithString("id", mcpgo.Description("Node ID (from find_resources or search)"), mcpgo.Required()),
			mcpgo.WithReadOnlyHintAnnotation(true),
			mcpgo.WithOpenWorldHintAnnotation(false),
		),
		mcpgo.NewTypedToolHandler(func(ctx context.Context, req mcpgo.CallToolRequest, args struct {
			ID string `json:"id"`
		}) (*mcpgo.CallToolResult, error) {
			node, err := store.GetCodeLocation(args.ID)
			if err != nil {
				return mcpgo.NewToolResultError(err.Error()), nil
			}
			if node == nil {
				return notFoundResult("node", args.ID), nil
			}
			trees, err := pageindex.ResourceDetail(store, args.ID)
			if err != nil {
				return mcpgo.NewToolResultError(err.Error()), nil
			}
			return marshalValue(map[string]any{"node": node, "pages": trees})
		}),
	)

	s.AddTool(
		mcpgo.NewTool("navigate_page",
			mcpgo.WithDescription(`Return a PageIndex page and its direct children.

Use to drill into the block structure of a resource returned by get_resource_detail.
Returns JSON: { page: {id, content, ...}, children: [{id, content, ...}] }

Navigate recursively using child page_id values to explore nested HCL blocks.`),
			mcpgo.WithString("page_id", mcpgo.Description("Page ID from a get_resource_detail response"), mcpgo.Required()),
			mcpgo.WithReadOnlyHintAnnotation(true),
			mcpgo.WithOpenWorldHintAnnotation(false),
		),
		mcpgo.NewTypedToolHandler(func(ctx context.Context, req mcpgo.CallToolRequest, args struct {
			PageID string `json:"page_id"`
		}) (*mcpgo.CallToolResult, error) {
			tree, err := pageindex.Navigate(store, args.PageID)
			if err != nil {
				return mcpgo.NewToolResultError(err.Error()), nil
			}
			if tree == nil {
				return notFoundResult("page", args.PageID), nil
			}
			return marshalValue(tree)
		}),
	)
}

func marshalToolResult(value any, err error) (*mcpgo.CallToolResult, error) {
	if err != nil {
		return mcpgo.NewToolResultError(err.Error()), nil
	}
	return marshalValue(value)
}

func marshalValue(value any) (*mcpgo.CallToolResult, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return mcpgo.NewToolResultError(err.Error()), nil
	}
	return mcpgo.NewToolResultText(string(data)), nil
}

func notFoundResult(kind, id string) *mcpgo.CallToolResult {
	return mcpgo.NewToolResultError(fmt.Sprintf("%s not found: %s", kind, id))
}

func registerResources(s *server.MCPServer, store *sqlite.Store) {
	tmpl := mcpgo.NewResourceTemplate(
		"graph://nodes/{id}",
		"IaC Graph Node",
		mcpgo.WithTemplateDescription("A node in the IaC knowledge graph. id is the full node ID from find_resources or search."),
		mcpgo.WithTemplateMIMEType("application/json"),
	)
	s.AddResourceTemplate(tmpl, func(ctx context.Context, req mcpgo.ReadResourceRequest) ([]mcpgo.ResourceContents, error) {
		id := strings.TrimPrefix(req.Params.URI, "graph://nodes/")
		node, err := store.GetCodeLocation(id)
		if err != nil {
			return nil, err
		}
		if node == nil {
			return nil, fmt.Errorf("node not found: %s", id)
		}
		data, err := json.Marshal(node)
		if err != nil {
			return nil, err
		}
		return []mcpgo.ResourceContents{
			mcpgo.TextResourceContents{
				URI:      req.Params.URI,
				MIMEType: "application/json",
				Text:     string(data),
			},
		}, nil
	})
}

func registerPrompts(s *server.MCPServer, store *sqlite.Store) {
	s.AddPrompt(
		mcpgo.NewPrompt("blast_radius_analysis",
			mcpgo.WithPromptDescription("Analyze the blast radius of a change to an IaC node"),
			mcpgo.WithArgument("node_id",
				mcpgo.RequiredArgument(),
				mcpgo.ArgumentDescription("The node ID to analyze (from find_resources or search)"),
			),
		),
		func(ctx context.Context, req mcpgo.GetPromptRequest) (*mcpgo.GetPromptResult, error) {
			nodeID := req.Params.Arguments["node_id"]
			return &mcpgo.GetPromptResult{
				Description: fmt.Sprintf("Blast radius analysis for node %s", nodeID),
				Messages: []mcpgo.PromptMessage{
					mcpgo.NewPromptMessage(mcpgo.RoleUser, mcpgo.NewTextContent(fmt.Sprintf(
						`Analyze the blast radius of changing or removing node %q in this IaC knowledge graph.

Steps:
1. Call get_blast_radius with id=%q to find all transitively affected nodes
2. Call get_code_location for each affected node to understand what files would need changes
3. Group affected nodes by type (TFCodeResource, TFCodeModule, HelmChart, etc.)
4. Summarize: how many resources are affected, which are highest risk, what manual changes would be needed`, nodeID, nodeID))),
				},
			}, nil
		},
	)
}
