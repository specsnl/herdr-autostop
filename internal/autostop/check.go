package autostop

import (
	"context"
	"fmt"

	"github.com/specsnl/herdr-autostop/status"
)

// deadline is when the machine powers off, from the config and the state, or 0
// when the mode is off.
func (m *Machine) deadline(cfg Config) (int64, error) {
	boot, err := m.bootTime()
	if err != nil {
		return 0, err
	}

	var deadline int64

	switch cfg.Mode {
	case status.ModeOff:
		return 0, nil
	case status.ModeAfter:
		deadline = boot + int64(cfg.Hours)*3600
	case status.ModeIdle:
		last, ok := m.readState(lastActive)
		// Nothing from before this boot counts: the box was off meanwhile.
		if !ok || last < boot {
			last = boot
		}

		deadline = last + int64(cfg.Hours)*3600
	}

	if snooze, ok := m.readState(snoozeUntil); ok && snooze > deadline {
		deadline = snooze
	}

	return deadline, nil
}

// Check is what the timer runs every 5 minutes: it tracks activity, warns 15
// minutes ahead, and powers off once a warning is at least that old.
func (m *Machine) Check(ctx context.Context) error {
	cfg := m.loadConfig()
	t := m.now()

	if cfg.Mode == status.ModeOff {
		return m.clearState(warnedAt)
	}

	if cfg.Mode == status.ModeIdle {
		activity, err := m.detectActivity(ctx)
		if err != nil {
			return err
		}

		if activity != "" {
			if err := m.writeState(lastActive, t); err != nil {
				return err
			}

			return m.clearState(warnedAt)
		}

		// The first check after enabling or booting starts the idle clock.
		if _, ok := m.readState(lastActive); !ok {
			if err := m.writeState(lastActive, t); err != nil {
				return err
			}
		}
	}

	deadline, err := m.deadline(cfg)
	if err != nil {
		return err
	}

	boot, err := m.bootTime()
	if err != nil {
		return err
	}

	warned, isWarned := m.readState(warnedAt)
	// A warning from before this boot was never followed by a power-off.
	if isWarned && warned < boot {
		if err := m.clearState(warnedAt); err != nil {
			return err
		}

		isWarned = false
	}

	if isWarned && warned+warnSeconds <= t && deadline <= t {
		return m.powerOff(ctx, cfg)
	}

	if !isWarned && deadline-warnSeconds <= t {
		return m.warn(ctx, cfg, t, max(deadline, t+warnSeconds))
	}

	return nil
}

func (m *Machine) powerOff(ctx context.Context, cfg Config) error {
	fmt.Fprintf(m.Stdout, "herdr-autostop: powering off (%s %dh)\n", cfg.Mode, cfg.Hours)

	if err := m.clearState(warnedAt); err != nil {
		return err
	}

	if err := m.clearState(snoozeUntil); err != nil {
		return err
	}

	err := m.Runner.Run(ctx, Command{Name: "systemctl", Args: []string{"poweroff"}, Stdout: m.Stdout, Stderr: m.Stderr})
	if err != nil {
		return fmt.Errorf("systemctl poweroff: %w", err)
	}

	return nil
}

func (m *Machine) warn(ctx context.Context, cfg Config, t, at int64) error {
	if err := m.writeState(warnedAt, t); err != nil {
		return err
	}

	m.notify(ctx, fmt.Sprintf(
		"herdr-autostop: this machine powers off at %s (%s %dh). "+
			"Run 'herdr-autostop snooze 1h' to put it back, or 'herdr-autostop disable'.",
		m.fmtTime(at), cfg.Mode, cfg.Hours,
	))

	fmt.Fprintf(m.Stdout, "herdr-autostop: warned, powering off at %s\n", m.fmtTime(at))

	return nil
}

// notify shows msg through wall and, while the dev user's core runs, an hc
// terminal. Neither failing stops the check.
func (m *Machine) notify(ctx context.Context, msg string) {
	_ = m.Runner.Run(ctx, Command{Name: "wall", Args: []string{msg}, Stdout: m.Stdout})

	if !m.coreRunning(ctx) {
		return
	}

	c, err := m.asDevUser("hc", "run", "--bg", "--no-parent", "--rm", "--name", hcTerminal, "--cwd", "/",
		"--", "sh", "-c", `printf "%s\n" "$1"; sleep 900`, "herdr-autostop", msg)
	if err != nil {
		return
	}

	_ = m.Runner.Run(ctx, c)
}
