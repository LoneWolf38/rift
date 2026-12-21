package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/config"
)

var configValidateCmd = &cobra.Command{
	Use:   "validate",
	Short: "Check the config file and its theme",
	Long:  "Print every problem in the config file and its theme, and exit 1 if there are any.",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		active := config.Active
		if len(active.Problems) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No problems in", active.Path)
			return nil
		}
		for _, problem := range active.Problems {
			fmt.Fprintln(cmd.OutOrStdout(), problem)
		}
		noun := "problems"
		if len(active.Problems) == 1 {
			noun = "problem"
		}
		return failed(fmt.Errorf("%d %s in %s", len(active.Problems), noun, active.Path))
	},
}

func init() {
	configCmd.AddCommand(configValidateCmd)
}
