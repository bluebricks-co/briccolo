package helm

import (
	"fmt"
	"bytes"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	"gopkg.in/yaml.v3"
)

// HelmParser parses Helm chart files: Chart.yaml, values.yaml, templates/*.yaml
type HelmParser struct{}

func New() *HelmParser { return &HelmParser{} }

func (p *HelmParser) Extensions() []string { return []string{".yaml", ".yml", ".txt"} }

func (p *HelmParser) Parse(path string, content []byte) (*parser.ParseResult, error) {
	base := filepath.Base(path)
	dir := filepath.Base(filepath.Dir(path))

	switch {
	case base == "Chart.yaml" || base == "Chart.yml":
		return parseChart(path, content)
	case base == "values.yaml" || base == "values.yml":
		return parseValues(path, content)
	case dir == "templates":
		return parseTemplate(path, content)
	default:
		return nil, nil
	}
}

func parseChart(path string, content []byte) (*parser.ParseResult, error) {
	var chart map[string]any
	if err := yaml.Unmarshal(content, &chart); err != nil {
		return nil, fmt.Errorf("yaml unmarshal chart %s: %w", path, err)
	}

	name, _ := chart["name"].(string)
	version, _ := chart["version"].(string)
	description, _ := chart["description"].(string)

	nodeID := path + ":chart." + name
	node := parser.Node{
		ID:       nodeID,
		Type:     parser.NodeHelmChart,
		Label:    "chart." + name,
		FilePath: path,
		Properties: map[string]string{
			"name":        name,
			"version":     version,
			"description": description,
		},
	}

	if deps, ok := chart["dependencies"].([]any); ok {
		for i, dep := range deps {
			depMap, ok := dep.(map[string]any)
			if !ok {
				continue
			}
			depName, _ := depMap["name"].(string)
			if depName == "" {
				continue
			}
			node.Properties[fmt.Sprintf("dep_chart_%d", i)] = depName
		}
	}

	rootID := parser.PageID(nodeID, "root")
	pages := []parser.PageNode{{ID: rootID, NodeID: nodeID, Content: string(content), Depth: 0}}
	pages = append(pages, buildValuePages(nodeID, rootID, chart, 1, nil)...)

	return &parser.ParseResult{Nodes: []parser.Node{node}, Pages: pages}, nil
}

func parseValues(path string, content []byte) (*parser.ParseResult, error) {
	var values map[string]any
	if err := yaml.Unmarshal(content, &values); err != nil {
		return nil, fmt.Errorf("yaml unmarshal values %s: %w", path, err)
	}

	nodeID := path + ":values"
	node := parser.Node{
		ID:       nodeID,
		Type:     parser.NodeHelmValues,
		Label:    "values." + filepath.Base(filepath.Dir(path)),
		FilePath: path,
		Properties: map[string]string{
			"path": path,
		},
	}

	rootID := parser.PageID(nodeID, "root")
	pages := []parser.PageNode{{ID: rootID, NodeID: nodeID, Content: string(content), Depth: 0}}
	pages = append(pages, buildValuePages(nodeID, rootID, values, 1, nil)...)

	return &parser.ParseResult{Nodes: []parser.Node{node}, Pages: pages}, nil
}

func buildValuePages(nodeID, parentID string, value any, depth int, path []string) []parser.PageNode {
	values, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	var pages []parser.PageNode
	for _, key := range sortedMapKeys(values) {
		pages = appendValuePage(pages, nodeID, parentID, depth, parser.AppendPath(path, key), key, values[key])
	}
	return pages
}

func appendValuePage(pages []parser.PageNode, nodeID, parentID string, depth int, path []string, key string, value any) []parser.PageNode {
	id := parser.PageID(nodeID, path...)
	pages = append(pages, parser.PageNode{
		ID:       id,
		NodeID:   nodeID,
		ParentID: parentID,
		Content:  renderValueContent(key, value),
		Depth:    depth,
	})

	switch typed := value.(type) {
	case map[string]any:
		for _, childKey := range sortedMapKeys(typed) {
			pages = appendValuePage(pages, nodeID, id, depth+1, parser.AppendPath(path, childKey), childKey, typed[childKey])
		}
	case []any:
		for i, item := range typed {
			itemKey := fmt.Sprintf("[%d]", i)
			pages = appendValuePage(pages, nodeID, id, depth+1, parser.AppendPath(path, fmt.Sprintf("%d", i)), itemKey, item)
		}
	}

	return pages
}

func parseTemplate(path string, content []byte) (*parser.ParseResult, error) {
	documents, err := decodeTemplateDocuments(stripTemplateDirectives(content))
	if err != nil || len(documents) == 0 {
		return &parser.ParseResult{Nodes: rawTemplateNode(path)}, nil
	}

	role := templateRole(path)
	result := &parser.ParseResult{}
	for i, document := range documents {
		result.Nodes = append(result.Nodes, buildTemplateNode(path, role, i, len(documents), document))
	}
	return result, nil
}

func decodeTemplateDocuments(content []byte) ([]map[string]any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var documents []map[string]any

	for {
		var document any
		if err := decoder.Decode(&document); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}

		docMap, ok := document.(map[string]any)
		if !ok || len(docMap) == 0 {
			continue
		}
		documents = append(documents, docMap)
	}

	return documents, nil
}

func buildTemplateNode(path, role string, index, total int, doc map[string]any) parser.Node {
	kind, _ := doc["kind"].(string)
	name := filepath.Base(path)
	if metadata, ok := doc["metadata"].(map[string]any); ok {
		if candidate, _ := metadata["name"].(string); candidate != "" {
			name = candidate
		}
	}

	label := name
	if kind != "" {
		label = kind + "." + name
	}

	nodeID := path + ":" + label
	if total > 1 {
		nodeID = fmt.Sprintf("%s:doc:%d:%s", path, index, label)
	}

	properties := map[string]string{
		"kind": kind,
		"name": name,
		"role": role,
	}
	if total > 1 {
		properties["doc_index"] = fmt.Sprintf("%d", index)
	}

	return parser.Node{
		ID:         nodeID,
		Type:       parser.NodeHelmTemplate,
		Label:      label,
		Properties: properties,
		FilePath:   path,
	}
}

func rawTemplateNode(path string) []parser.Node {
	return []parser.Node{{
		ID:       path + ":raw",
		Type:     parser.NodeHelmTemplate,
		Label:    filepath.Base(path),
		FilePath: path,
		Properties: map[string]string{
			"raw":  "true",
			"role": templateRole(path),
		},
	}}
}

func templateRole(path string) string {
	base := filepath.Base(path)
	switch {
	case base == "NOTES.txt":
		return "notes"
	case strings.HasPrefix(base, "_"):
		return "partial"
	default:
		return "manifest"
	}
}

func stripTemplateDirectives(content []byte) []byte {
	source := string(content)
	var result strings.Builder
	for len(source) > 0 {
		start := strings.Index(source, "{{")
		if start == -1 {
			result.WriteString(source)
			break
		}

		result.WriteString(source[:start])
		end := strings.Index(source[start:], "}}")
		if end == -1 {
			break
		}

		result.WriteString("placeholder")
		source = source[start+end+2:]
	}
	return []byte(result.String())
}

func sortedMapKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}


func renderValueContent(key string, value any) string {
	switch value.(type) {
	case map[string]any, []any:
		return key + ":"
	default:
		return fmt.Sprintf("%s: %v", key, value)
	}
}

// ResolveHelmEdges creates:
//   - INCLUDES edges: HelmChart → HelmValues/HelmTemplate (directory structure)
//   - DEPENDS_ON edges: HelmChart → HelmChart (Chart.yaml dependencies field)
//   - DEPENDS_ON edges: TFCodeResource(helm_release) → HelmChart (chart_ref property)
func ResolveHelmEdges(allNodes []parser.Node, pendingEdges []parser.Edge) []parser.Edge {
	chartByDir := make(map[string]parser.Node)
	chartByName := make(map[string][]parser.Node)
	for _, node := range allNodes {
		if node.Type != parser.NodeHelmChart {
			continue
		}
		chartByDir[filepath.Dir(node.FilePath)] = node
		name := node.Properties["name"]
		if name == "" {
			continue
		}
		chartByName[name] = append(chartByName[name], node)
	}

	edges := make([]parser.Edge, 0, len(pendingEdges))
	edges = append(edges, pendingEdges...)
	seen := make(map[string]bool)
	for _, edge := range edges {
		seen[edge.ID] = true
	}

	for _, node := range allNodes {
		switch node.Type {
		case parser.NodeHelmValues:
			if chart, ok := chartByDir[filepath.Dir(node.FilePath)]; ok {
				appendUniqueEdge(&edges, seen, parser.Edge{
					ID:       fmt.Sprintf("helm:includes:%s:%s", chart.ID, node.ID),
					SourceID: chart.ID,
					TargetID: node.ID,
					Type:     parser.EdgeIncludes,
				})
			}
		case parser.NodeHelmTemplate:
			if chart, ok := chartByDir[filepath.Dir(filepath.Dir(node.FilePath))]; ok {
				appendUniqueEdge(&edges, seen, parser.Edge{
					ID:       fmt.Sprintf("helm:includes:%s:%s", chart.ID, node.ID),
					SourceID: chart.ID,
					TargetID: node.ID,
					Type:     parser.EdgeIncludes,
				})
			}
		case parser.NodeHelmChart:
			for key, depName := range node.Properties {
				if !strings.HasPrefix(key, "dep_chart_") {
					continue
				}
				dep, ok := uniqueChartByName(chartByName, depName)
				if !ok || dep.ID == node.ID {
					continue
				}
				appendUniqueEdge(&edges, seen, parser.Edge{
					ID:       fmt.Sprintf("helm:dep:%s:%s", node.ID, dep.ID),
					SourceID: node.ID,
					TargetID: dep.ID,
					Type:     parser.EdgeDependsOn,
				})
			}
		case parser.NodeTFCodeResource:
			if node.Properties["resource_type"] != "helm_release" {
				continue
			}
			dep, ok := uniqueChartByName(chartByName, node.Properties["chart_ref"])
			if !ok {
				continue
			}
			appendUniqueEdge(&edges, seen, parser.Edge{
				ID:       fmt.Sprintf("helm:release:%s:%s", node.ID, dep.ID),
				SourceID: node.ID,
				TargetID: dep.ID,
				Type:     parser.EdgeDependsOn,
			})
		}
	}

	return edges
}

func uniqueChartByName(charts map[string][]parser.Node, name string) (parser.Node, bool) {
	matches := charts[name]
	if len(matches) != 1 {
		return parser.Node{}, false
	}
	return matches[0], true
}

func appendUniqueEdge(edges *[]parser.Edge, seen map[string]bool, edge parser.Edge) {
	if seen[edge.ID] {
		return
	}
	seen[edge.ID] = true
	*edges = append(*edges, edge)
}
