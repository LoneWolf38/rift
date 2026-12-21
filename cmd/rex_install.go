package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/rex"
)

var rexInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install rift's Rex actions and load them from init.lua",
	Long: `Copy rift's Lua actions into the rift folder of Rex's config folder and add
require("rift") to the end of init.lua, saving init.lua.bak first. Then reload
Rex's config. Run it again after updating rift to update the actions.

The actions are: Show Changes, Resolve Conflicts, and Compare File Between
Revisions. Each one works on the Git repository of the focused terminal.`,
	Example: `  rift rex install
  rift rex install --dry-run
  rift rex install --platform windows --dry-run`,
	Args: cobra.NoArgs,
	PreRunE: func(*cobra.Command, []string) error {
		switch rexFlags.platform {
		case "", "unix", "windows":
			return nil
		}
		return fmt.Errorf("--platform must be unix or windows, not %q", rexFlags.platform)
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		options, err := rexTarget(cmd)
		if err != nil {
			return failed(err)
		}
		return failed(rex.Install(cmd.Context(), options))
	},
}

func init() {
	flags := rexInstallCmd.Flags()
	flags.StringVar(&rexFlags.platform, "platform", "", "install the `unix` or `windows` actions (default: this system's)")
	flags.StringVar(&rexFlags.binary, "binary", "", "the rift binary the actions run (default: this one)")
	addRexFlags(rexInstallCmd)
	_ = rexInstallCmd.MarkFlagFilename("binary")
	_ = rexInstallCmd.RegisterFlagCompletionFunc("platform",
		cobra.FixedCompletions([]string{"unix", "windows"}, cobra.ShellCompDirectiveNoFileComp))
	rexCmd.AddCommand(rexInstallCmd)
}
