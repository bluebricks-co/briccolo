package terraform_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	tfparser "github.com/bluebricks-co/briccolo/pkg/parser/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTerraformParserBuildsRecursivePagesAndNestedDeps(t *testing.T) {
	content := []byte(`resource "aws_security_group" "other" {
  name = "other"
}

resource "aws_security_group" "main" {
  name = "main"

  ingress {
    description     = "inbound"
    security_groups = [aws_security_group.other.id]
  }
}
`)

	p := tfparser.New()
	result, err := p.Parse("main.tf", content)
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Contains(t, edgeTargets(result.Edges), "main.tf:aws_security_group.other")

	pages := pagesForNode(result.Pages, "main.tf:aws_security_group.main")
	require.NotEmpty(t, pages)
	assert.True(t, strings.HasPrefix(pages[0].Content, `resource "aws_security_group" "main" {`))
	assert.Contains(t, pageContentsAtDepth(pages, 2), "security_groups = [aws_security_group.other.id]")
}

func TestTerraformPagesAreDeterministic(t *testing.T) {
	content := []byte(`resource "aws_vpc" "main" {
  cidr_block = "10.0.0.0/16"
  tags = {
    Name = "main"
  }
}
`)

	p := tfparser.New()
	first, err := p.Parse("main.tf", content)
	require.NoError(t, err)
	second, err := p.Parse("main.tf", content)
	require.NoError(t, err)

	ids1 := pageIDs(pagesForNode(first.Pages, "main.tf:aws_vpc.main"))
	ids2 := pageIDs(pagesForNode(second.Pages, "main.tf:aws_vpc.main"))
	assert.Equal(t, ids1, ids2)
}

func edgeTargets(edges []parser.Edge) []string {
	targets := make([]string, 0, len(edges))
	for _, edge := range edges {
		if edge.Type == parser.EdgeDependsOn {
			targets = append(targets, edge.TargetID)
		}
	}
	return targets
}

func pagesForNode(pages []parser.PageNode, nodeID string) []parser.PageNode {
	var filtered []parser.PageNode
	for _, page := range pages {
		if page.NodeID == nodeID {
			filtered = append(filtered, page)
		}
	}
	return filtered
}

func pageContentsAtDepth(pages []parser.PageNode, depth int) []string {
	var contents []string
	for _, page := range pages {
		if page.Depth == depth {
			contents = append(contents, page.Content)
		}
	}
	return contents
}

func pageIDs(pages []parser.PageNode) []string {
	ids := make([]string, 0, len(pages))
	for _, page := range pages {
		ids = append(ids, page.ID)
	}
	sort.Strings(ids)
	return ids
}
