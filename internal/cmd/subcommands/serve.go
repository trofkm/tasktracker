// Package subcommands holds the leaf cobra commands.
package subcommands

import (
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"tasktracker/internal/app"
)

const (
	flagRoot      = "root"
	flagAddr      = "addr"
	flagOpen      = "open"
	flagMaxUpload = "max-upload"

	defaultRoot      = "./.tasktracker"
	defaultAddr      = "127.0.0.1:7420"
	defaultMaxUpload = "25MB"
)

// NewServeCommand returns the serve command.
func NewServeCommand() *cobra.Command {
	var config app.Config
	var maxUpload string

	command := &cobra.Command{
		Use:   "serve",
		Short: "Serve the board",
		RunE: func(cmd *cobra.Command, _ []string) error {
			limit, err := parseSize(maxUpload)
			if err != nil {
				return err
			}
			config.MaxUpload = limit

			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return app.Serve(ctx, config)
		},
	}

	command.Flags().StringVar(&config.Root, flagRoot, defaultRoot, "task tree root")
	command.Flags().StringVar(&config.Addr, flagAddr, defaultAddr, "listen address")
	command.Flags().BoolVar(&config.Open, flagOpen, false, "open the board in a browser")
	command.Flags().StringVar(&maxUpload, flagMaxUpload, defaultMaxUpload, "maximum attachment size (B, KB, MB, GB)")
	return command
}

func parseSize(value string) (int64, error) {
	normalized := strings.ToUpper(strings.TrimSpace(value))
	multiplier := int64(1)
	switch {
	case strings.HasSuffix(normalized, "GB"):
		multiplier = 1 << 30
		normalized = strings.TrimSuffix(normalized, "GB")
	case strings.HasSuffix(normalized, "MB"):
		multiplier = 1 << 20
		normalized = strings.TrimSuffix(normalized, "MB")
	case strings.HasSuffix(normalized, "KB"):
		multiplier = 1 << 10
		normalized = strings.TrimSuffix(normalized, "KB")
	case strings.HasSuffix(normalized, "B"):
		normalized = strings.TrimSuffix(normalized, "B")
	}

	number, err := strconv.ParseInt(strings.TrimSpace(normalized), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid upload limit %q: %w", value, err)
	}
	if number <= 0 {
		return 0, fmt.Errorf("upload limit must be positive, got %q", value)
	}
	return number * multiplier, nil
}
