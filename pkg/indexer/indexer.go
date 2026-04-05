package indexer

import (
	"crypto/sha256"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/linker"
	"github.com/bluebricks-co/briccolo/pkg/parser"
)

// EdgeResolver resolves cross-file or cross-provider edges after parsing.
type EdgeResolver func(nodes []parser.Node, pendingEdges []parser.Edge) []parser.Edge

// Indexer orchestrates parsing and indexing IaC files into the graph store.
type Indexer struct {
	store         *sqlite.Store
	parsers       []parser.Parser
	edgeResolvers []EdgeResolver
	ignoreDirs    []string
}

// Option configures the Indexer.
type Option func(*Indexer)

// WithEdgeResolvers adds edge resolvers to the indexer.
func WithEdgeResolvers(resolvers ...EdgeResolver) Option {
	return func(idx *Indexer) {
		idx.edgeResolvers = append(idx.edgeResolvers, resolvers...)
	}
}

// New creates a new Indexer with the given store, parsers, and options.
func New(store *sqlite.Store, parsers []parser.Parser, opts ...Option) *Indexer {
	idx := &Indexer{
		store:      store,
		parsers:    parsers,
		ignoreDirs: []string{".terraform", ".git", "node_modules", ".boilerplate"},
	}
	for _, opt := range opts {
		opt(idx)
	}
	return idx
}

type indexedFile struct {
	nodes []parser.Node
	edges []parser.Edge
}

// Index walks the repoPath and updates the knowledge graph.
func (idx *Indexer) Index(repoPath string) error {
	parserByExt := idx.parserLookup()

	files, visited, err := idx.collectFiles(repoPath, parserByExt)
	if err != nil {
		return err
	}
	if err := idx.reconcileDeletedFiles(visited); err != nil {
		return err
	}

	allNodes, pendingEdges := flattenParseResults(files)
	resolvedEdges := idx.resolveEdges(allNodes, pendingEdges)
	resolvedEdges = append(resolvedEdges, idx.realizedEdges(allNodes)...)

	if err := idx.store.ReplaceEdges(resolvedEdges); err != nil {
		return fmt.Errorf("replace edges: %w", err)
	}
	slog.Info("edges written", "count", len(resolvedEdges))

	return nil
}

func (idx *Indexer) parserLookup() map[string]parser.Parser {
	parserByExt := make(map[string]parser.Parser)
	for _, p := range idx.parsers {
		for _, ext := range p.Extensions() {
			parserByExt[ext] = p
		}
	}
	return parserByExt
}

func (idx *Indexer) collectFiles(repoPath string, parserByExt map[string]parser.Parser) ([]indexedFile, map[string]struct{}, error) {
	var files []indexedFile
	visited := make(map[string]struct{})

	err := filepath.WalkDir(repoPath, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if idx.shouldSkipDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}

		p, ok := parserByExt[filepath.Ext(path)]
		if !ok {
			return nil
		}

		visited[path] = struct{}{}

		file, ok, err := idx.collectFile(path, p)
		if err != nil {
			return err
		}
		if ok {
			files = append(files, file)
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("walk directory %s: %w", repoPath, err)
	}

	return files, visited, nil
}

func (idx *Indexer) shouldSkipDir(_, name string) bool {
	return slices.Contains(idx.ignoreDirs, name)
}

func (idx *Indexer) collectFile(path string, p parser.Parser) (indexedFile, bool, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		slog.Warn("failed to read file", "path", path, "err", err)
		return indexedFile{}, false, nil
	}

	parserName := fmt.Sprintf("%T", p)
	hash := fmt.Sprintf("%x", sha256.Sum256(content))

	record, err := idx.store.GetFile(path)
	if err != nil {
		return indexedFile{}, false, fmt.Errorf("get file %s: %w", path, err)
	}

	result, err := p.Parse(path, content)
	if err != nil {
		slog.Warn("parse error", "path", path, "err", err)
		return indexedFile{}, false, nil
	}
	if result == nil {
		if record != nil {
			if err := idx.store.DeleteFile(path); err != nil {
				return indexedFile{}, false, fmt.Errorf("delete stale data for %s: %w", path, err)
			}
		}
		return indexedFile{}, false, nil
	}

	changed := record == nil || record.Hash != hash || record.Parser != parserName
	if changed {
		if record != nil {
			if err := idx.store.DeleteFile(path); err != nil {
				return indexedFile{}, false, fmt.Errorf("delete stale data for %s: %w", path, err)
			}
		}
		if err := idx.persistParsedFile(path, hash, parserName, result); err != nil {
			return indexedFile{}, false, err
		}
	} else {
		slog.Debug("file unchanged", "path", path)
	}

	slog.Debug("indexed", "path", path, "nodes", len(result.Nodes), "edges", len(result.Edges))
	return indexedFile{
		nodes: result.Nodes,
		edges: result.Edges,
	}, true, nil
}

func (idx *Indexer) persistParsedFile(path, hash, parserName string, result *parser.ParseResult) error {
	if err := idx.store.UpsertFile(path, hash, parserName); err != nil {
		return fmt.Errorf("upsert file %s: %w", path, err)
	}
	if err := idx.store.WriteNodes(result.Nodes); err != nil {
		return fmt.Errorf("write nodes for %s: %w", path, err)
	}
	if err := idx.store.WritePages(result.Pages); err != nil {
		return fmt.Errorf("write pages for %s: %w", path, err)
	}
	return nil
}

func (idx *Indexer) reconcileDeletedFiles(visited map[string]struct{}) error {
	records, err := idx.store.ListFiles()
	if err != nil {
		return fmt.Errorf("list indexed files: %w", err)
	}

	for _, record := range records {
		if _, ok := visited[record.Path]; ok {
			continue
		}
		if err := idx.store.DeleteFile(record.Path); err != nil {
			return fmt.Errorf("delete missing file %s: %w", record.Path, err)
		}
	}

	return nil
}

func flattenParseResults(files []indexedFile) ([]parser.Node, []parser.Edge) {
	var (
		nodes []parser.Node
		edges []parser.Edge
	)
	for _, file := range files {
		nodes = append(nodes, file.nodes...)
		edges = append(edges, file.edges...)
	}
	return nodes, edges
}

func (idx *Indexer) resolveEdges(nodes []parser.Node, pendingEdges []parser.Edge) []parser.Edge {
	resolvedEdges := pendingEdges
	for _, resolve := range idx.edgeResolvers {
		resolvedEdges = resolve(nodes, resolvedEdges)
	}
	return resolvedEdges
}

func (idx *Indexer) realizedEdges(nodes []parser.Node) []parser.Edge {
	var codeNodes, stateNodes []parser.Node
	for _, n := range nodes {
		switch n.Type {
		case parser.NodeTFCodeResource:
			codeNodes = append(codeNodes, n)
		case parser.NodeTFStateResource:
			stateNodes = append(stateNodes, n)
		}
	}
	if len(stateNodes) == 0 {
		return nil
	}
	return linker.Link(codeNodes, stateNodes)
}

