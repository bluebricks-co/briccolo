package indexer_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/indexer"
	"github.com/bluebricks-co/briccolo/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type parserA struct{}

type parserB struct{}

func (parserA) Extensions() []string { return []string{".cfg"} }
func (parserB) Extensions() []string { return []string{".cfg"} }

func (parserA) Parse(path string, content []byte) (*parser.ParseResult, error) {
	return &parser.ParseResult{Nodes: []parser.Node{{
		ID:       path + ":alpha",
		Type:     parser.NodeTGConfig,
		Label:    "alpha",
		FilePath: path,
	}}}, nil
}

func (parserB) Parse(path string, content []byte) (*parser.ParseResult, error) {
	return &parser.ParseResult{Nodes: []parser.Node{{
		ID:       path + ":beta",
		Type:     parser.NodeTGConfig,
		Label:    "beta",
		FilePath: path,
	}}}, nil
}

func TestIndexerRemovesDeletedFiles(t *testing.T) {
	repo := t.TempDir()
	store, err := sqlite.Open(filepath.Join(t.TempDir(), "graph.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	path := filepath.Join(repo, "main.cfg")
	require.NoError(t, os.WriteFile(path, []byte("v1"), 0o644))

	idx := indexer.New(store, []parser.Parser{parserA{}})
	require.NoError(t, idx.Index(repo))

	nodes, err := store.FindResources("", "alpha")
	require.NoError(t, err)
	require.Len(t, nodes, 1)

	require.NoError(t, os.Remove(path))
	require.NoError(t, idx.Index(repo))

	nodes, err = store.FindResources("", "")
	require.NoError(t, err)
	assert.Empty(t, nodes)
}

func TestIndexerRewritesWhenParserChanges(t *testing.T) {
	repo := t.TempDir()
	store, err := sqlite.Open(filepath.Join(t.TempDir(), "graph.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	path := filepath.Join(repo, "main.cfg")
	require.NoError(t, os.WriteFile(path, []byte("stable"), 0o644))

	require.NoError(t, indexer.New(store, []parser.Parser{parserA{}}).Index(repo))
	require.NoError(t, indexer.New(store, []parser.Parser{parserB{}}).Index(repo))

	alpha, err := store.FindResources("", "alpha")
	require.NoError(t, err)
	assert.Empty(t, alpha)

	beta, err := store.FindResources("", "beta")
	require.NoError(t, err)
	require.Len(t, beta, 1)
	assert.Equal(t, "beta", beta[0].Label)
}
