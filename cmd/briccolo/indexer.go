package main

import (
	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/indexer"
	"github.com/bluebricks-co/briccolo/pkg/parser"
	helmparser "github.com/bluebricks-co/briccolo/pkg/parser/helm"
	tfparser "github.com/bluebricks-co/briccolo/pkg/parser/terraform"
	tgparser "github.com/bluebricks-co/briccolo/pkg/parser/terragrunt"
)

func newIndexer(store *sqlite.Store) *indexer.Indexer {
	parsers := []parser.Parser{
		tfparser.New(),
		tgparser.New(),
		helmparser.New(),
		tfparser.NewStateParser(),
	}
	return indexer.New(store, parsers,
		indexer.WithEdgeResolvers(
			tfparser.ResolveEdges,
			tfparser.ResolveModuleIncludes,
			helmparser.ResolveHelmEdges,
			tgparser.ResolveTerragruntEdges,
		),
	)
}
