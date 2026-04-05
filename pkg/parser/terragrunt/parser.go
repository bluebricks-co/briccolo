package terragrunt

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// TerragruntParser parses terragrunt.hcl files.
type TerragruntParser struct{}

func New() *TerragruntParser { return &TerragruntParser{} }

func (p *TerragruntParser) Extensions() []string { return []string{".hcl"} }

var (
	depPathPattern = regexp.MustCompile(`"([^"]+)"`)
	hclFileRef     = regexp.MustCompile(`[\w./-]+\.hcl`)
)

func (p *TerragruntParser) Parse(path string, content []byte) (*parser.ParseResult, error) {
	base := filepath.Base(path)
	if base == ".terraform.lock.hcl" {
		return nil, nil
	}
	if base != "terragrunt.hcl" {
		return parseTGConfig(path), nil
	}
	return parseUnit(path, content)
}

func parseTGConfig(path string) *parser.ParseResult {
	name := strings.TrimSuffix(filepath.Base(path), ".hcl")
	nodeID := path + ":config." + name
	return &parser.ParseResult{
		Nodes: []parser.Node{{
			ID:       nodeID,
			Type:     parser.NodeTGConfig,
			Label:    "config." + name,
			FilePath: path,
			Properties: map[string]string{
				"config_name": name,
			},
		}},
	}
}

func parseUnit(path string, content []byte) (*parser.ParseResult, error) {
	file, diags := hclsyntax.ParseConfig(content, path, hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return nil, fmt.Errorf("hcl parse %s: %w", path, diags)
	}

	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return nil, fmt.Errorf("invalid body type in %s", path)
	}

	unitID := path + ":unit"
	unit := parser.Node{
		ID:       unitID,
		Type:     parser.NodeTGUnit,
		Label:    "unit." + sanitizePath(path),
		FilePath: path,
		Properties: map[string]string{
			"path": path,
		},
	}

	rootPageID := fmt.Sprintf("page:%s:root", unitID)
	result := &parser.ParseResult{
		Nodes: []parser.Node{unit},
		Pages: []parser.PageNode{{
			ID:      rootPageID,
			NodeID:  unitID,
			Content: string(content),
			Depth:   0,
		}},
	}

	parserCtx := unitParser{
		path:       path,
		content:    content,
		result:     result,
		unit:       &result.Nodes[0],
		rootPageID: rootPageID,
	}
	for _, block := range body.Blocks {
		parserCtx.handleBlock(block)
	}
	parserCtx.addInputsPage(body)

	return result, nil
}

type unitParser struct {
	path         string
	content      []byte
	result       *parser.ParseResult
	unit         *parser.Node
	rootPageID   string
	depPathIndex int
	includeIndex int
}

func (u *unitParser) handleBlock(block *hclsyntax.Block) {
	switch block.Type {
	case "dependency":
		u.addDependencyBlock(block)
	case "dependencies":
		u.addDependenciesBlock(block)
	case "include":
		u.addIncludeBlock(block)
	case "terraform":
		u.addTerraformBlock(block)
	case "remote_state":
		u.addRemoteStateBlock(block)
	case "generate":
		u.addGenerateBlock(block)
	}
}

func (u *unitParser) addDependencyBlock(block *hclsyntax.Block) {
	if len(block.Labels) != 1 || !dependencyEnabled(block) {
		return
	}

	name := block.Labels[0]
	depID := u.path + ":dep." + name
	depNode := parser.Node{
		ID:        depID,
		Type:      parser.NodeTGDependency,
		Label:     "dep." + name,
		FilePath:  u.path,
		StartLine: block.Range().Start.Line,
		EndLine:   block.Range().End.Line,
		Properties: map[string]string{
			"dep_name": name,
		},
	}
	if attr, ok := block.Body.Attributes["config_path"]; ok {
		if value := literalStringAttr(attr); value != "" {
			depNode.Properties["config_path"] = value
		}
	}

	u.result.Nodes = append(u.result.Nodes, depNode)
	u.result.Edges = append(u.result.Edges, parser.Edge{
		ID:       fmt.Sprintf("%s:dep:%s", u.unit.ID, name),
		SourceID: u.unit.ID,
		TargetID: depID,
		Type:     parser.EdgeDependsOn,
	})
}

func (u *unitParser) addDependenciesBlock(block *hclsyntax.Block) {
	attr, ok := block.Body.Attributes["paths"]
	if !ok {
		return
	}

	for _, match := range depPathPattern.FindAllStringSubmatch(attributeSource(u.content, attr), -1) {
		if len(match) < 2 || match[1] == "" {
			continue
		}
		u.unit.Properties[fmt.Sprintf("dep_path_%d", u.depPathIndex)] = match[1]
		u.depPathIndex++
	}
}

func (u *unitParser) addIncludeBlock(block *hclsyntax.Block) {
	includeName := "default"
	if len(block.Labels) == 1 {
		includeName = block.Labels[0]
	} else if len(block.Labels) > 1 {
		return
	}

	if attr, ok := block.Body.Attributes["path"]; ok {
		for _, ref := range hclFileRef.FindAllString(attributeSource(u.content, attr), -1) {
			u.unit.Properties[fmt.Sprintf("include_path_%d", u.includeIndex)] = ref
			u.includeIndex++
		}
	}
	if attr, ok := block.Body.Attributes["expose"]; ok {
		if value := literalValueString(attr); value != "" {
			u.unit.Properties["include_"+includeName+"_expose"] = value
		}
	}
	if attr, ok := block.Body.Attributes["merge_strategy"]; ok {
		if value := literalValueString(attr); value != "" {
			u.unit.Properties["include_"+includeName+"_merge_strategy"] = value
		}
	}
}

func (u *unitParser) addTerraformBlock(block *hclsyntax.Block) {
	if attr, ok := block.Body.Attributes["source"]; ok {
		if value := literalStringAttr(attr); value != "" {
			u.unit.Properties["source"] = value
		}
	}
}

func (u *unitParser) addRemoteStateBlock(block *hclsyntax.Block) {
	if attr, ok := block.Body.Attributes["backend"]; ok {
		if value := literalStringAttr(attr); value != "" {
			u.unit.Properties["remote_state_backend"] = value
		}
	}
}

func (u *unitParser) addGenerateBlock(block *hclsyntax.Block) {
	if len(block.Labels) == 1 {
		u.unit.Properties["generate_"+block.Labels[0]] = "true"
	}
}

func (u *unitParser) addInputsPage(body *hclsyntax.Body) {
	attr, ok := body.Attributes["inputs"]
	if !ok {
		return
	}

	u.result.Pages = append(u.result.Pages, parser.PageNode{
		ID:        fmt.Sprintf("page:%s:inputs", u.unit.ID),
		NodeID:    u.unit.ID,
		ParentID:  u.rootPageID,
		Content:   "inputs = " + attributeSource(u.content, attr),
		Depth:     1,
		StartLine: attr.Range().Start.Line,
		EndLine:   attr.Range().End.Line,
	})
}

func dependencyEnabled(block *hclsyntax.Block) bool {
	attr, ok := block.Body.Attributes["enabled"]
	if !ok {
		return true
	}
	enabled, ok := literalBoolAttr(attr)
	return !ok || enabled
}

func attributeSource(content []byte, attr *hclsyntax.Attribute) string {
	start := attr.Expr.StartRange().Start.Byte
	end := attr.Expr.Range().End.Byte
	if start < 0 || start >= end || end > len(content) {
		return ""
	}
	return string(content[start:end])
}

func literalStringAttr(attr *hclsyntax.Attribute) string {
	value, ok := literalValue(attr)
	if !ok || value.Type() != cty.String {
		return ""
	}
	return value.AsString()
}

func literalBoolAttr(attr *hclsyntax.Attribute) (bool, bool) {
	value, ok := literalValue(attr)
	if !ok || !value.Type().Equals(cty.Bool) {
		return false, false
	}
	return value.True(), true
}

func literalValueString(attr *hclsyntax.Attribute) string {
	value, ok := literalValue(attr)
	if !ok {
		return ""
	}
	switch {
	case value.Type() == cty.String:
		return value.AsString()
	case value.Type().Equals(cty.Bool):
		if value.True() {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func literalValue(attr *hclsyntax.Attribute) (cty.Value, bool) {
	value, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || !value.IsWhollyKnown() {
		return cty.NilVal, false
	}
	return value, true
}

// ResolveTerragruntEdges connects:
//   - TGUnit → TGConfig via include block path references (INCLUDES)
//   - TGUnit → TGUnit via dependencies.paths references (DEPENDS_ON)
//   - TGDependency → TGUnit via dependency.config_path references (DEPENDS_ON)
//   - TGUnit → Terraform (and other) nodes under terraform.source local paths (INCLUDES)
func ResolveTerragruntEdges(allNodes []parser.Node, pendingEdges []parser.Edge) []parser.Edge {
	configByPath := make(map[string]parser.Node)
	unitByDir := make(map[string]parser.Node)
	var dependencies []parser.Node

	for _, node := range allNodes {
		switch node.Type {
		case parser.NodeTGConfig:
			configByPath[filepath.Clean(node.FilePath)] = node
		case parser.NodeTGUnit:
			unitByDir[filepath.Clean(filepath.Dir(node.FilePath))] = node
		case parser.NodeTGDependency:
			dependencies = append(dependencies, node)
		}
	}

	edges := make([]parser.Edge, 0, len(pendingEdges))
	edges = append(edges, pendingEdges...)
	seen := make(map[string]bool)
	for _, edge := range edges {
		seen[edge.ID] = true
	}

	for _, dep := range dependencies {
		target, ok := resolveUnitByConfigPath(filepath.Dir(dep.FilePath), dep.Properties["config_path"], unitByDir)
		if !ok || target.ID == dep.ID {
			continue
		}
		appendUniqueEdge(&edges, seen, parser.Edge{
			ID:       fmt.Sprintf("tg:dependency:%s:%s", dep.ID, target.ID),
			SourceID: dep.ID,
			TargetID: target.ID,
			Type:     parser.EdgeDependsOn,
		})
	}

	for _, node := range allNodes {
		if node.Type != parser.NodeTGUnit {
			continue
		}

		unitDir := filepath.Dir(node.FilePath)
		for key, ref := range node.Properties {
			switch {
			case strings.HasPrefix(key, "include_path_"):
				cfg, ok := resolveIncludeTarget(unitDir, ref, configByPath)
				if !ok {
					continue
				}
				appendUniqueEdge(&edges, seen, parser.Edge{
					ID:       fmt.Sprintf("tg:includes:%s:%s", node.ID, cfg.ID),
					SourceID: node.ID,
					TargetID: cfg.ID,
					Type:     parser.EdgeIncludes,
				})
			case strings.HasPrefix(key, "dep_path_"):
				target, ok := resolveUnitByConfigPath(unitDir, ref, unitByDir)
				if !ok || target.ID == node.ID {
					continue
				}
				appendUniqueEdge(&edges, seen, parser.Edge{
					ID:       fmt.Sprintf("tg:depends:%s:%s", node.ID, target.ID),
					SourceID: node.ID,
					TargetID: target.ID,
					Type:     parser.EdgeDependsOn,
				})
			}
		}

		source := node.Properties["source"]
		if source == "" || !parser.IsLocalModuleSource(source) {
			continue
		}

		moduleRoot := filepath.Clean(filepath.Join(unitDir, source))
		for _, candidate := range allNodes {
			if candidate.ID == node.ID || candidate.FilePath == "" {
				continue
			}
			if !parser.FilePathUnderDir(moduleRoot, candidate.FilePath) {
				continue
			}
			appendUniqueEdge(&edges, seen, parser.Edge{
				ID:       fmt.Sprintf("tg:tfsource:%s:%s", node.ID, candidate.ID),
				SourceID: node.ID,
				TargetID: candidate.ID,
				Type:     parser.EdgeIncludes,
			})
		}
	}

	return edges
}

func resolveUnitByConfigPath(baseDir, ref string, unitByDir map[string]parser.Node) (parser.Node, bool) {
	if ref == "" {
		return parser.Node{}, false
	}
	target, ok := unitByDir[filepath.Clean(filepath.Join(baseDir, ref))]
	return target, ok
}

func resolveIncludeTarget(unitDir, ref string, configByPath map[string]parser.Node) (parser.Node, bool) {
	if ref == "" {
		return parser.Node{}, false
	}

	if filepath.IsAbs(ref) {
		target, ok := configByPath[filepath.Clean(ref)]
		return target, ok
	}

	candidate := filepath.Clean(filepath.Join(unitDir, ref))
	if target, ok := configByPath[candidate]; ok {
		return target, true
	}

	name := filepath.Base(ref)
	for dir := filepath.Clean(unitDir); ; dir = filepath.Dir(dir) {
		candidate = filepath.Join(dir, name)
		if target, ok := configByPath[candidate]; ok {
			return target, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}

	return parser.Node{}, false
}

func appendUniqueEdge(edges *[]parser.Edge, seen map[string]bool, edge parser.Edge) {
	if seen[edge.ID] {
		return
	}
	seen[edge.ID] = true
	*edges = append(*edges, edge)
}

func sanitizePath(path string) string {
	return strings.NewReplacer("/", "_", ".", "_", "\\", "_").Replace(path)
}
