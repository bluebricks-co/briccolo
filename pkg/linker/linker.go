package linker

import (
	"fmt"

	"github.com/bluebricks-co/briccolo/pkg/parser"
)

// Link matches TFCodeResource nodes to TFStateResource nodes on Label (type.name)
// and returns REALIZED_AS edges. Unmatched state resources are silently skipped.
func Link(codeNodes, stateNodes []parser.Node) []parser.Edge {
	codeByLabel := make(map[string]parser.Node, len(codeNodes))
	for _, n := range codeNodes {
		if n.Type == parser.NodeTFCodeResource {
			codeByLabel[n.Label] = n
		}
	}

	var edges []parser.Edge
	for i, state := range stateNodes {
		if state.Type != parser.NodeTFStateResource {
			continue
		}
		code, ok := codeByLabel[state.Label]
		if !ok {
			continue
		}
		edges = append(edges, parser.Edge{
			ID:       fmt.Sprintf("realized:%s:%d", state.ID, i),
			SourceID: code.ID,
			TargetID: state.ID,
			Type:     parser.EdgeRealizedAs,
		})
	}
	return edges
}
