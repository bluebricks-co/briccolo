package parser

import (
	"path/filepath"
	"strings"
)

// NodeType defines the type of a graph node.
type NodeType string

const (
	NodeTFCodeResource  NodeType = "TFCodeResource"
	NodeTFStateResource NodeType = "TFStateResource"
	NodeTFDataSource    NodeType = "TFDataSource"
	NodeTFLocal         NodeType = "TFLocal"
	NodeTFVariable      NodeType = "TFVariable"
	NodeTFOutput        NodeType = "TFOutput"
	NodeTFCodeModule    NodeType = "TFCodeModule"
	NodeTGUnit          NodeType = "TGUnit"
	NodeTGConfig        NodeType = "TGConfig"
	NodeTGDependency    NodeType = "TGDependency"
	NodeHelmChart       NodeType = "HelmChart"
	NodeHelmValues      NodeType = "HelmValues"
	NodeHelmTemplate    NodeType = "HelmTemplate"
)

// EdgeType defines the type of a directed relationship.
type EdgeType string

const (
	EdgeDependsOn  EdgeType = "DEPENDS_ON"
	EdgeRealizedAs EdgeType = "REALIZED_AS"
	EdgeIncludes   EdgeType = "INCLUDES"
)

// Node represents a graph node — a resource, module, variable, output, or state entry.
type Node struct {
	ID         string            `json:"id"`
	Type       NodeType          `json:"type"`       // TFCodeResource, TFStateResource, TFVariable, TFOutput, TFCodeModule
	Label      string            `json:"label"`      // human-readable, e.g. "aws_instance.web"
	Properties map[string]string `json:"properties"` // stored as JSON in DB
	FilePath   string            `json:"file_path"`
	StartLine  int               `json:"start_line"`
	EndLine    int               `json:"end_line"`
}

// Edge represents a directed relationship between two nodes.
type Edge struct {
	ID         string            `json:"id"`
	SourceID   string            `json:"source_id"`
	TargetID   string            `json:"target_id"`
	Type       EdgeType          `json:"type"`
	Properties map[string]string `json:"properties"`
	IsCycle    bool              `json:"is_cycle"`
}

// PageNode represents a node in the intra-file hierarchical tree (PageIndex).
type PageNode struct {
	ID        string `json:"id"`
	NodeID    string `json:"node_id"`   // FK to Node.ID (the owning graph node)
	ParentID  string `json:"parent_id"` // empty string = tree root
	Content   string `json:"content"`   // raw source block content
	Depth     int    `json:"depth"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// ParseResult contains the entities and relationships extracted from an IaC file.
type ParseResult struct {
	Nodes []Node
	Edges []Edge
	Pages []PageNode
}

// Parser parses IaC files into graph structures.
type Parser interface {
	Extensions() []string
	Parse(path string, content []byte) (*ParseResult, error)
}

// IsLocalModuleSource reports whether src is a filesystem-relative module path
// (not a registry reference, remote URL, or VCS URL).
func IsLocalModuleSource(src string) bool {
	s := strings.TrimSpace(src)
	if s == "" {
		return false
	}
	if strings.Contains(s, "::") {
		return false
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return false
	}
	if strings.HasPrefix(s, "tfr:") || strings.HasPrefix(s, "tf:") {
		return false
	}
	if strings.HasPrefix(s, "git@") {
		return false
	}
	return true
}

// FilePathUnderDir reports whether file is equal to or nested under dir.
func FilePathUnderDir(dir, file string) bool {
	d := filepath.Clean(dir)
	f := filepath.Clean(file)
	if f == d {
		return true
	}
	return strings.HasPrefix(f, d+string(filepath.Separator))
}

