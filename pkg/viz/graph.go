package viz

import (
	"encoding/json"
	"net/http"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/parser"
)

// GraphEdge is the JSON representation of a graph edge for the UI.
// Source and Target use the field names force-graph expects.
type GraphEdge struct {
	Source string          `json:"source"`
	Target string          `json:"target"`
	Type   parser.EdgeType `json:"type"`
}

// GraphData is the full graph payload returned by /api/graph.
type GraphData struct {
	Nodes []parser.Node `json:"nodes"`
	Edges []GraphEdge   `json:"edges"`
}

// GraphHandler returns an http.HandlerFunc that serves the full graph as JSON.
func GraphHandler(store *sqlite.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodes, err := store.FindResources("", "")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		edges, err := store.AllEdges()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		gEdges := make([]GraphEdge, len(edges))
		for i, e := range edges {
			gEdges[i] = GraphEdge{
				Source: e.SourceID,
				Target: e.TargetID,
				Type:   e.Type,
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(GraphData{Nodes: nodes, Edges: gEdges})
	}
}
