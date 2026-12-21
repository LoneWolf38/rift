package cmd

import (
	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:     "config",
	GroupID: groupSetup,
	Short:   "Show where rift's config lives, check it, and list keybinds",
	Long: `rift reads a Ghostty-style config: key = value lines, # comments, and repeatable
keys such as palette and keybind. See the README for every key.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

func init() {
	rootCmd.AddCommand(configCmd)
}
