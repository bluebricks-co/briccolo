package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/spf13/cobra"
)

func newIndexCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "index <repo-path>",
		Short: "Parse IaC files and build the knowledge graph",
		Args:  cobra.ExactArgs(1),
		RunE:  runIndex,
	}
}

func runIndex(cmd *cobra.Command, args []string) error {
	repoPath := args[0]
	dbPath, err := sqlite.DefaultDBPath(repoPath)
	if err != nil {
		return fmt.Errorf("resolve db path: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return fmt.Errorf("create db dir: %w", err)
	}

	store, err := sqlite.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer store.Close()

	if err := newIndexer(store).Index(repoPath); err != nil {
		return err
	}

	fmt.Printf("Index complete. DB: %s\n", dbPath)
	return nil
}
