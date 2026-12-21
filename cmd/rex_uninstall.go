package cmd

import (
	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/rex"
)

var rexUninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Remove rift's Rex actions and their line in init.lua",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		options, err := rexTarget(cmd)
		if err != nil {
			return failed(err)
		}
		return failed(rex.Uninstall(cmd.Context(), options))
	},
}

func init() {
	addRexFlags(rexUninstallCmd)
	rexCmd.AddCommand(rexUninstallCmd)
}
