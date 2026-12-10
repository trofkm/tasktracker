// Package subcommands holds the leaf cobra commands.
package subcommands

import (
	"github.com/spf13/cobra"

	"tasktracker/internal/app"
)

const agentFileName = "AGENTS.md"

// NewInitCommand returns the init command.
func NewInitCommand() *cobra.Command {
	var root string

	command := &cobra.Command{
		Use:   "init",
		Short: "Create the task tree and the agent block in AGENTS.md",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return app.Init(root, agentFileName)
		},
	}

	command.Flags().StringVar(&root, flagRoot, defaultRoot, "task tree root")
	return command
}
