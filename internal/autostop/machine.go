// Package autostop powers the machine off after N idle hours, or N hours after
// boot. It is a port of the herdr-autostop bash script of the autostop role in
// specsnl/specsops-ansible-collection, with the same files, decisions and
// output.
//
// Everything outside the process goes through three interfaces, so tests run
// every decision with a fake clock and fake commands: Clock, Uptime and Runner.
package autostop

import (
	"context"
	"io"
	"strings"
	"time"
)

const (
	// warnSeconds is how far ahead the warning goes out, and how old it must be
	// before the machine powers off.
	warnSeconds = 900
	// hcTerminal names the hc terminal that shows the warning. It never counts
	// as activity itself.
	hcTerminal = "herdr-autostop"
	// hcTimeout bounds `hc ls --json`; no answer in time counts as activity.
	hcTimeout = 30 * time.Second
)

// Clock tells the time. Its location is the one power-off times are shown in.
type Clock interface {
	Now() time.Time
}

// Uptime tells how long the machine has been up, in whole seconds.
type Uptime interface {
	Seconds() (int64, error)
}

// Command is one run of an external command. A nil Stdout or Stderr discards
// that stream.
type Command struct {
	Name   string
	Args   []string
	Stdout io.Writer
	Stderr io.Writer
}

// String is the command line, as the fakes log it.
func (c Command) String() string {
	return strings.Join(append([]string{c.Name}, c.Args...), " ")
}

// Runner runs external commands.
type Runner interface {
	// Run runs c and waits for it. Cancelling ctx stops it.
	Run(ctx context.Context, c Command) error
	// Exec replaces this process with name and args. It returns only on failure,
	// or in a fake.
	Exec(name string, args ...string) error
}

// Machine is the state and the surroundings one invocation works with.
type Machine struct {
	// ConfPath is the config, /etc/herdr-autostop.conf.
	ConfPath string
	// StateDir holds last-active, warned-at and snooze-until.
	StateDir string
	// DevUser is the user whose hc terminals count. Empty means hc is never asked.
	DevUser string
	// User is the user this process runs as.
	User string
	// Root is whether this process runs as root.
	Root bool
	// Self is this binary, as re-run through sudo.
	Self string

	Clock  Clock
	Uptime Uptime
	Runner Runner

	Stdout io.Writer
	Stderr io.Writer
}

func (m *Machine) now() int64 {
	return m.Clock.Now().Unix()
}

// fmtTime is `date -d @t '+%H:%M %Z'`.
func (m *Machine) fmtTime(t int64) string {
	return time.Unix(t, 0).In(m.Clock.Now().Location()).Format("15:04 MST")
}

func (m *Machine) bootTime() (int64, error) {
	up, err := m.Uptime.Seconds()
	if err != nil {
		return 0, err
	}

	return m.now() - up, nil
}
