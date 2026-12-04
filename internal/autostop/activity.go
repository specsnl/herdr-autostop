package autostop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/user"
	"regexp"
	"strings"
)

var (
	nottySession   = regexp.MustCompile(`^sshd(-session)?: [^ ]+@notty`)
	hcConnect      = regexp.MustCompile(`(^|/)herdr-core connect`)
	maxProcessHops = 64
)

// ttySessions counts the logins with a terminal: SSH with a pty, mosh (utmp
// through utempter) and the console. A failing who counts what it printed.
func (m *Machine) ttySessions(ctx context.Context) int {
	var out bytes.Buffer

	_ = m.Runner.Run(ctx, Command{Name: "who", Stdout: &out, Stderr: m.Stderr})

	n := 0

	for line := range strings.SplitSeq(out.String(), "\n") {
		if line != "" {
			n++
		}
	}

	return n
}

// nottySessions counts the SSH sessions without a pty, as VS Code Remote-SSH
// and Zed remote open them.
func (m *Machine) nottySessions(ctx context.Context) (int, error) {
	var out bytes.Buffer

	err := m.Runner.Run(ctx, Command{Name: "ps", Args: []string{"-eo", "pid=,ppid=,args="}, Stdout: &out, Stderr: m.Stderr})
	if err != nil {
		return 0, fmt.Errorf("ps: %w", err)
	}

	return countNottySessions(out.String()), nil
}

// countNottySessions reads `ps -eo pid=,ppid=,args=`. The connection hc on
// another machine keeps to this one ends in `herdr-core connect` and does not
// count: it stays up while the laptop is open.
func countNottySessions(ps string) int {
	parent := map[string]string{}
	cmd := map[string]string{}

	for line := range strings.SplitSeq(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}

		parent[f[0]] = f[1]
		cmd[f[0]] = strings.Join(f[2:], " ")
	}

	sessions := map[string]bool{}

	for pid, args := range cmd {
		if nottySession.MatchString(args) {
			sessions[pid] = true
		}
	}

	hc := map[string]bool{}

	for pid, args := range cmd {
		if !hcConnect.MatchString(args) {
			continue
		}

		q := parent[pid]
		for range maxProcessHops {
			if _, ok := parent[q]; !ok {
				break
			}

			if sessions[q] {
				hc[q] = true

				break
			}

			q = parent[q]
		}
	}

	return len(sessions) - len(hc)
}

// asDevUser runs name as the dev user, with its HOME and XDG_RUNTIME_DIR, so hc
// finds the user's own core.
func (m *Machine) asDevUser(name string, args ...string) (Command, error) {
	if m.User == m.DevUser {
		return Command{Name: name, Args: args}, nil
	}

	u, err := user.Lookup(m.DevUser)
	if err != nil {
		return Command{}, fmt.Errorf("look up %s: %w", m.DevUser, err)
	}

	return Command{
		Name: "runuser",
		Args: append([]string{
			"-u", m.DevUser, "--",
			"env", "HOME=" + u.HomeDir, "XDG_RUNTIME_DIR=/run/user/" + u.Uid,
			name,
		}, args...),
	}, nil
}

// coreRunning is whether the dev user's herdr-core runs. Without it there are
// no terminals, and an hc command would start one.
func (m *Machine) coreRunning(ctx context.Context) bool {
	if m.DevUser == "" {
		return false
	}

	return m.Runner.Run(ctx, Command{Name: "pgrep", Args: []string{"-u", m.DevUser, "-x", "herdr-core"}}) == nil
}

// workingTerminals counts the local hc terminals whose agent is working. ok is
// false when hc does not answer, which counts as activity: a monitoring failure
// never ends running work.
func (m *Machine) workingTerminals(ctx context.Context) (n int, ok bool) {
	if !m.coreRunning(ctx) {
		return 0, true
	}

	c, err := m.asDevUser("hc", "ls", "--json")
	if err != nil {
		return 0, false
	}

	var out bytes.Buffer

	c.Stdout = &out

	ctx, cancel := context.WithTimeout(ctx, hcTimeout)
	defer cancel()

	if err := m.Runner.Run(ctx, c); err != nil {
		return 0, false
	}

	return countWorking(out.Bytes())
}

// countWorking reads `hc ls --json`, skipping terminals on other machines (their
// address holds a "/") and the warning's own terminal. Empty output, which jq
// answered with nothing, counts no terminals.
func countWorking(data []byte) (int, bool) {
	if len(bytes.TrimSpace(data)) == 0 {
		return 0, true
	}

	var ls struct {
		Terminals []struct {
			Address *string `json:"address"`
			Name    any     `json:"name"`
			Status  any     `json:"status"`
		} `json:"terminals"`
	}

	if err := json.Unmarshal(data, &ls); err != nil {
		return 0, false
	}

	n := 0

	for _, t := range ls.Terminals {
		if t.Address != nil && strings.Contains(*t.Address, "/") {
			continue
		}

		if t.Name == hcTerminal {
			continue
		}

		if t.Status == "working" {
			n++
		}
	}

	return n, true
}

// detectActivity describes what keeps the machine busy, or returns "".
func (m *Machine) detectActivity(ctx context.Context) (string, error) {
	tty := m.ttySessions(ctx)

	notty, err := m.nottySessions(ctx)
	if err != nil {
		return "", err
	}

	working, ok := m.workingTerminals(ctx)

	var parts []string

	if tty > 0 {
		parts = append(parts, fmt.Sprintf("%d terminal session(s)", tty))
	}

	if notty > 0 {
		parts = append(parts, fmt.Sprintf("%d SSH session(s) without a terminal", notty))
	}

	switch {
	case !ok:
		parts = append(parts, "hc not answering")
	case working > 0:
		parts = append(parts, fmt.Sprintf("%d working hc terminal(s)", working))
	}

	return strings.Join(parts, " "), nil
}
