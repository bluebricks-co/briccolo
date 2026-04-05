package terraform

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// TerraformParser parses .tf HCL files.
type TerraformParser struct{}

func New() *TerraformParser { return &TerraformParser{} }

func (p *TerraformParser) Extensions() []string { return []string{".tf"} }

func (p *TerraformParser) Parse(path string, content []byte) (*parser.ParseResult, error) {
	file, diags := hclsyntax.ParseConfig(content, path, hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return nil, fmt.Errorf("hcl parse %s: %w", path, diags)
	}

	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return nil, fmt.Errorf("invalid body type in %s", path)
	}

	result := &parser.ParseResult{}
	for _, block := range body.Blocks {
		appendParseResult(result, parseTopLevelBlock(path, content, block))
	}

	return result, nil
}

func appendParseResult(dst *parser.ParseResult, src *parser.ParseResult) {
	if src == nil {
		return
	}
	dst.Nodes = append(dst.Nodes, src.Nodes...)
	dst.Edges = append(dst.Edges, src.Edges...)
	dst.Pages = append(dst.Pages, src.Pages...)
}

func parseTopLevelBlock(path string, content []byte, block *hclsyntax.Block) *parser.ParseResult {
	switch block.Type {
	case "resource":
		if len(block.Labels) != 2 {
			return nil
		}
		node, edges := parseResource(path, block)
		return blockResult(node, edges, BuildResourcePages(node.ID, block, content))
	case "module":
		if len(block.Labels) != 1 {
			return nil
		}
		node, edges := parseModule(path, block)
		return blockResult(node, edges, BuildResourcePages(node.ID, block, content))
	case "variable":
		if len(block.Labels) != 1 {
			return nil
		}
		node := parseVariable(path, block)
		return blockResult(node, nil, BuildResourcePages(node.ID, block, content))
	case "output":
		if len(block.Labels) != 1 {
			return nil
		}
		node, edges := parseOutput(path, block)
		return blockResult(node, edges, BuildResourcePages(node.ID, block, content))
	case "data":
		if len(block.Labels) != 2 {
			return nil
		}
		node, edges := parseDataSource(path, block)
		return blockResult(node, edges, BuildResourcePages(node.ID, block, content))
	case "locals":
		nodes, edges := parseLocals(path, block)
		return &parser.ParseResult{Nodes: nodes, Edges: edges}
	default:
		return nil
	}
}

func blockResult(node parser.Node, edges []parser.Edge, pages []parser.PageNode) *parser.ParseResult {
	return &parser.ParseResult{
		Nodes: []parser.Node{node},
		Edges: edges,
		Pages: pages,
	}
}

func nodeID(filePath, label string) string {
	return filePath + ":" + label
}

func newBlockNode(filePath string, block *hclsyntax.Block, nodeType parser.NodeType, label string, properties map[string]string) parser.Node {
	return parser.Node{
		ID:         nodeID(filePath, label),
		Type:       nodeType,
		Label:      label,
		Properties: properties,
		FilePath:   filePath,
		StartLine:  block.Range().Start.Line,
		EndLine:    block.Range().End.Line,
	}
}

func parseResource(filePath string, block *hclsyntax.Block) (parser.Node, []parser.Edge) {
	resourceType := block.Labels[0]
	resourceName := block.Labels[1]
	label := resourceType + "." + resourceName

	node := newBlockNode(filePath, block, parser.NodeTFCodeResource, label, map[string]string{
		"resource_type": resourceType,
		"resource_name": resourceName,
	})

	if resourceType == "helm_release" {
		if attr, ok := block.Body.Attributes["chart"]; ok {
			if value := evalStringAttr(attr); value != "" {
				node.Properties["chart_ref"] = value
			}
		}
		if attr, ok := block.Body.Attributes["repository"]; ok {
			if value := evalStringAttr(attr); value != "" {
				node.Properties["chart_repository"] = value
			}
		}
	}

	return node, extractBlockEdges(node.ID, filePath, block.Body)
}

func parseModule(filePath string, block *hclsyntax.Block) (parser.Node, []parser.Edge) {
	name := block.Labels[0]
	source := ""
	if attr, ok := block.Body.Attributes["source"]; ok {
		source = evalStringAttr(attr)
	}

	node := newBlockNode(filePath, block, parser.NodeTFCodeModule, "module."+name, map[string]string{
		"module_name": name,
		"source":      source,
	})
	return node, extractBlockEdges(node.ID, filePath, block.Body)
}

func parseDataSource(filePath string, block *hclsyntax.Block) (parser.Node, []parser.Edge) {
	dataType := block.Labels[0]
	dataName := block.Labels[1]
	label := "data." + dataType + "." + dataName

	node := newBlockNode(filePath, block, parser.NodeTFDataSource, label, map[string]string{
		"data_type": dataType,
		"data_name": dataName,
	})
	return node, extractBlockEdges(node.ID, filePath, block.Body)
}

func parseLocals(filePath string, block *hclsyntax.Block) ([]parser.Node, []parser.Edge) {
	var (
		nodes []parser.Node
		edges []parser.Edge
	)

	for _, name := range sortedAttributeNames(block.Body.Attributes) {
		attr := block.Body.Attributes[name]
		node := parser.Node{
			ID:    nodeID(filePath, "local."+name),
			Type:  parser.NodeTFLocal,
			Label: "local." + name,
			Properties: map[string]string{
				"local_name": name,
			},
			FilePath:  filePath,
			StartLine: attr.NameRange.Start.Line,
			EndLine:   attr.Expr.Range().End.Line,
		}
		nodes = append(nodes, node)
		edges = append(edges, extractExpressionEdges(node.ID, filePath, attr.Expr)...)
	}

	return nodes, edges
}

func parseVariable(filePath string, block *hclsyntax.Block) parser.Node {
	name := block.Labels[0]
	return newBlockNode(filePath, block, parser.NodeTFVariable, "var."+name, map[string]string{
		"variable_name": name,
	})
}

func parseOutput(filePath string, block *hclsyntax.Block) (parser.Node, []parser.Edge) {
	name := block.Labels[0]
	node := newBlockNode(filePath, block, parser.NodeTFOutput, "output."+name, map[string]string{
		"output_name": name,
	})
	return node, extractBlockEdges(node.ID, filePath, block.Body)
}

func extractBlockEdges(sourceID, filePath string, body *hclsyntax.Body) []parser.Edge {
	collector := edgeCollector{
		sourceID: sourceID,
		filePath: filePath,
		seen:     make(map[string]bool),
	}
	collector.walkBody(body)
	return collector.edges
}

func extractExpressionEdges(sourceID, filePath string, expr hclsyntax.Expression) []parser.Edge {
	collector := edgeCollector{
		sourceID: sourceID,
		filePath: filePath,
		seen:     make(map[string]bool),
	}
	collector.collect(expr)
	return collector.edges
}

type edgeCollector struct {
	sourceID string
	filePath string
	seen     map[string]bool
	edges    []parser.Edge
}

func (c *edgeCollector) walkBody(body *hclsyntax.Body) {
	for _, name := range sortedAttributeNames(body.Attributes) {
		c.collect(body.Attributes[name].Expr)
	}
	for _, nested := range body.Blocks {
		c.walkBody(nested.Body)
	}
}

func (c *edgeCollector) collect(expr hclsyntax.Expression) {
	for _, ref := range extractRefs(expr) {
		targetID := c.filePath + ":" + ref
		if targetID == c.sourceID || c.seen[targetID] {
			continue
		}
		c.seen[targetID] = true
		c.edges = append(c.edges, parser.Edge{
			ID:       fmt.Sprintf("dep:%s:%d", c.sourceID, len(c.edges)),
			SourceID: c.sourceID,
			TargetID: targetID,
			Type:     parser.EdgeDependsOn,
		})
	}
}

func extractRefs(expr hclsyntax.Expression) []string {
	var refs []string
	for _, traversal := range expr.Variables() {
		if ref := traversalToString(traversal); ref != "" {
			refs = append(refs, ref)
		}
	}
	return refs
}

func traversalToString(traversal hcl.Traversal) string {
	var parts []string
	for _, step := range traversal {
		switch value := step.(type) {
		case hcl.TraverseRoot:
			parts = append(parts, value.Name)
		case hcl.TraverseAttr:
			parts = append(parts, value.Name)
		}
	}
	if len(parts) >= 3 && parts[0] == "data" {
		return strings.Join(parts[:3], ".")
	}
	if len(parts) >= 2 {
		return strings.Join(parts[:2], ".")
	}
	return ""
}

// evalStringAttr evaluates an attribute expression as a string literal.
// Returns empty string if the expression is not a static string.
func evalStringAttr(attr *hclsyntax.Attribute) string {
	value, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || value.Type() != cty.String {
		return ""
	}
	return value.AsString()
}

// ResolveModuleIncludes links TFCodeModule nodes to all graph nodes under a local module source path (INCLUDES).
func ResolveModuleIncludes(allNodes []parser.Node, pendingEdges []parser.Edge) []parser.Edge {
	edges := pendingEdges
	seen := make(map[string]bool)

	for _, node := range allNodes {
		if node.Type != parser.NodeTFCodeModule {
			continue
		}

		source := node.Properties["source"]
		if source == "" || !parser.IsLocalModuleSource(source) {
			continue
		}

		moduleRoot := filepath.Clean(filepath.Join(filepath.Dir(node.FilePath), source))
		for _, candidate := range allNodes {
			if candidate.ID == node.ID || candidate.FilePath == "" {
				continue
			}
			if !parser.FilePathUnderDir(moduleRoot, candidate.FilePath) {
				continue
			}

			edgeID := fmt.Sprintf("tf:modincludes:%s:%s", node.ID, candidate.ID)
			if seen[edgeID] {
				continue
			}
			seen[edgeID] = true
			edges = append(edges, parser.Edge{
				ID:       edgeID,
				SourceID: node.ID,
				TargetID: candidate.ID,
				Type:     parser.EdgeIncludes,
			})
		}
	}

	return edges
}

// ResolveEdges resolves cross-file DEPENDS_ON edges given all known nodes.
func ResolveEdges(allNodes []parser.Node, pendingEdges []parser.Edge) []parser.Edge {
	labelToID := make(map[string]string, len(allNodes))
	for _, node := range allNodes {
		labelToID[node.Label] = node.ID
		labelToID[node.FilePath+":"+node.Label] = node.ID
	}

	resolved := make([]parser.Edge, 0, len(pendingEdges))
	for _, edge := range pendingEdges {
		if _, ok := labelToID[edge.TargetID]; ok {
			resolved = append(resolved, edge)
			continue
		}

		parts := strings.SplitN(edge.TargetID, ":", 2)
		if len(parts) != 2 {
			continue
		}
		targetID, ok := labelToID[parts[1]]
		if !ok {
			continue
		}
		edge.TargetID = targetID
		resolved = append(resolved, edge)
	}

	return resolved
}
