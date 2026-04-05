package terraform_test

import (
	"os"
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	tfparser "github.com/bluebricks-co/briccolo/pkg/parser/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTerraformParserExtensions(t *testing.T) {
	p := tfparser.New()
	assert.Contains(t, p.Extensions(), ".tf")
}

func TestTerraformParserMain(t *testing.T) {
	content, err := os.ReadFile("../../../testdata/terraform/main.tf")
	require.NoError(t, err)

	p := tfparser.New()
	result, err := p.Parse("testdata/terraform/main.tf", content)
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.NotEmpty(t, result.Pages, "expected page nodes for resource blocks")

	var resources, modules []string
	for _, n := range result.Nodes {
		switch n.Type {
		case parser.NodeTFCodeResource:
			resources = append(resources, n.Label)
		case parser.NodeTFCodeModule:
			modules = append(modules, n.Label)
		}
	}
	assert.ElementsMatch(t, []string{"aws_vpc.main", "aws_subnet.public", "aws_instance.web"}, resources)
	assert.ElementsMatch(t, []string{"module.security"}, modules)

	var depEdges int
	for _, e := range result.Edges {
		if e.Type == parser.EdgeDependsOn {
			depEdges++
		}
	}
	assert.Greater(t, depEdges, 0)
}

func TestTerraformParserVariables(t *testing.T) {
	content, err := os.ReadFile("../../../testdata/terraform/variables.tf")
	require.NoError(t, err)

	p := tfparser.New()
	result, err := p.Parse("testdata/terraform/variables.tf", content)
	require.NoError(t, err)
	require.NotNil(t, result)

	var varNames, outputNames []string
	for _, n := range result.Nodes {
		switch n.Type {
		case parser.NodeTFVariable:
			varNames = append(varNames, n.Label)
		case parser.NodeTFOutput:
			outputNames = append(outputNames, n.Label)
		}
	}
	assert.ElementsMatch(t, []string{"var.region", "var.instance_type"}, varNames)
	assert.ElementsMatch(t, []string{"output.vpc_id"}, outputNames)
}

func TestTerraformStateParser(t *testing.T) {
	content, err := os.ReadFile("../../../testdata/terraform/terraform.tfstate")
	require.NoError(t, err)

	p := tfparser.NewStateParser()
	result, err := p.Parse("testdata/terraform/terraform.tfstate", content)
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Empty(t, result.Edges)

	var labels []string
	for _, n := range result.Nodes {
		assert.Equal(t, parser.NodeTFStateResource, n.Type)
		labels = append(labels, n.Label)
		assert.NotEmpty(t, n.Properties["resource_id"])
	}
	assert.ElementsMatch(t, []string{"aws_vpc.main", "aws_instance.web"}, labels)
}
