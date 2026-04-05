package terragrunt_test

import (
	"os"
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	tgparser "github.com/bluebricks-co/briccolo/pkg/parser/terragrunt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTerragruntParserExtensions(t *testing.T) {
	p := tgparser.New()
	assert.Contains(t, p.Extensions(), ".hcl")
}

func TestTerragruntParser(t *testing.T) {
	content, err := os.ReadFile("../../../testdata/terragrunt/terragrunt.hcl")
	require.NoError(t, err)

	p := tgparser.New()
	result, err := p.Parse("testdata/terragrunt/terragrunt.hcl", content)
	require.NoError(t, err)
	require.NotNil(t, result)

	var unitNodes, depNodes []string
	for _, n := range result.Nodes {
		switch n.Type {
		case parser.NodeTGUnit:
			unitNodes = append(unitNodes, n.Label)
		case parser.NodeTGDependency:
			depNodes = append(depNodes, n.Label)
		}
	}

	assert.Len(t, unitNodes, 1)
	assert.ElementsMatch(t, []string{"dep.vpc", "dep.database"}, depNodes)

	var depEdges int
	for _, e := range result.Edges {
		if e.Type == parser.EdgeDependsOn {
			depEdges++
		}
	}
	assert.Equal(t, 2, depEdges)

	assert.NotEmpty(t, result.Pages)
}

func TestTerragruntParserIgnoresLockFile(t *testing.T) {
	p := tgparser.New()
	result, err := p.Parse("some/.terraform.lock.hcl", []byte(`provider "registry.terraform.io/hashicorp/aws" {}`))
	require.NoError(t, err)
	assert.Nil(t, result)
}

func TestTerragruntParserConfigFile(t *testing.T) {
	p := tgparser.New()
	result, err := p.Parse("_envcommon/mysql.hcl", []byte(`locals { base_source_url = "foo" }`))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Nodes, 1)
	assert.Equal(t, parser.NodeTGConfig, result.Nodes[0].Type)
	assert.Equal(t, "config.mysql", result.Nodes[0].Label)
}
