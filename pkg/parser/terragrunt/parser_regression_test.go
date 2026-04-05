package terragrunt_test

import (
	"path/filepath"
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	tgparser "github.com/bluebricks-co/briccolo/pkg/parser/terragrunt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTerragruntParserHandlesBooleanExposeAndResolvesDependencyTargets(t *testing.T) {
	root := t.TempDir()
	appPath := filepath.Join(root, "env", "app", "terragrunt.hcl")
	vpcPath := filepath.Join(root, "env", "vpc", "terragrunt.hcl")
	rootConfigPath := filepath.Join(root, "root.hcl")

	appContent := []byte(`include "root" {
  path   = find_in_parent_folders("root.hcl")
  expose = true
}

dependency "vpc" {
  config_path = "../vpc"
}
`)
	vpcContent := []byte(`terraform {
  source = "../modules/vpc"
}
`)

	p := tgparser.New()
	appResult, err := p.Parse(appPath, appContent)
	require.NoError(t, err)
	require.NotNil(t, appResult)
	require.Equal(t, "true", appResult.Nodes[0].Properties["include_root_expose"])

	vpcResult, err := p.Parse(vpcPath, vpcContent)
	require.NoError(t, err)
	require.NotNil(t, vpcResult)

	rootResult, err := p.Parse(rootConfigPath, []byte(`locals {}`))
	require.NoError(t, err)
	require.NotNil(t, rootResult)

	nodes := append([]parser.Node{}, appResult.Nodes...)
	nodes = append(nodes, vpcResult.Nodes...)
	nodes = append(nodes, rootResult.Nodes...)

	edges := append([]parser.Edge{}, appResult.Edges...)
	edges = append(edges, vpcResult.Edges...)
	edges = append(edges, rootResult.Edges...)
	resolved := tgparser.ResolveTerragruntEdges(nodes, edges)

	assert.True(t, hasEdge(resolved, appPath+":unit", rootConfigPath+":config.root", parser.EdgeIncludes))
	assert.True(t, hasEdge(resolved, appPath+":dep.vpc", vpcPath+":unit", parser.EdgeDependsOn))
}

func hasEdge(edges []parser.Edge, sourceID, targetID string, edgeType parser.EdgeType) bool {
	for _, edge := range edges {
		if edge.SourceID == sourceID && edge.TargetID == targetID && edge.Type == edgeType {
			return true
		}
	}
	return false
}
