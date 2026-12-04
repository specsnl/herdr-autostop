package cmd_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/specsnl/herdr-autostop/internal/autostop"
	"github.com/specsnl/herdr-autostop/internal/cmd"
)

// run builds the tree the way main does, points both streams at buffers, and
// executes. If a test cannot see the output, a command wrote to
// os.Stdout/os.Stderr directly and the wiring is wrong. Commands that reach the
// machine are tested with the fakes in autostop_test.go.
func run(t *testing.T, args ...string) (string, string, error) {
	t.Helper()

	var stdout, stderr bytes.Buffer

	root := cmd.NewRootCmd(&autostop.Machine{})
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(args)

	err := root.Execute()

	return stdout.String(), stderr.String(), err
}

const usageLine = "Usage: herdr-autostop <command>\n"

// As the script: no command is bad usage, so the usage goes to stderr.
func TestRoot_BareInvocationPrintsUsageAndExits2(t *testing.T) {
	stdout, stderr, err := run(t)
	if got := cmd.ExitCode(err); got != 2 {
		t.Errorf("exit code %d, want 2", got)
	}

	if stdout != "" || !strings.HasPrefix(stderr, usageLine) {
		t.Errorf("stdout = %q, stderr = %q, want the usage on stderr only", stdout, stderr)
	}

	if err.Error() != "" {
		t.Errorf("error = %q, want an empty one: the usage already says it", err)
	}
}

func TestRoot_UnknownCommandPrintsUsageAndExits2(t *testing.T) {
	for _, args := range [][]string{{"bogus"}, {"--bogus"}, {""}, {"--version", "extra"}} {
		stdout, stderr, err := run(t, args...)
		if got := cmd.ExitCode(err); got != 2 {
			t.Errorf("%q: exit code %d, want 2", args, got)
		}

		if stdout != "" || !strings.HasPrefix(stderr, usageLine) {
			t.Errorf("%q: stdout = %q, stderr = %q, want the usage on stderr only", args, stdout, stderr)
		}
	}
}

func TestRoot_HelpPrintsUsageOnStdout(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}, {"help", "status"}} {
		stdout, stderr, err := run(t, args...)
		if err != nil {
			t.Errorf("%q: %v", args, err)
		}

		if !strings.HasPrefix(stdout, usageLine) || stderr != "" {
			t.Errorf("%q: stdout = %q, stderr = %q, want the usage on stdout only", args, stdout, stderr)
		}
	}
}

func TestRoot_HasNoCompletionCommand(t *testing.T) {
	if _, _, err := run(t, "completion", "bash"); cmd.ExitCode(err) != 2 {
		t.Errorf("completion: error = %v, want bad usage", err)
	}
}

// Without SilenceUsage every runtime failure drags the usage block along;
// without SilenceErrors Cobra prints its own copy next to main's.
func TestRoot_SilencesUsageAndErrors(t *testing.T) {
	root := cmd.NewRootCmd(&autostop.Machine{})
	if !root.SilenceUsage || !root.SilenceErrors {
		t.Fatalf("SilenceUsage = %v, SilenceErrors = %v, want both true", root.SilenceUsage, root.SilenceErrors)
	}

	_, stderr, err := run(t, "version", "extra")
	if err == nil {
		t.Fatal("want an error, got none")
	}

	if stderr != "" {
		t.Errorf("stderr = %q, want nothing; main owns the single print", stderr)
	}
}

// --version is local to the root: a subcommand has no version of its own.
func TestRoot_VersionFlagIsNotPersistent(t *testing.T) {
	_, _, err := run(t, "version", "--version")
	if err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("error = %v, want an unknown flag", err)
	}
}

func TestExitCode(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{nil, 0},
		{errors.New("boom"), 1},
		{autostop.UsageError("usage: herdr-autostop disable"), 2},
		{autostop.UsageError(""), 2},
	} {
		if got := cmd.ExitCode(tc.err); got != tc.want {
			t.Errorf("ExitCode(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}
