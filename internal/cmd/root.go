// Package cmd is the herdr-autostop command tree.
//
// # No os.Exit here
//
// Commands return errors; main prints them and turns them into the exit code.
// os.Exit skips deferred cleanup, so calling it inside a command would leave
// writers unflushed.
//
// # Arguments as the script took them
//
// Every command disables Cobra's flag parsing and reads its arguments itself,
// so usage, errors and exit codes stay those of the bash script it replaces:
// bad usage exits 2, and --json, --idle and --after are positional.
package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/specsnl/herdr-autostop/internal/autostop"
)

const usage = `Usage: herdr-autostop <command>

  status                 show the mode and when the machine powers off
  status --json          the same as one JSON object, for scripts and Herdr mods
  enable --idle <N>h     power off after N hours without SSH, mosh or working hc terminals
  enable --after <N>h    power off N hours after boot
  disable                never power off
  snooze [<N>h]          put the power-off back by N hours (default 1h) from now
  check                  what the timer runs every 5 minutes
  version                print the version

Changing the mode needs root; the command re-runs itself with sudo.
`

// Execute builds the command tree and runs it against the process's arguments,
// streams and environment.
func Execute() error {
	return NewRootCmd(autostop.FromEnvironment(os.Stdout, os.Stderr)).Execute()
}

// ExitCode is the exit code for the error a command returned: 2 for bad usage,
// as the script's die, else 1.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}

	if _, ok := errors.AsType[autostop.UsageError](err); ok {
		return 2
	}

	return 1
}

// NewRootCmd builds the herdr-autostop root command, with every subcommand
// attached, working on m. Each command points m's streams at its own.
//
// Exported because a test drives the tree the way main does — build it, point
// cmd.SetOut/SetErr at buffers, execute — and that is the only way to assert
// what reaches each stream.
func NewRootCmd(m *autostop.Machine) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "herdr-autostop",
		Short: "Power a herdr machine off after N idle hours, or N hours after boot",

		// Without SilenceUsage every runtime failure appends the full usage block
		// after the message. Usage helps with a bad flag, not with a failed run.
		SilenceUsage: true,

		// Without SilenceErrors Cobra prints its own "Error: ..." line in addition
		// to main's. main owns the single print.
		SilenceErrors: true,

		// The root takes what is not a command: help, --version, or a mistake,
		// which prints the usage on stderr and exits 2.
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case len(args) == 1 && args[0] == "--version":
				writeVersion(cmd.OutOrStdout(), true)

				return nil
			case len(args) > 0 && (args[0] == "-h" || args[0] == "--help"):
				fmt.Fprint(cmd.OutOrStdout(), usage)

				return nil
			}

			fmt.Fprint(cmd.ErrOrStderr(), usage)

			return autostop.UsageError("")
		},
	}

	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.SetHelpFunc(func(cmd *cobra.Command, _ []string) { fmt.Fprint(cmd.OutOrStdout(), usage) })
	cmd.SetHelpCommand(&cobra.Command{
		Use:                "help",
		Hidden:             true,
		DisableFlagParsing: true,
		Run:                func(cmd *cobra.Command, _ []string) { fmt.Fprint(cmd.OutOrStdout(), usage) },
	})

	cmd.AddCommand(
		newStatusCmd(m),
		newEnableCmd(m),
		newDisableCmd(m),
		newSnoozeCmd(m),
		newCheckCmd(m),
		newVersionCmd(),
	)

	return cmd
}

// on returns m with its streams pointed at cmd's.
func on(m *autostop.Machine, cmd *cobra.Command) *autostop.Machine {
	c := *m
	c.Stdout = cmd.OutOrStdout()
	c.Stderr = cmd.ErrOrStderr()

	return &c
}

// writing runs a command that writes the config or the state: through sudo
// when this user cannot.
func writing(m *autostop.Machine, run func(*cobra.Command, *autostop.Machine, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		m := on(m, cmd)

		reran, err := m.NeedWrite(append([]string{cmd.Name()}, args...))
		if err != nil || reran {
			return err
		}

		return run(cmd, m, args)
	}
}
