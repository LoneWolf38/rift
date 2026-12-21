package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/config"
)

var configPathCmd = &cobra.Command{
	Use:   "path",
	Short: "Print the config file's path",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, _ []string) {
		fmt.Fprintln(cmd.OutOrStdout(), config.Active.Path)
	},
}

func init() {
	configCmd.AddCommand(configPathCmd)
}
