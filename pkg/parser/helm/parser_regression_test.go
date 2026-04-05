package helm_test

import (
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	helmparser "github.com/bluebricks-co/briccolo/pkg/parser/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHelmTemplateParserHandlesMultipleDocuments(t *testing.T) {
	p := helmparser.New()
	content := []byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: app-config
---
apiVersion: v1
kind: Service
metadata:
  name: app-service
`)

	result, err := p.Parse("chart/templates/resources.yaml", content)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Nodes, 2)
	assert.Equal(t, "ConfigMap.app-config", result.Nodes[0].Label)
	assert.Equal(t, "Service.app-service", result.Nodes[1].Label)
}

func TestHelmValuesParserBuildsListPages(t *testing.T) {
	p := helmparser.New()
	content := []byte(`hosts:
  - api.example.com
  - admin.example.com
`)

	result, err := p.Parse("chart/values.yaml", content)
	require.NoError(t, err)
	require.NotNil(t, result)

	var contents []string
	for _, page := range result.Pages {
		contents = append(contents, page.Content)
	}
	assert.Contains(t, contents, "hosts:")
	assert.Contains(t, contents, "[0]: api.example.com")
	assert.Contains(t, contents, "[1]: admin.example.com")
}

func TestHelmNotesFallbackKeepsNotesRole(t *testing.T) {
	p := helmparser.New()
	result, err := p.Parse("chart/templates/NOTES.txt", []byte("Run helm test after deploy"))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Nodes, 1)
	assert.Equal(t, parser.NodeHelmTemplate, result.Nodes[0].Type)
	assert.Equal(t, "notes", result.Nodes[0].Properties["role"])
	assert.Equal(t, "true", result.Nodes[0].Properties["raw"])
}
