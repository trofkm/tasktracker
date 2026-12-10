// Package cmd builds the cobra command tree.
package cmd

import (
	"github.com/spf13/cobra"

	"tasktracker/internal/cmd/subcommands"
)

// Execute runs the tt command tree.
func Execute(version string) error {
	return newRootCommand(version).Execute()
}

func newRootCommand(version string) *cobra.Command {
	root := &cobra.Command{
		Use:          "tt",
		Short:        "Local file-based kanban for humans and coding agents",
		Version:      version,
		SilenceUsage: true,
	}
	root.AddCommand(subcommands.NewServeCommand())
	root.AddCommand(subcommands.NewInitCommand())
	return root
}
