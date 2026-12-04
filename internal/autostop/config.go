package autostop

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/specsnl/herdr-autostop/status"
)

const (
	defaultHours = 3
	minHours     = 1
	maxHours     = 168
)

// Config is the mode and the hours of /etc/herdr-autostop.conf.
type Config struct {
	Mode  status.Mode
	Hours int
}

var configLine = regexp.MustCompile(`^[[:space:]]*(mode|hours)[[:space:]]*=`)

// ParseHours reads "3" or "3h" as 3. Only whole hours from 1 to 168 are valid.
func ParseHours(s string) (int, bool) {
	s = strings.TrimSuffix(s, "h")
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}

	h, err := strconv.Atoi(s)
	if err != nil || h < minHours || h > maxHours {
		return 0, false
	}

	return h, true
}

// loadConfig reads the config. A missing or broken one is off: the machine is
// never powered off because of a file it cannot read. A broken one is reported
// on stderr.
func (m *Machine) loadConfig() Config {
	cfg := Config{Mode: status.ModeOff, Hours: defaultHours}

	data, err := os.ReadFile(m.ConfPath)
	if err != nil {
		return cfg
	}

	var mode, hours string

	for line := range strings.SplitSeq(string(data), "\n") {
		if !configLine.MatchString(line) {
			continue
		}

		key, value := splitAssignment(line)

		switch key {
		case "mode":
			mode = value
		case "hours":
			hours = value
		}
	}

	switch status.Mode(mode) {
	case status.ModeOff, status.ModeIdle, status.ModeAfter:
	default:
		fmt.Fprintf(m.Stderr, "herdr-autostop: ignoring %s: mode '%s' is not off, idle or after\n", m.ConfPath, mode)

		return cfg
	}

	if status.Mode(mode) != status.ModeOff {
		h, ok := ParseHours(hours)
		if !ok {
			fmt.Fprintf(m.Stderr, "herdr-autostop: ignoring %s: hours '%s' is not 1-168\n", m.ConfPath, hours)

			return cfg
		}

		cfg.Hours = h
	}

	cfg.Mode = status.Mode(mode)

	return cfg
}

// splitAssignment is `IFS='=' read -r key value` followed by removing every
// space from both. read drops a single "=" that ends a one-word value.
func splitAssignment(line string) (string, string) {
	key, value, _ := strings.Cut(line, "=")
	if strings.Count(value, "=") == 1 && strings.HasSuffix(value, "=") {
		value = strings.TrimSuffix(value, "=")
	}

	return stripSpace(key), stripSpace(value)
}

func stripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\v', '\f', '\r':
			return -1
		}

		return r
	}, s)
}

func (m *Machine) writeConfig(mode status.Mode, hours int) error {
	content := fmt.Sprintf(`# herdr-autostop: off, idle (N hours without sessions or working hc
# terminals) or after (N hours after boot).
# Change it with: herdr-autostop enable --idle 2h | --after 8h | disable
mode=%s
hours=%d
`, mode, hours)

	tmp := m.ConfPath + ".tmp"

	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil { //nolint:gosec // the config is world-readable, as the script wrote it
		return fmt.Errorf("write the config: %w", err)
	}

	if err := os.Chmod(tmp, 0o644); err != nil { //nolint:gosec // as above
		return fmt.Errorf("write the config: %w", err)
	}

	if err := os.Rename(tmp, m.ConfPath); err != nil {
		return fmt.Errorf("write the config: %w", err)
	}

	return nil
}
