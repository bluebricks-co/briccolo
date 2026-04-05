package helm_test

import (
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	helmparser "github.com/bluebricks-co/briccolo/pkg/parser/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHelmParserExtensions(t *testing.T) {
	p := helmparser.New()
	exts := p.Extensions()
	assert.Contains(t, exts, ".yaml")
}

func TestHelmChartParser(t *testing.T) {
	p := helmparser.New()
	content := []byte(`apiVersion: v2
name: my-app
description: A sample Helm chart
type: application
version: 0.1.0
appVersion: "1.0.0"
`)
	result, err := p.Parse("testdata/helm/Chart.yaml", content)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Nodes, 1)
	assert.Equal(t, parser.NodeHelmChart, result.Nodes[0].Type)
	assert.Equal(t, "chart.my-app", result.Nodes[0].Label)
	assert.Equal(t, "0.1.0", result.Nodes[0].Properties["version"])
	assert.NotEmpty(t, result.Pages)
}

func TestHelmTemplateParser(t *testing.T) {
	p := helmparser.New()
	content := []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
`)
	result, err := p.Parse("testdata/helm/templates/deployment.yaml", content)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Nodes, 1)
	assert.Equal(t, parser.NodeHelmTemplate, result.Nodes[0].Type)
	assert.Equal(t, "Deployment.my-app", result.Nodes[0].Label)
}

func TestHelmValuesParser(t *testing.T) {
	p := helmparser.New()
	content := []byte(`replicaCount: 2
image:
  repository: nginx
  tag: "1.25"
`)
	result, err := p.Parse("testdata/helm/values.yaml", content)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Nodes, 1)
	assert.Equal(t, parser.NodeHelmValues, result.Nodes[0].Type)
	assert.NotEmpty(t, result.Pages)
}

func TestHelmParserIgnoresOtherYaml(t *testing.T) {
	p := helmparser.New()
	result, err := p.Parse("some/random/file.yaml", []byte(`key: value`))
	require.NoError(t, err)
	assert.Nil(t, result)
}
