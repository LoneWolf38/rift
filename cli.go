package main

import (
	"errors"
	"io"
	"strings"

	"github.com/integrii/flaggy"
)

type cliOptions struct {
	diffOptions
	command string
	help    bool
	socket  string
	role    string
}

func parseCLI(args []string) (cliOptions, *flaggy.Parser, error) {
	var options cliOptions
	parser := flaggy.NewParser("rexdiff")
	parser.Description = "Open an interactive file diff, Git diff, or merge editor in a floating Rex layer."
	parser.AdditionalHelpAppend = "With no subcommand, show unstaged changes. Put paths after --.\nFor a snapshot comparison, use --rev OLD NEW."
	parser.ShowHelpWithHFlag = false
	parser.ShowVersionWithVersionFlag = false
	parser.ShowCompletion = false
	parser.Bool(&options.help, "h", "help", "Show help")
	var sessions []string
	parser.StringSlice(&sessions, "", "session", "Target Rex session")
	parser.Bool(&options.cached, "", "cached", "Review staged changes")
	parser.Bool(&options.noIndex, "", "no-index", "Compare two local files after --")
	parser.StringSlice(&options.revs, "", "rev", "Compare two snapshots using --rev OLD NEW")

	diff := flaggy.NewSubcommand("diff")
	diff.Description = "Compare local files side by side or review Git changes."
	diff.AdditionalHelpAppend = "Pass at least two files to compare BASE with each FILE in order. Use ./ for filenames beginning with a dash.\nRun rexdiff diff with no operands to review unstaged changes. Put Git path filters after --."
	commit := flaggy.NewSubcommand("commit")
	commit.Description = "Review a commit against its first parent."
	commit.AdditionalHelpAppend = "Put optional path filters after --."
	revision := "HEAD"
	commit.AddPositionalValue(&revision, "REV", 1, false, "Commit to review")
	compare := flaggy.NewSubcommand("compare")
	compare.Description = "Review what a tip introduced since its common ancestor with a base."
	compare.AdditionalHelpAppend = "Put optional path filters after --."
	base, tip := "", "HEAD"
	compare.AddPositionalValue(&base, "BASE", 1, false, "Base revision")
	compare.AddPositionalValue(&tip, "TIP", 2, false, "Tip revision")
	merge := flaggy.NewSubcommand("merge")
	merge.Description = "Resolve unmerged files in the three-pane editor."
	merge.AdditionalHelpAppend = "To open one conflicted file directly, pass -- PATH."
	pane := flaggy.NewSubcommand("_pane")
	pane.Hidden = true
	pane.AddPositionalValue(&options.socket, "SOCKET", 1, false, "")
	pane.AddPositionalValue(&options.role, "ROLE", 2, false, "")
	for _, command := range []*flaggy.Subcommand{diff, commit, compare, merge, pane} {
		parser.AttachSubcommand(command, 1)
	}

	normalized, err := normalizeDiffArgs(args)
	if err != nil {
		return options, parser, err
	}
	// Flaggy registers one positional per argument. Expose the variadic form in help.
	fileOperands := make([]string, max(2, len(normalized)))
	for i := range fileOperands {
		name, description := "FILE...", "Files to compare with BASE"
		if i == 0 {
			name, description = "BASE", "File shown in the Before pane"
		}
		diff.AddPositionalValue(&fileOperands[i], name, i+1, false, description)
		diff.PositionalFlags[i].Hidden = i > 1
	}
	if err := parser.ParseArgs(normalized); err != nil {
		return options, parser, err
	}
	if options.help {
		return options, parser, nil
	}
	options.command = parser.TrailingSubcommand().Name
	options.paths = parser.TrailingArguments
	if len(sessions) > 1 || len(sessions) == 1 && (sessions[0] == "" || strings.HasPrefix(sessions[0], "--")) {
		return options, parser, errors.New("--session requires one session")
	}
	if len(sessions) == 1 {
		options.session = sessions[0]
	}
	modeCount := 0
	for _, command := range []*flaggy.Subcommand{&parser.Subcommand, diff, commit, compare, merge, pane} {
		for _, value := range command.ParsedValues {
			key, _, _ := strings.Cut(value.Key, "=")
			switch key {
			case "cached", "no-index":
				modeCount++
			}
		}
	}
	if len(options.revs) != 0 {
		modeCount++
		if len(options.revs) != 2 || !cliOperand(options.revs[0]) || !cliOperand(options.revs[1]) {
			return options, parser, errors.New("--rev requires two revisions")
		}
	}
	if modeCount > 1 || modeCount > 0 && options.command != "rexdiff" && options.command != "diff" {
		return options, parser, errors.New("use one comparison mode with rexdiff or rexdiff diff")
	}
	if options.command == "diff" && diff.PositionalFlags[0].Found {
		if modeCount > 0 && !options.noIndex {
			return options, parser, errors.New("use -- before path filters with --cached or --rev")
		}
		var paths []string
		for i, positional := range diff.PositionalFlags {
			if !positional.Found {
				break
			}
			paths = append(paths, fileOperands[i])
		}
		options.paths = append(paths, options.paths...)
		if len(options.paths) < 2 {
			return options, parser, errors.New("rexdiff diff requires at least two files for a local comparison")
		}
		options.localFiles = !options.noIndex
	}

	switch options.command {
	case "commit":
		if revision == "" {
			return options, parser, errors.New("commit requires a non-empty revision")
		}
		options.review, options.revs = "commit", []string{revision}
	case "compare":
		if base == "" || tip == "" {
			return options, parser, errors.New("compare requires a base revision and accepts one optional tip")
		}
		options.review, options.revs = "compare", []string{base, tip}
	case "merge":
		if len(options.paths) > 1 {
			return options, parser, errors.New("merge accepts one path after --")
		}
	case "_pane":
		if options.socket == "" || options.role == "" || options.session != "" || len(options.paths) != 0 {
			return options, parser, errors.New("invalid pane invocation")
		}
	default:
		if options.noIndex && len(options.paths) != 2 {
			return options, parser, errors.New("--no-index requires two files (use --no-index -- OLD NEW)")
		}
	}
	return options, parser, nil
}

func showCLIHelp(parser *flaggy.Parser, output io.Writer) error {
	command := parser.TrailingSubcommand()
	// Validate the base ourselves so compare --help works without a base.
	if command.Name == "compare" {
		command.PositionalFlags[0].Required = true
	}
	if command.Name == "commit" || command.Name == "compare" || command.Name == "merge" {
		for _, flag := range parser.Flags {
			switch flag.LongName {
			case "cached", "no-index", "rev":
				flag.Hidden = true
			}
		}
	}
	var help flaggy.Help
	help.ExtractValues(parser, "")
	if help.UsageString != "" && help.CommandName != parser.Name {
		for i, line := range help.Lines {
			if line == "    "+help.UsageString {
				help.Lines[i] = "    " + parser.Name + " " + strings.Replace(help.UsageString, "[BASE]", "BASE", 1)
				break
			}
		}
	}
	return parser.HelpTemplate.Execute(output, help)
}

// Flaggy accepts one value per flag. Keep the existing two-operand --rev
// spelling and let Flaggy parse the resulting repeated flag.
func normalizeDiffArgs(args []string) ([]string, error) {
	var result []string
	for len(args) > 0 {
		switch args[0] {
		case "--":
			return append(result, args...), nil
		case "":
			return nil, errors.New("unexpected empty argument")
		case "--session":
			if len(args) < 2 || args[1] == "" || strings.HasPrefix(args[1], "--") {
				return nil, errors.New("--session requires one session")
			}
			result = append(result, args[:2]...)
			args = args[2:]
			continue
		case "--rev":
			if len(args) < 3 || !cliOperand(args[1]) || !cliOperand(args[2]) {
				return nil, errors.New("--rev requires two revisions")
			}
			result = append(result, "--rev="+args[1], "--rev="+args[2])
			args = args[3:]
			continue
		case "--no-index":
			// The original shorthand also accepts filenames without --.
			if len(args) == 3 && cliOperand(args[1]) && cliOperand(args[2]) {
				return append(result, "--no-index", "--", args[1], args[2]), nil
			}
		}
		result = append(result, args[0])
		args = args[1:]
	}
	return result, nil
}

func cliOperand(value string) bool {
	return value != "" && !strings.HasPrefix(value, "-")
}
