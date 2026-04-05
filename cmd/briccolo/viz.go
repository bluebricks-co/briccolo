package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
	"github.com/bluebricks-co/briccolo/pkg/viz"
	"github.com/spf13/cobra"
)

func newVizCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "viz [<repo-path-or-url>]",
		Short: "Index a repo and open the graph visualization in your browser",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repoPath := "."
			if len(args) > 0 {
				repoPath = args[0]
			}

			if isGitURL(repoPath) {
				tmp, err := cloneRepo(repoPath)
				if err != nil {
					return fmt.Errorf("clone %s: %w", repoPath, err)
				}
				defer os.RemoveAll(tmp)
				repoPath = tmp
			}

			if err := runIndex(cmd, []string{repoPath}); err != nil {
				return fmt.Errorf("index: %w", err)
			}

			dbPath, err := sqlite.DefaultDBPath(repoPath)
			if err != nil {
				return fmt.Errorf("resolve db path: %w", err)
			}
			store, err := sqlite.Open(dbPath)
			if err != nil {
				return fmt.Errorf("open graph db: %w", err)
			}
			defer store.Close()
			return viz.Serve(store)
		},
	}
}

func isGitURL(s string) bool {
	return strings.HasPrefix(s, "https://") ||
		strings.HasPrefix(s, "http://") ||
		strings.HasPrefix(s, "git@") ||
		strings.HasPrefix(s, "git://")
}

func cloneRepo(url string) (string, error) {
	tmp, err := os.MkdirTemp("", "briccolo-*")
	if err != nil {
		return "", err
	}
	c := exec.Command("git", "clone", "--depth=1", url, tmp)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	return tmp, nil
}
