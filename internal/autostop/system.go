package autostop

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// waitDelay is how long a cancelled command gets after SIGTERM, as `timeout`
// sends, before it is killed.
const waitDelay = 5 * time.Second

// SystemClock is the real clock, in the local time zone.
type SystemClock struct{}

// Now returns the current local time.
func (SystemClock) Now() time.Time { return time.Now() }

// UptimeFile reads the uptime from a file in the format of /proc/uptime.
type UptimeFile string

// Seconds returns the first field of the file, without its fraction.
func (f UptimeFile) Seconds() (int64, error) {
	data, err := os.ReadFile(string(f))
	if err != nil {
		return 0, fmt.Errorf("read the uptime: %w", err)
	}

	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, fmt.Errorf("read the uptime: %s is empty", f)
	}

	whole, _, _ := strings.Cut(fields[0], ".")

	up, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("read the uptime from %s: %w", f, err)
	}

	return up, nil
}

// ExecRunner runs real commands.
type ExecRunner struct{}

// Run runs c. Cancelling ctx sends SIGTERM, as `timeout` does.
func (ExecRunner) Run(ctx context.Context, c Command) error {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Stdout = c.Stdout
	cmd.Stderr = c.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = waitDelay

	return cmd.Run()
}

// Exec replaces this process with name.
func (ExecRunner) Exec(name string, args ...string) error {
	path, err := exec.LookPath(name)
	if err != nil {
		return err
	}

	return syscall.Exec(path, append([]string{name}, args...), os.Environ()) //nolint:gosec // only ever sudo -- this binary
}

// FromEnvironment builds the Machine for this process. HERDR_AUTOSTOP_CONF,
// _STATE_DIR, _UPTIME_FILE and _USER override the defaults; the dev user is
// otherwise SUDO_USER, else this user when it is not root.
func FromEnvironment(stdout, stderr io.Writer) *Machine {
	uid := os.Geteuid()

	name := ""
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil {
		name = u.Username
	}

	devUser := envOr("HERDR_AUTOSTOP_USER", os.Getenv("SUDO_USER"))
	// Run as the dev user itself, as through hc exec, it reads its own terminals.
	if devUser == "" && uid != 0 {
		devUser = name
	}

	return &Machine{
		ConfPath: envOr("HERDR_AUTOSTOP_CONF", "/etc/herdr-autostop.conf"),
		StateDir: envOr("HERDR_AUTOSTOP_STATE_DIR", "/var/lib/herdr-autostop"),
		DevUser:  devUser,
		User:     name,
		Root:     uid == 0,
		Self:     self(),
		Clock:    SystemClock{},
		Uptime:   UptimeFile(envOr("HERDR_AUTOSTOP_UPTIME_FILE", "/proc/uptime")),
		Runner:   ExecRunner{},
		Stdout:   stdout,
		Stderr:   stderr,
	}
}

// envOr is ${name:-fallback}: an empty variable counts as unset.
func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}

	return fallback
}

// self is this binary as the script's $0 was: the path it was started by, found
// on PATH when it was started by name. sudoers names that path.
func self() string {
	arg0 := os.Args[0]
	if !strings.Contains(arg0, "/") {
		if path, err := exec.LookPath(arg0); err == nil {
			return path
		}
	}

	return arg0
}
