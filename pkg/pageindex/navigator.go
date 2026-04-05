// Package pageindex provides helpers for navigating the PageIndex tree stored in SQLite.
package pageindex

import (
	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/parser"
)

// PageTree holds a page and its direct children.
type PageTree struct {
	Page     parser.PageNode   `json:"page"`
	Children []parser.PageNode `json:"children"`
}

// Navigate returns a page and its direct children by page ID.
func Navigate(store *sqlite.Store, pageID string) (*PageTree, error) {
	page, err := store.GetPage(pageID)
	if err != nil {
		return nil, err
	}
	if page == nil {
		return nil, nil
	}
	children, err := store.GetPageChildren(pageID)
	if err != nil {
		return nil, err
	}
	if children == nil {
		children = []parser.PageNode{}
	}
	return &PageTree{Page: *page, Children: children}, nil
}

// ResourceDetail returns root page trees for a graph node.
func ResourceDetail(store *sqlite.Store, nodeID string) ([]PageTree, error) {
	roots, err := store.GetRootPages(nodeID)
	if err != nil {
		return nil, err
	}
	var trees []PageTree
	for _, root := range roots {
		children, err := store.GetPageChildren(root.ID)
		if err != nil {
			return nil, err
		}
		if children == nil {
			children = []parser.PageNode{}
		}
		trees = append(trees, PageTree{Page: root, Children: children})
	}
	return trees, nil
}
