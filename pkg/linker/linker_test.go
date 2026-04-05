package linker_test

import (
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/linker"
	"github.com/bluebricks-co/briccolo/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLinkerRealizedAs(t *testing.T) {
	codeNodes := []parser.Node{
		{
			ID: "main.tf:aws_vpc.main", Type: parser.NodeTFCodeResource, Label: "aws_vpc.main",
			Properties: map[string]string{"resource_type": "aws_vpc", "resource_name": "main"},
		},
		{
			ID: "main.tf:aws_instance.web", Type: parser.NodeTFCodeResource, Label: "aws_instance.web",
			Properties: map[string]string{"resource_type": "aws_instance", "resource_name": "web"},
		},
	}
	stateNodes := []parser.Node{
		{
			ID: "terraform.tfstate:aws_vpc.main", Type: parser.NodeTFStateResource, Label: "aws_vpc.main",
			Properties: map[string]string{"resource_type": "aws_vpc", "resource_name": "main"},
		},
		{
			ID: "terraform.tfstate:aws_instance.web", Type: parser.NodeTFStateResource, Label: "aws_instance.web",
			Properties: map[string]string{"resource_type": "aws_instance", "resource_name": "web"},
		},
		{
			ID: "terraform.tfstate:aws_s3_bucket.orphan", Type: parser.NodeTFStateResource, Label: "aws_s3_bucket.orphan",
			Properties: map[string]string{"resource_type": "aws_s3_bucket", "resource_name": "orphan"},
		},
	}

	edges := linker.Link(codeNodes, stateNodes)
	require.Len(t, edges, 2)

	var sourceIDs, targetIDs []string
	for _, e := range edges {
		assert.Equal(t, parser.EdgeRealizedAs, e.Type)
		sourceIDs = append(sourceIDs, e.SourceID)
		targetIDs = append(targetIDs, e.TargetID)
	}
	assert.ElementsMatch(t, []string{"main.tf:aws_vpc.main", "main.tf:aws_instance.web"}, sourceIDs)
	assert.ElementsMatch(t, []string{"terraform.tfstate:aws_vpc.main", "terraform.tfstate:aws_instance.web"}, targetIDs)
}
