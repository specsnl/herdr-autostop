package autostop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The state files, each one epoch-seconds value.
const (
	lastActive  = "last-active"
	warnedAt    = "warned-at"
	snoozeUntil = "snooze-until"
)

// readState returns the value of a state file, and false when it is missing or
// holds anything but digits.
func (m *Machine) readState(name string) (int64, bool) {
	data, err := os.ReadFile(filepath.Join(m.StateDir, name))
	if err != nil {
		return 0, false
	}

	v := strings.TrimRight(string(data), "\n")
	if v == "" || strings.Trim(v, "0123456789") != "" {
		return 0, false
	}

	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, false
	}

	return n, true
}

func (m *Machine) writeState(name string, v int64) error {
	path := filepath.Join(m.StateDir, name)
	tmp := path + ".tmp"

	if err := os.WriteFile(tmp, []byte(strconv.FormatInt(v, 10)+"\n"), 0o666); err != nil { //nolint:gosec // the umask applies, as to the script's redirect
		return fmt.Errorf("write %s: %w", name, err)
	}

	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return nil
}

func (m *Machine) clearState(name string) error {
	err := os.Remove(filepath.Join(m.StateDir, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("clear %s: %w", name, err)
	}

	return nil
}
