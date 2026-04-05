package sqlite_test

import (
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupQueryStore(t *testing.T) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(t.TempDir() + "/test.db")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	require.NoError(t, store.WriteNodes([]parser.Node{
		{
			ID: "main.tf:aws_vpc.main", Type: parser.NodeTFCodeResource, Label: "aws_vpc.main",
			FilePath: "main.tf", StartLine: 10, EndLine: 15,
			Properties: map[string]string{"resource_type": "aws_vpc", "resource_name": "main"},
		},
		{
			ID: "main.tf:aws_instance.web", Type: parser.NodeTFCodeResource, Label: "aws_instance.web",
			FilePath: "main.tf", StartLine: 20, EndLine: 30,
			Properties: map[string]string{"resource_type": "aws_instance", "resource_name": "web"},
		},
	}))
	require.NoError(t, store.WriteEdges([]parser.Edge{
		{ID: "e1", SourceID: "main.tf:aws_instance.web", TargetID: "main.tf:aws_vpc.main", Type: parser.EdgeDependsOn},
	}))
	return store
}

func TestFindResourcesByType(t *testing.T) {
	store := setupQueryStore(t)
	nodes, err := store.FindResources("aws_instance", "")
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	assert.Equal(t, "aws_instance.web", nodes[0].Label)
}

func TestGetBlastRadius(t *testing.T) {
	store := setupQueryStore(t)
	nodes, err := store.GetBlastRadius("main.tf:aws_vpc.main")
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	assert.Equal(t, "aws_instance.web", nodes[0].Label)
}

func TestGetCodeLocation(t *testing.T) {
	store := setupQueryStore(t)
	node, err := store.GetCodeLocation("main.tf:aws_vpc.main")
	require.NoError(t, err)
	require.NotNil(t, node)
	assert.Equal(t, "main.tf", node.FilePath)
	assert.Equal(t, 10, node.StartLine)
}

func TestFindResourcesSupportsSubstringNameMatching(t *testing.T) {
	store, err := sqlite.Open(t.TempDir() + "/test.db")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	require.NoError(t, store.WriteNodes([]parser.Node{
		{
			ID:         "main.tf:aws_instance.web",
			Type:       parser.NodeTFCodeResource,
			Label:      "aws_instance.web",
			FilePath:   "main.tf",
			Properties: map[string]string{"resource_type": "aws_instance", "resource_name": "web"},
		},
	}))

	byLabel, err := store.FindResources("", "instance")
	require.NoError(t, err)
	require.Len(t, byLabel, 1)

	byName, err := store.FindResources("", "web")
	require.NoError(t, err)
	require.Len(t, byName, 1)
	assert.Equal(t, "aws_instance.web", byName[0].Label)
}
