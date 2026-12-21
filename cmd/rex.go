package cmd

import (
	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/rex"
)

// rexFlags are shared by rex install and rex uninstall.
var rexFlags struct {
	platform, binary string
	dryRun, force    bool
}

var rexCmd = &cobra.Command{
	Use:     "rex",
	GroupID: groupSetup,
	Short:   "Add rift's actions to Rex, or take them away",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

func init() {
	rootCmd.AddCommand(rexCmd)
}

// addRexFlags declares the flags that rex install and rex uninstall share.
func addRexFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&rexFlags.dryRun, "dry-run", false, "show what would change without changing anything")
	cmd.Flags().BoolVar(&rexFlags.force, "force", false, "replace or remove action files you edited")
}

// rexTarget finds Rex's config folder and the rift binary the actions run.
func rexTarget(cmd *cobra.Command) (rex.Options, error) {
	return rex.Target(rexFlags.platform, rexFlags.binary, rexFlags.dryRun, rexFlags.force, cmd.OutOrStdout())
}
