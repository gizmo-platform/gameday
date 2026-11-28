package cmd

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/goccy/go-yaml"
	"github.com/spf13/cobra"

	"github.com/gizmo-platform/gameday/modules/best"
	"github.com/gizmo-platform/gameday/modules/game"
)

var (
	debugGameLintCmd = &cobra.Command{
		Use:   "lint <file>",
		Short: "Lint a game setup file",
		Long:  debugGameLintCmdLongDocs,
		Args:  cobra.ExactArgs(1),
		Run:   debugGameLintCmdRun,
	}

	debugGameLintQuick bool

	debugGameLintCmdLongDocs = `debug game lint <file>

Check a game setup file for problems before uploading it.  The file is
parsed the same way the setup upload parses it, and every expr
expression in it is compiled against the environment it runs with, so
a typo'd identifier or a wrong result type surfaces here.  Every
advancement filter, schedule generator, tie-breaker, and source phase
referenced by the file must exist; otherwise the problem surfaces at
runtime the first time the offending phase is scheduled or advanced,
with no context to go on.

Unless --quick is given the advancement chain is then simulated: a
synthetic roster is built at each of the roster sizes the file's own
Suppress, When, and SliceExpr expressions mention (plus their
neighbors), and the phases are played through in dependency order.
That catches the size-boundary defects static checks cannot see: a
round that would receive exactly one team, a round that would receive
nobody and stay blocked forever, and expressions that crash at a
particular roster size.  Filters that consult their own module's data
run with structural selection during the simulation; every limitation
of the simulation is reported as a note.  Notes and redundancy hints
are informational and do not affect the exit code.

The command exits with status 0 if the file is clean, 1 if problems
were found, and 2 if the file could not be read or parsed.
`
)

func init() {
	debugGameLintCmd.Flags().BoolVar(&debugGameLintQuick, "quick", false, "skip the advancement simulation")
	debugGameCmd.AddCommand(debugGameLintCmd)
}

func debugGameLintCmdRun(c *cobra.Command, args []string) {
	b, err := os.ReadFile(args[0])
	if err != nil {
		slog.Error("Error reading game setup file", "file", args[0], "error", err)
		os.Exit(2)
	}

	cfg := game.Config{}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		slog.Error("Error parsing game setup file", "file", args[0], "error", err)
		os.Exit(2)
	}

	// best.New registers the BEST module's advancement filter and
	// tie-breaker.  It is only partially initialized here, but that is
	// all the linter needs: a complete filter and tie-breaker registry.
	// It does not touch the database.
	best.New("onsite", nil, nil, nil)

	problems := game.LintConfig(cfg)

	for _, note := range game.LintRedundancyNotes(cfg) {
		fmt.Fprintln(os.Stdout, "note:", note)
	}

	// The simulation assumes the static checks passed: undefined
	// phase IDs or unregistered filters would just produce noise on
	// top of the problems already found.
	if len(problems) == 0 && !debugGameLintQuick {
		simProblems, simNotes := game.LintSimulation(cfg)
		problems = append(problems, simProblems...)
		for _, note := range simNotes {
			fmt.Fprintln(os.Stdout, "note:", note)
		}
	}

	if len(problems) == 0 {
		slog.Info("Game setup file is clean", "file", args[0])
		return
	}

	for _, p := range problems {
		fmt.Fprintln(os.Stderr, p)
	}
	os.Exit(1)
}
