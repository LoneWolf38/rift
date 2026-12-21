package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/config"
)

var configKeybindsCmd = &cobra.Command{
	Use:   "list-keybinds",
	Short: "List every action and the keys bound to it",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, _ []string) {
		fmt.Fprintln(cmd.OutOrStdout(), config.ListKeybinds(config.Active.Keybinds))
	},
}

func init() {
	configCmd.AddCommand(configKeybindsCmd)
}
