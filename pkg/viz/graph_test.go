package viz_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/parser"
	"github.com/bluebricks-co/briccolo/pkg/viz"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGraphHandler(t *testing.T) {
	store, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer store.Close()

	require.NoError(t, store.WriteNodes([]parser.Node{
		{
			ID: "main.tf:aws_instance.web", Type: parser.NodeTFCodeResource,
			Label: "aws_instance.web", FilePath: "main.tf",
			StartLine: 10, EndLine: 20,
			Properties: map[string]string{"resource_type": "aws_instance"},
		},
	}))
	require.NoError(t, store.WriteEdges([]parser.Edge{
		{ID: "e1", SourceID: "main.tf:aws_instance.web", TargetID: "other", Type: parser.EdgeDependsOn},
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/graph", nil)
	w := httptest.NewRecorder()
	viz.GraphHandler(store)(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

	var data viz.GraphData
	require.NoError(t, json.NewDecoder(w.Body).Decode(&data))
	assert.Len(t, data.Nodes, 1)
	assert.Equal(t, parser.NodeTFCodeResource, data.Nodes[0].Type)
	assert.Equal(t, "aws_instance.web", data.Nodes[0].Label)
	assert.Len(t, data.Edges, 1)
	assert.Equal(t, parser.EdgeDependsOn, data.Edges[0].Type)
}
