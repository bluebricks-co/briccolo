package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	briccolomcp "github.com/bluebricks-co/briccolo/pkg/mcp"
	"github.com/fsnotify/fsnotify"
	"github.com/spf13/cobra"
)

var watchedExts = map[string]bool{
	".tf":   true,
	".hcl":  true,
	".yaml": true,
	".yml":  true,
	".json": true,
}

func newStartCmd() *cobra.Command {
	var repoPath string
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Index the repo and start the MCP server with automatic file watching",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runServe(repoPath)
		},
	}
	cmd.Flags().StringVarP(&repoPath, "repo", "r", ".", "Path to the repo to index and serve")
	return cmd
}

func runServe(repoPath string) error {
	dbPath, err := sqlite.DefaultDBPath(repoPath)
	if err != nil {
		return fmt.Errorf("resolve db path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return fmt.Errorf("create db dir: %w", err)
	}

	store, err := sqlite.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open graph db: %w", err)
	}
	defer store.Close()

	idx := newIndexer(store)

	slog.Info("indexing", "repo", repoPath)
	if err := idx.Index(repoPath); err != nil {
		return fmt.Errorf("initial index: %w", err)
	}

	go func() {
		if err := startWatcher(repoPath, func() {
			slog.Info("reindexing", "repo", repoPath)
			if err := idx.Index(repoPath); err != nil {
				slog.Error("reindex failed", "err", err)
			} else {
				slog.Info("reindex complete")
			}
		}); err != nil {
			slog.Warn("file watcher unavailable, changes won't be picked up automatically", "err", err)
		}
	}()

	return briccolomcp.Serve(store)
}

// startWatcher watches repoPath recursively and calls onChange after a 500ms
// debounce whenever a relevant file changes. Blocks until the watcher closes.
func startWatcher(repoPath string, onChange func()) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()

	if err := filepath.WalkDir(repoPath, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		return watcher.Add(path)
	}); err != nil {
		return fmt.Errorf("watch repo: %w", err)
	}

	var (
		mu    sync.Mutex
		timer *time.Timer
	)

	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if !watchedExts[filepath.Ext(event.Name)] {
				continue
			}
			mu.Lock()
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(500*time.Millisecond, onChange)
			mu.Unlock()

		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			slog.Warn("watcher error", "err", err)
		}
	}
}
