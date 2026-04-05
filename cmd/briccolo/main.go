package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func main() {
	root := &cobra.Command{
		Use:   "briccolo",
		Short: "IaC knowledge graph — index your infrastructure, query it via MCP",
	}
	root.AddCommand(newIndexCmd())
	root.AddCommand(newStartCmd())
	root.AddCommand(newVizCmd())

	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
