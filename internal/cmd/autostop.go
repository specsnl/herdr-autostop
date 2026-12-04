package cmd

import (
	"github.com/spf13/cobra"

	"github.com/specsnl/herdr-autostop/internal/autostop"
	"github.com/specsnl/herdr-autostop/status"
)

const (
	usageStatus  = "usage: herdr-autostop status [--json]"
	usageEnable  = "usage: herdr-autostop enable --idle <N>h | --after <N>h"
	usageDisable = "usage: herdr-autostop disable"
	usageSnooze  = "usage: herdr-autostop snooze [<N>h]"
)

func newStatusCmd(m *autostop.Machine) *cobra.Command {
	return &cobra.Command{
		Use:                "status [--json]",
		Short:              "Show the mode and when the machine powers off",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m := on(m, cmd)

			switch {
			case len(args) == 0:
				return m.StatusText(cmd.Context())
			case len(args) == 1 && args[0] == "--json":
				return m.StatusJSON(cmd.Context())
			}

			return autostop.UsageError(usageStatus)
		},
	}
}

func newEnableCmd(m *autostop.Machine) *cobra.Command {
	return &cobra.Command{
		Use:                "enable --idle <N>h | --after <N>h",
		Short:              "Power off after N idle hours, or N hours after boot",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: writing(m, func(cmd *cobra.Command, m *autostop.Machine, args []string) error {
			if len(args) != 2 {
				return autostop.UsageError(usageEnable)
			}

			var mode status.Mode

			switch args[0] {
			case "--idle":
				mode = status.ModeIdle
			case "--after":
				mode = status.ModeAfter
			default:
				return autostop.UsageError(usageEnable)
			}

			hours, ok := autostop.ParseHours(args[1])
			if !ok {
				return autostop.UsageError("hours must be a whole number from 1 to 168, like 3h")
			}

			return m.Enable(cmd.Context(), mode, hours)
		}),
	}
}

func newDisableCmd(m *autostop.Machine) *cobra.Command {
	return &cobra.Command{
		Use:                "disable",
		Short:              "Never power off",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: writing(m, func(cmd *cobra.Command, m *autostop.Machine, args []string) error {
			if len(args) != 0 {
				return autostop.UsageError(usageDisable)
			}

			return m.Disable(cmd.Context())
		}),
	}
}

func newSnoozeCmd(m *autostop.Machine) *cobra.Command {
	return &cobra.Command{
		Use:                "snooze [<N>h]",
		Short:              "Put the power-off back by N hours (default 1h) from now",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: writing(m, func(cmd *cobra.Command, m *autostop.Machine, args []string) error {
			if len(args) > 1 {
				return autostop.UsageError(usageSnooze)
			}

			// ${1:-1h}: an empty argument is the default too.
			arg := "1h"
			if len(args) == 1 && args[0] != "" {
				arg = args[0]
			}

			hours, ok := autostop.ParseHours(arg)
			if !ok {
				return autostop.UsageError("hours must be a whole number from 1 to 168, like 1h")
			}

			return m.Snooze(cmd.Context(), hours)
		}),
	}
}

func newCheckCmd(m *autostop.Machine) *cobra.Command {
	return &cobra.Command{
		Use:   "check",
		Short: "What the timer runs every 5 minutes",
		// The script ignored arguments to check.
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: writing(m, func(cmd *cobra.Command, m *autostop.Machine, _ []string) error {
			return m.Check(cmd.Context())
		}),
	}
}
