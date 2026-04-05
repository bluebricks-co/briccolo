package sqlite_test

import (
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreWriteAndQueryNodes(t *testing.T) {
	store, err := sqlite.Open(t.TempDir() + "/test.db")
	require.NoError(t, err)
	defer store.Close()

	nodes := []parser.Node{
		{
			ID: "main.tf:aws_vpc.main", Type: parser.NodeTFCodeResource,
			Label: "aws_vpc.main", FilePath: "main.tf", StartLine: 10, EndLine: 15,
			Properties: map[string]string{"resource_type": "aws_vpc", "resource_name": "main"},
		},
		{
			ID: "main.tf:aws_instance.web", Type: parser.NodeTFCodeResource,
			Label: "aws_instance.web", FilePath: "main.tf", StartLine: 20, EndLine: 30,
			Properties: map[string]string{"resource_type": "aws_instance", "resource_name": "web"},
		},
	}
	require.NoError(t, store.WriteNodes(nodes))

	edges := []parser.Edge{
		{
			ID: "e1", SourceID: "main.tf:aws_instance.web",
			TargetID: "main.tf:aws_vpc.main", Type: parser.EdgeDependsOn,
		},
	}
	require.NoError(t, store.WriteEdges(edges))

	// find_resources by type
	found, err := store.FindResources("aws_instance", "")
	require.NoError(t, err)
	assert.Len(t, found, 1)
	assert.Equal(t, "aws_instance.web", found[0].Label)

	// get_dependencies
	deps, err := store.GetDependencies("main.tf:aws_instance.web")
	require.NoError(t, err)
	assert.Len(t, deps, 1)
	assert.Equal(t, "aws_vpc.main", deps[0].Label)

	// get_blast_radius (reverse)
	blast, err := store.GetBlastRadius("main.tf:aws_vpc.main")
	require.NoError(t, err)
	assert.Len(t, blast, 1)
	assert.Equal(t, "aws_instance.web", blast[0].Label)
}

func TestStoreIncrementalIndex(t *testing.T) {
	store, err := sqlite.Open(t.TempDir() + "/test.db")
	require.NoError(t, err)
	defer store.Close()

	require.NoError(t, store.UpsertFile("main.tf", "hash1", "terraform"))
	record, err := store.GetFile("main.tf")
	require.NoError(t, err)
	require.NotNil(t, record)
	assert.Equal(t, "hash1", record.Hash)

	require.NoError(t, store.WriteNodes([]parser.Node{
		{ID: "main.tf:aws_vpc.main", Type: parser.NodeTFCodeResource, Label: "aws_vpc.main", FilePath: "main.tf"},
	}))

	require.NoError(t, store.DeleteFile("main.tf"))
	found, err := store.FindResources("", "")
	require.NoError(t, err)
	assert.Len(t, found, 0)
}

func TestStoreAllEdges(t *testing.T) {
	store, err := sqlite.Open(t.TempDir() + "/test.db")
	require.NoError(t, err)
	defer store.Close()

	require.NoError(t, store.WriteNodes([]parser.Node{
		{ID: "a", Type: parser.NodeTFCodeResource, Label: "a", FilePath: "main.tf"},
		{ID: "b", Type: parser.NodeTFCodeResource, Label: "b", FilePath: "main.tf"},
	}))
	require.NoError(t, store.WriteEdges([]parser.Edge{
		{ID: "e1", SourceID: "a", TargetID: "b", Type: parser.EdgeDependsOn},
	}))

	edges, err := store.AllEdges()
	require.NoError(t, err)
	require.Len(t, edges, 1)
	assert.Equal(t, "a", edges[0].SourceID)
	assert.Equal(t, "b", edges[0].TargetID)
	assert.Equal(t, parser.EdgeDependsOn, edges[0].Type)
	assert.Equal(t, "e1", edges[0].ID)
}

func TestStorePageQueries(t *testing.T) {
	store, err := sqlite.Open(t.TempDir() + "/test.db")
	require.NoError(t, err)
	defer store.Close()

	require.NoError(t, store.WriteNodes([]parser.Node{
		{ID: "main.tf:aws_vpc.main", Type: parser.NodeTFCodeResource, Label: "aws_vpc.main", FilePath: "main.tf"},
	}))

	pages := []parser.PageNode{
		{ID: "page:root", NodeID: "main.tf:aws_vpc.main", ParentID: "", Content: "resource aws_vpc main { ... }", Depth: 0},
		{ID: "page:attr:cidr", NodeID: "main.tf:aws_vpc.main", ParentID: "page:root", Content: "cidr_block = 10.0.0.0/16", Depth: 1},
		{ID: "page:attr:tags", NodeID: "main.tf:aws_vpc.main", ParentID: "page:root", Content: "tags { ... }", Depth: 1},
	}
	require.NoError(t, store.WritePages(pages))

	root, err := store.GetPage("page:root")
	require.NoError(t, err)
	require.NotNil(t, root)
	assert.Equal(t, "resource aws_vpc main { ... }", root.Content)

	children, err := store.GetPageChildren("page:root")
	require.NoError(t, err)
	assert.Len(t, children, 2)

	rootPages, err := store.GetRootPages("main.tf:aws_vpc.main")
	require.NoError(t, err)
	assert.Len(t, rootPages, 1)
	assert.Equal(t, "page:root", rootPages[0].ID)
}
