package terraform

import (
	"fmt"
	"sort"
	"strings"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// BuildResourcePages builds a deterministic PageNode tree for an HCL block.
func BuildResourcePages(nodeID string, block *hclsyntax.Block, fileContent []byte) []parser.PageNode {
	rootID := parser.PageID(nodeID, "root")
	root := parser.PageNode{
		ID:        rootID,
		NodeID:    nodeID,
		Content:   extractRange(fileContent, block.Range().Start.Byte, block.Range().End.Byte),
		Depth:     0,
		StartLine: block.Range().Start.Line,
		EndLine:   block.Range().End.Line,
	}

	builder := pageBuilder{
		nodeID:      nodeID,
		fileContent: fileContent,
		pages:       []parser.PageNode{root},
	}
	builder.walkBody(rootID, 1, []string{"root"}, block.Body)
	return builder.pages
}

type pageBuilder struct {
	nodeID      string
	fileContent []byte
	pages       []parser.PageNode
}

func (b *pageBuilder) walkBody(parentID string, depth int, path []string, body *hclsyntax.Body) {
	for _, name := range sortedAttributeNames(body.Attributes) {
		attr := body.Attributes[name]
		childPath := parser.AppendPath(path, "attr", name)
		b.pages = append(b.pages, parser.PageNode{
			ID:        parser.PageID(b.nodeID, childPath...),
			NodeID:    b.nodeID,
			ParentID:  parentID,
			Content:   extractRange(b.fileContent, attr.Range().Start.Byte, attr.Range().End.Byte),
			Depth:     depth,
			StartLine: attr.Range().Start.Line,
			EndLine:   attr.Range().End.Line,
		})
	}

	counts := make(map[string]int)
	for _, child := range body.Blocks {
		key := blockKey(child)
		index := counts[key]
		counts[key]++

		childPath := parser.AppendPath(path, "block", key, fmt.Sprintf("%d", index))
		childID := parser.PageID(b.nodeID, childPath...)
		b.pages = append(b.pages, parser.PageNode{
			ID:        childID,
			NodeID:    b.nodeID,
			ParentID:  parentID,
			Content:   extractRange(b.fileContent, child.Range().Start.Byte, child.Range().End.Byte),
			Depth:     depth,
			StartLine: child.Range().Start.Line,
			EndLine:   child.Range().End.Line,
		})
		b.walkBody(childID, depth+1, childPath, child.Body)
	}
}

func sortedAttributeNames(attrs map[string]*hclsyntax.Attribute) []string {
	names := make([]string, 0, len(attrs))
	for name := range attrs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func blockKey(block *hclsyntax.Block) string {
	if len(block.Labels) == 0 {
		return parser.SanitizePagePart(block.Type)
	}

	parts := make([]string, 0, len(block.Labels)+1)
	parts = append(parts, block.Type)
	parts = append(parts, block.Labels...)
	return parser.SanitizePagePart(strings.Join(parts, "."))
}

func extractRange(content []byte, start, end int) string {
	if start < 0 || end > len(content) || start >= end {
		return ""
	}
	return string(content[start:end])
}
