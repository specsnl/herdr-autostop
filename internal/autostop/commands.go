package autostop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/specsnl/herdr-autostop/status"
)

// UsageError is a command used wrongly. It exits with code 2, and an empty one
// prints nothing, as the usage already went to stderr.
type UsageError string

func (e UsageError) Error() string { return string(e) }

// report is what status shows: the text and the JSON read the same values.
type report struct {
	cfg      Config
	now      int64
	activity string
	// deadline stays nil while the machine is active or the mode is off.
	deadline *int64
	snooze   *int64
	warned   *int64
	// byWarning is whether the warning, not the limit, sets the power-off time.
	byWarning bool
}

func (m *Machine) readStatus(ctx context.Context) (report, error) {
	r := report{now: m.now(), cfg: m.loadConfig()}
	if r.cfg.Mode == status.ModeOff {
		return r, nil
	}

	if r.cfg.Mode == status.ModeIdle {
		activity, err := m.detectActivity(ctx)
		if err != nil {
			return r, err
		}

		r.activity = activity
	}

	if snooze, ok := m.readState(snoozeUntil); ok && snooze > r.now {
		r.snooze = &snooze
	}

	boot, err := m.bootTime()
	if err != nil {
		return r, err
	}

	// A warning from before this boot was never followed by a power-off.
	if warned, ok := m.readState(warnedAt); ok && warned >= boot {
		r.warned = &warned
	}

	if r.activity != "" {
		return r, nil
	}

	deadline, err := m.deadline(r.cfg)
	if err != nil {
		return r, err
	}

	if r.warned != nil && *r.warned+warnSeconds > deadline {
		deadline = *r.warned + warnSeconds
		r.byWarning = true
	}

	r.deadline = &deadline

	return r, nil
}

// StatusText prints the mode and when the machine powers off.
func (m *Machine) StatusText(ctx context.Context) error {
	r, err := m.readStatus(ctx)
	if err != nil {
		return err
	}

	hours := r.cfg.Hours

	switch r.cfg.Mode {
	case status.ModeOff:
		fmt.Fprintln(m.Stdout, "mode:     off (never powers off)")

		return nil
	case status.ModeIdle:
		fmt.Fprintf(m.Stdout, "mode:     idle %dh (after %d hours without sessions or working hc terminals)\n", hours, hours)

		if r.activity != "" {
			fmt.Fprintf(m.Stdout, "activity: %s\n", r.activity)
			fmt.Fprintf(m.Stdout, "power-off: not while active, then %dh later\n", hours)

			return nil
		}

		fmt.Fprintln(m.Stdout, "activity: none")
	case status.ModeAfter:
		fmt.Fprintf(m.Stdout, "mode:     after %dh (%d hours after boot)\n", hours, hours)
	}

	if r.snooze != nil {
		fmt.Fprintf(m.Stdout, "snoozed:  until %s\n", m.fmtTime(*r.snooze))
	}

	if r.byWarning {
		fmt.Fprintf(m.Stdout, "power-off: %s (warned)\n", m.fmtTime(*r.deadline))
	} else {
		fmt.Fprintf(m.Stdout, "power-off: %s\n", m.fmtTime(*r.deadline))
	}

	return nil
}

// StatusJSON prints the status as one line of the status contract. It needs
// no write access.
func (m *Machine) StatusJSON(ctx context.Context) error {
	r, err := m.readStatus(ctx)
	if err != nil {
		return err
	}

	s := status.Status{
		Version:      status.Version,
		Mode:         r.cfg.Mode,
		Deadline:     r.deadline,
		SnoozedUntil: r.snooze,
		WarnedAt:     r.warned,
		Now:          r.now,
	}

	if r.cfg.Mode != status.ModeOff {
		s.Hours = &r.cfg.Hours
	}

	if r.cfg.Mode == status.ModeIdle && r.activity != "" {
		s.Activity = &r.activity
	}

	return s.Encode(m.Stdout)
}

// Enable writes the mode, cancels a warning and a snooze, and starts the idle
// clock.
func (m *Machine) Enable(ctx context.Context, mode status.Mode, hours int) error {
	if err := m.writeConfig(mode, hours); err != nil {
		return err
	}

	if err := m.clearState(warnedAt); err != nil {
		return err
	}

	if err := m.clearState(snoozeUntil); err != nil {
		return err
	}

	if err := m.writeState(lastActive, m.now()); err != nil {
		return err
	}

	return m.StatusText(ctx)
}

// Disable turns autostop off and keeps the hours for a later enable.
func (m *Machine) Disable(ctx context.Context) error {
	cfg := m.loadConfig()

	if err := m.writeConfig(status.ModeOff, cfg.Hours); err != nil {
		return err
	}

	if err := m.clearState(warnedAt); err != nil {
		return err
	}

	if err := m.clearState(snoozeUntil); err != nil {
		return err
	}

	return m.StatusText(ctx)
}

// Snooze puts the power-off back to hours from now, and cancels a warning.
func (m *Machine) Snooze(ctx context.Context, hours int) error {
	if err := m.writeState(snoozeUntil, m.now()+int64(hours)*3600); err != nil {
		return err
	}

	if err := m.clearState(warnedAt); err != nil {
		return err
	}

	return m.StatusText(ctx)
}

// NeedWrite re-runs this command, args, through sudo when the config or the
// state cannot be written. reran is true when it did, in a fake; a real re-run
// replaces this process. sudo resets the environment, so the paths are the
// defaults there.
func (m *Machine) NeedWrite(args []string) (reran bool, err error) {
	if writable(filepath.Dir(m.ConfPath)) && (!exists(m.ConfPath) || writable(m.ConfPath)) && writable(m.StateDir) {
		return false, nil
	}

	if m.Root {
		return false, UsageError(fmt.Sprintf("cannot write %s or %s", m.ConfPath, m.StateDir))
	}

	if err := m.Runner.Exec("sudo", append([]string{"--", m.Self}, args...)...); err != nil {
		return false, fmt.Errorf("re-run through sudo: %w", err)
	}

	return true, nil
}

func writable(path string) bool {
	return unix.Access(path, unix.W_OK) == nil
}

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}
