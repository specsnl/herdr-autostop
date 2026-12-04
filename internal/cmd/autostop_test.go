package cmd_test

// The tests of the bash script, roles/autostop/molecule/default/tests/
// test-herdr-autostop.sh in specsnl/specsops-ansible-collection, one Go test
// per bash test: test_status_without_config_is_off is
// TestStatusWithoutConfigIsOff. The fakes answer as the script's fakes on PATH
// did, and log their calls the same way, so the assertions read the same.
//
// The one difference: the bash fake of date printed epoch seconds where the
// script prints a time, so power-off times are asserted as HH:MM UTC here.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/specsnl/herdr-autostop/internal/autostop"
	"github.com/specsnl/herdr-autostop/internal/cmd"
	"github.com/specsnl/herdr-autostop/status"
)

const (
	h       = 3600
	t0      = 1800000000
	self    = "/usr/local/bin/herdr-autostop"
	devUser = "code"
)

// fake is a fresh machine: config absent, booted an hour before t0, nobody
// logged in. It is the clock, the uptime and every command.
type fake struct {
	t   *testing.T
	dir string

	now    int64
	uptime int64
	who    string
	ps     string
	hcLs   string
	core   bool
	hcFail bool

	calls  []string
	stdout string
	stderr string
	rc     int
}

func setup(t *testing.T) *fake {
	t.Helper()

	dir := t.TempDir()
	for _, sub := range []string{"state", "etc"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	return &fake{t: t, dir: dir, now: t0, uptime: h, hcLs: `{"terminals":[]}`}
}

func (f *fake) Now() time.Time { return time.Unix(f.now, 0).UTC() }

func (f *fake) Seconds() (int64, error) { return f.uptime, nil }

var errFake = errors.New("exit status 1")

func (f *fake) Run(_ context.Context, c autostop.Command) error {
	f.calls = append(f.calls, c.String())

	answer := func(s string) error {
		if c.Stdout != nil {
			_, _ = io.WriteString(c.Stdout, s)
		}

		return nil
	}

	switch c.Name {
	case "who":
		return answer(f.who)
	case "ps":
		return answer(f.ps)
	case "pgrep":
		if !f.core {
			return errFake
		}

		return nil
	case "hc":
		if len(c.Args) > 0 && c.Args[0] == "ls" {
			if f.hcFail {
				return errFake
			}

			return answer(f.hcLs)
		}

		return nil
	case "wall", "systemctl":
		return nil
	case "runuser":
		return errFake
	}

	f.t.Fatalf("unexpected command %s", c)

	return nil
}

func (f *fake) Exec(name string, args ...string) error {
	f.calls = append(f.calls, autostop.Command{Name: name, Args: args}.String())

	return nil
}

func (f *fake) confPath() string { return filepath.Join(f.dir, "etc", "herdr-autostop.conf") }

func (f *fake) statePath(name string) string { return filepath.Join(f.dir, "state", name) }

// clock moves the time and the uptime on by d seconds.
func (f *fake) clock(d int64) {
	f.now += d
	f.uptime += d
}

// run executes herdr-autostop as main does, as the dev user.
func (f *fake) run(args ...string) {
	f.calls = nil

	var stdout, stderr bytes.Buffer

	root := cmd.NewRootCmd(&autostop.Machine{
		ConfPath: f.confPath(),
		StateDir: filepath.Join(f.dir, "state"),
		DevUser:  devUser,
		User:     devUser,
		Self:     self,
		Clock:    f,
		Uptime:   f,
		Runner:   f,
	})
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(args)

	err := root.Execute()
	if err != nil && err.Error() != "" {
		fmt.Fprintln(&stderr, "herdr-autostop:", err)
	}

	f.stdout, f.stderr, f.rc = stdout.String(), stderr.String(), cmd.ExitCode(err)
}

func (f *fake) fail(format string, args ...any) {
	f.t.Helper()
	f.t.Errorf("%s\n    output: %s\n    stderr: %s\n    calls:  %s", fmt.Sprintf(format, args...),
		strings.ReplaceAll(f.stdout, "\n", "|"), strings.ReplaceAll(f.stderr, "\n", "|"), strings.Join(f.calls, "|"))
}

func anyLine(lines []string, re string) bool {
	return slices.ContainsFunc(lines, regexp.MustCompile(re).MatchString)
}

func (f *fake) assertRC(want int) {
	f.t.Helper()

	if f.rc != want {
		f.fail("exit code %d, expected %d", f.rc, want)
	}
}

func (f *fake) assertOut(re string) {
	f.t.Helper()

	if !anyLine(strings.Split(f.stdout, "\n"), re) {
		f.fail("output lacks /%s/", re)
	}
}

func (f *fake) assertCalled(re string) {
	f.t.Helper()

	if !anyLine(f.calls, re) {
		f.fail("no call matching /%s/", re)
	}
}

func (f *fake) assertNotCalled(re string) {
	f.t.Helper()

	if anyLine(f.calls, re) {
		f.fail("unexpected call matching /%s/", re)
	}
}

func (f *fake) assertState(name string, want int64) {
	f.t.Helper()

	data, _ := os.ReadFile(f.statePath(name))
	if got := strings.TrimRight(string(data), "\n"); got != strconv.FormatInt(want, 10) {
		f.fail("state %s is '%s', expected '%d'", name, got, want)
	}
}

func (f *fake) assertNoState(name string) {
	f.t.Helper()

	if _, err := os.Stat(f.statePath(name)); err == nil {
		f.fail("state %s exists", name)
	}
}

func (f *fake) assertConf(line string) {
	f.t.Helper()

	data, _ := os.ReadFile(f.confPath())
	if !anyLine(strings.Split(string(data), "\n"), "^"+regexp.QuoteMeta(line)+"$") {
		f.fail("config lacks '%s'", line)
	}
}

// json returns stdout, which must be exactly one status object on one line.
func (f *fake) json() status.Status {
	f.t.Helper()

	if strings.Count(f.stdout, "\n") != 1 || !strings.HasSuffix(f.stdout, "\n") {
		f.fail("stdout is not one line")
	}

	s, err := status.Decode(strings.NewReader(f.stdout))
	if err != nil {
		f.fail("stdout is not a status object: %v", err)
	}

	return s
}

// assertJSONLine is the bash `. == {...}`, made byte for byte.
func (f *fake) assertJSONLine(want string) {
	f.t.Helper()
	f.json()

	if f.stdout != want+"\n" {
		f.fail("JSON is not\n      %s", want)
	}
}

func (f *fake) conf(mode string, hours int) {
	f.t.Helper()
	f.writeFile(f.confPath(), fmt.Sprintf("mode=%s\nhours=%d\n", mode, hours))
}

func (f *fake) state(name string, v int64) {
	f.t.Helper()
	f.writeFile(f.statePath(name), strconv.FormatInt(v, 10)+"\n")
}

func (f *fake) writeFile(path, content string) {
	f.t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// chmod sets the mode of the given dirs under the case, and restores it after
// the test so its temp dir can be removed.
func (f *fake) chmod(mode os.FileMode, dirs ...string) {
	f.t.Helper()

	for _, d := range dirs {
		path := filepath.Join(f.dir, d)
		if err := os.Chmod(path, mode); err != nil {
			f.t.Fatal(err)
		}

		f.t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
	}
}

func (f *fake) poweredOff() {
	f.t.Helper()
	f.assertCalled(`^systemctl poweroff`)
}

func (f *fake) notPoweredOff() {
	f.t.Helper()
	f.assertNotCalled(`^systemctl`)
}

// at is the time the script shows for t, in the fake clock's UTC.
func at(t int64) string { return regexp.QuoteMeta(time.Unix(t, 0).UTC().Format("15:04 MST")) }

func is(p *int64, want int64) bool { return p != nil && *p == want }

const tty = "code     pts/0        2027-01-15 08:00 (192.0.2.1)\n"

func TestStatusWithoutConfigIsOff(t *testing.T) {
	f := setup(t)
	f.run("status")
	f.assertRC(0)
	f.assertOut(`^mode: +off`)
}

func TestEnableIdleWritesConfigAndStartsTheClock(t *testing.T) {
	f := setup(t)
	f.run("enable", "--idle", "2h")
	f.assertRC(0)
	f.assertConf("mode=idle")
	f.assertConf("hours=2")
	f.assertState("last-active", t0)
	f.assertOut(`idle 2h`)
}

func TestEnableAfterAcceptsBareHours(t *testing.T) {
	f := setup(t)
	f.run("enable", "--after", "8")
	f.assertRC(0)
	f.assertConf("mode=after")
	f.assertConf("hours=8")
}

func TestEnableRejectsBadInput(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)

	for _, args := range []string{"--idle 0h", "--idle 169h", "--idle abc", "--idle -1h", "--sometimes 2h", "--idle", "--idle 2h extra"} {
		f.run(append([]string{"enable"}, strings.Fields(args)...)...)
		f.assertRC(2)
	}

	f.assertConf("mode=idle")
	f.assertConf("hours=3")
}

func TestDisableKeepsTheHours(t *testing.T) {
	f := setup(t)
	f.conf("idle", 5)
	f.run("disable")
	f.assertRC(0)
	f.assertConf("mode=off")
	f.assertConf("hours=5")
}

func TestOffNeverPowersOff(t *testing.T) {
	f := setup(t)
	f.conf("off", 3)
	f.state("last-active", t0-100*h)
	f.clock(100 * h)
	f.run("check")
	f.assertRC(0)
	f.notPoweredOff()
	f.assertNotCalled(`^wall`)
}

func TestBrokenConfigCountsAsOff(t *testing.T) {
	f := setup(t)
	f.writeFile(f.confPath(), "mode=sometimes\nhours=1\n")
	f.clock(10 * h)
	f.run("check")
	f.assertRC(0)
	f.notPoweredOff()
	f.run("status")
	f.assertOut(`^mode: +off`)
}

func TestIdleFirstCheckStartsTheClock(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.run("check")
	f.assertRC(0)
	f.assertState("last-active", t0)
	f.notPoweredOff()
	f.assertNotCalled(`^wall`)
}

func TestIdleQuietBeforeTheWarningWindow(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.clock(2*h + 44*60)
	f.run("check")
	f.assertNotCalled(`^wall`)
	f.notPoweredOff()
}

func TestIdleWarnsFifteenMinutesAhead(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.core = true
	f.clock(2*h + 45*60)
	f.run("check")
	f.assertCalled(`^wall herdr-autostop: this machine powers off at`)
	f.assertCalled(`^hc run --bg .*--name herdr-autostop`)
	f.assertState("warned-at", t0+2*h+45*60)
	f.notPoweredOff()
}

func TestIdlePowersOffAfterTheWarning(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.clock(2*h + 45*60)
	f.run("check")
	f.clock(10 * 60)
	f.run("check")
	f.notPoweredOff()
	f.clock(5 * 60)
	f.run("check")
	f.poweredOff()
	f.assertNoState("warned-at")
}

func TestLateCheckWarnsBeforePoweringOff(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.clock(5 * h)
	f.run("check")
	f.assertCalled(`^wall`)
	f.notPoweredOff()
	f.clock(15 * 60)
	f.run("check")
	f.poweredOff()
}

func TestTtySessionIsActivity(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.state("warned-at", t0)
	f.who = "code     pts/0        2027-01-15 08:00 (mosh [1234])\n"
	f.clock(5 * h)
	f.run("check")
	f.notPoweredOff()
	f.assertState("last-active", t0+5*h)
	f.assertNoState("warned-at")
}

func TestSSHWithoutATerminalIsActivity(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.ps = `    1     0 /sbin/init
  500     1 sshd: /usr/sbin/sshd -D [listener] 0 of 10-100 startups
  700   500 sshd-session: code [priv]
  701   700 sshd-session: code@notty
  702   701 bash
  703   702 /home/code/.vscode-server/bin/abc/node server.js
`
	f.clock(5 * h)
	f.run("check")
	f.notPoweredOff()
	f.assertState("last-active", t0+5*h)
}

func TestHcConnectionFromAnotherMachineIsNotActivity(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.ps = `    1     0 /sbin/init
  500     1 sshd: /usr/sbin/sshd -D [listener] 0 of 10-100 startups
  800   500 sshd-session: code [priv]
  801   800 sshd-session: code@notty
  802   801 /usr/local/bin/herdr-core connect
  900   500 sshd-session: code [priv]
`
	f.clock(3 * h)
	f.run("check")
	f.assertCalled(`^wall`)
	f.assertState("last-active", t0)
}

func TestWorkingHcTerminalIsActivity(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.core = true
	f.hcLs = `{"terminals":[{"address":"t1","status":"idle"},{"address":"t2","status":"working"}]}`
	f.clock(5 * h)
	f.run("check")
	f.assertCalled(`^hc ls --json`)
	f.notPoweredOff()
	f.assertState("last-active", t0+5*h)
}

func TestIdleRemoteAndOwnTerminalsAreNotActivity(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.core = true
	f.hcLs = `{"terminals":[{"address":"t1","status":"idle"},{"address":"t2","status":"done"},{"address":"t3"},
    {"address":"box/t4","status":"working"},{"address":"t5","name":"herdr-autostop","status":"working"}]}`
	f.clock(3 * h)
	f.run("check")
	f.assertCalled(`^wall`)
	f.assertState("last-active", t0)
}

func TestHcNotAnsweringIsActivity(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.core, f.hcFail = true, true
	f.clock(5 * h)
	f.run("check")
	f.notPoweredOff()
	f.assertNotCalled(`^wall`)
	f.assertState("last-active", t0+5*h)
}

func TestNoCoreMeansHcIsNotAsked(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.clock(3 * h)
	f.run("check")
	f.assertNotCalled(`^hc `)
	f.assertCalled(`^wall`)
}

func TestSnoozePutsThePowerOffBack(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.clock(2*h + 50*60)
	f.run("check")
	f.assertCalled(`^wall`)
	f.run("snooze", "1h")
	f.assertRC(0)
	f.assertState("snooze-until", t0+3*h+50*60)
	f.assertNoState("warned-at")
	f.clock(20 * 60)
	f.run("check")
	f.notPoweredOff()
	f.assertNotCalled(`^wall`)
	f.clock(30 * 60)
	f.run("check")
	f.assertCalled(`^wall`)
	f.clock(15 * 60)
	f.run("check")
	f.poweredOff()
}

func TestSnoozeRejectsBadHours(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.run("snooze", "0h")
	f.assertRC(2)
	f.assertNoState("snooze-until")
}

func TestAfterCountsFromBootRegardlessOfActivity(t *testing.T) {
	f := setup(t)
	f.conf("after", 8)
	f.who = tty
	// Booted an hour before t0: the deadline is t0 + 7h.
	f.clock(6*h + 44*60)
	f.run("check")
	f.assertNotCalled(`^wall`)
	f.clock(60)
	f.run("check")
	f.assertCalled(`^wall`)
	f.clock(15 * 60)
	f.run("check")
	f.poweredOff()
}

func TestActivityFromBeforeTheBootIsIgnored(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	// Last active two days ago, then powered off; booted an hour ago.
	f.state("last-active", t0-48*h)
	f.run("check")
	f.assertNotCalled(`^wall`)
	f.notPoweredOff()
	f.run("status")
	f.assertOut("power-off: " + at(t0-h+3*h))
}

func TestWarningFromBeforeTheBootIsIgnored(t *testing.T) {
	f := setup(t)
	f.conf("after", 2)
	f.state("warned-at", t0-48*h)
	// Deadline is t0 + 1h; a stale warning must not skip the fresh one.
	f.clock(h)
	f.run("check")
	f.notPoweredOff()
	f.assertCalled(`^wall`)
}

func TestStatusShowsActivityAndDeadline(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.run("status")
	f.assertRC(0)
	f.assertOut(`^mode: +idle 3h`)
	f.assertOut(`^activity: none`)
	f.assertOut("^power-off: " + at(t0+3*h))
	f.who = tty
	f.run("status")
	f.assertOut(`^activity: 1 terminal session`)
}

func TestWriteWithoutPermissionRerunsThroughSudo(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.chmod(0o555, "state")
	f.run("enable", "--after", "4h")
	f.assertCalled("^sudo -- " + self + " enable --after 4h")
	f.assertConf("mode=idle")
	f.run("status")
	f.assertNotCalled(`^sudo`)
}

func TestJSONOff(t *testing.T) {
	f := setup(t)
	f.conf("off", 5)
	f.state("warned-at", t0-100)
	f.run("status", "--json")
	f.assertRC(0)
	f.assertJSONLine(`{"version":1,"mode":"off","hours":null,"activity":null,"deadline":null,"snoozed_until":null,"warned_at":null,"now":1800000000}`)
}

func TestJSONWithoutConfigIsOff(t *testing.T) {
	f := setup(t)
	f.run("status", "--json")
	f.assertRC(0)

	if s := f.json(); s.Mode != status.ModeOff || s.Hours != nil || s.Deadline != nil {
		f.fail("JSON does not satisfy: .mode == \"off\" and .hours == null and .deadline == null")
	}
}

func TestJSONBrokenConfigIsOffWithCleanStdout(t *testing.T) {
	f := setup(t)
	f.writeFile(f.confPath(), "mode=sometimes\nhours=1\n")
	f.run("status", "--json")
	f.assertRC(0)

	if s := f.json(); s.Mode != status.ModeOff {
		f.fail(`JSON does not satisfy: .mode == "off"`)
	}

	if !strings.Contains(f.stderr, "ignoring") {
		f.fail("no warning on stderr")
	}
}

func TestJSONIdleWithoutActivity(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.run("status", "--json")
	f.assertRC(0)
	f.assertJSONLine(`{"version":1,"mode":"idle","hours":3,"activity":null,"deadline":1800010800,"snoozed_until":null,"warned_at":null,"now":1800000000}`)
}

func TestJSONIdleWithActivity(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.who = tty
	f.core = true
	f.hcLs = `{"terminals":[{"address":"t1","status":"working"}]}`
	f.run("status", "--json")
	f.assertRC(0)

	s := f.json()
	if s.Mode != status.ModeIdle || s.Deadline != nil || s.Activity == nil ||
		!strings.Contains(*s.Activity, "1 terminal session") || !strings.Contains(*s.Activity, "1 working hc terminal") {
		f.fail(`JSON does not satisfy: .mode == "idle" and .deadline == null and (.activity | test("1 terminal session")) and (.activity | test("1 working hc terminal"))`)
	}
}

func TestJSONIdleSnoozed(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.state("snooze-until", t0+5*h)
	f.run("status", "--json")
	f.assertRC(0)

	if s := f.json(); !is(s.SnoozedUntil, t0+5*h) || !is(s.Deadline, t0+5*h) || s.WarnedAt != nil {
		f.fail("JSON does not satisfy: .snoozed_until == %d and .deadline == %d and .warned_at == null", t0+5*h, t0+5*h)
	}
}

func TestJSONPastSnoozeIsNull(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.state("snooze-until", t0-60)
	f.run("status", "--json")

	if s := f.json(); s.SnoozedUntil != nil || !is(s.Deadline, t0+3*h) {
		f.fail("JSON does not satisfy: .snoozed_until == null and .deadline == %d", t0+3*h)
	}
}

func TestJSONIdleWarned(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.clock(3 * h)
	f.run("check")
	f.assertCalled(`^wall`)

	warned := int64(t0 + 3*h)

	f.run("status", "--json")
	f.assertRC(0)

	if s := f.json(); !is(s.WarnedAt, warned) || !is(s.Deadline, warned+900) || s.Now != warned {
		f.fail("JSON does not satisfy: .warned_at == %d and .deadline == %d and .now == %d", warned, warned+900, warned)
	}
}

func TestJSONWarningFromBeforeTheBootIsNull(t *testing.T) {
	f := setup(t)
	f.conf("after", 8)
	f.state("warned-at", t0-48*h)
	f.run("status", "--json")

	if s := f.json(); s.WarnedAt != nil {
		f.fail("JSON does not satisfy: .warned_at == null")
	}
}

func TestJSONAfterIgnoresActivity(t *testing.T) {
	f := setup(t)
	f.conf("after", 8)
	f.who = tty
	f.run("status", "--json")
	f.assertRC(0)
	// Booted an hour before t0.
	f.assertJSONLine(`{"version":1,"mode":"after","hours":8,"activity":null,"deadline":1800025200,"snoozed_until":null,"warned_at":null,"now":1800000000}`)
}

func TestJSONActivityDoesNotEchoWhoOutput(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	// A count, never the login lines themselves, so nothing from who reaches the JSON.
	f.who = "a \"quoted\" \\ line\n"
	f.run("status", "--json")
	f.assertRC(0)

	if s := f.json(); s.Activity == nil || *s.Activity != "1 terminal session(s)" {
		f.fail(`JSON does not satisfy: .activity == "1 terminal session(s)"`)
	}
}

func TestJSONNeedsNoWriteAccess(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.chmod(0o555, "state", "etc")
	f.run("status", "--json")
	f.assertRC(0)
	f.assertNotCalled(`^sudo`)

	if s := f.json(); s.Mode != status.ModeIdle {
		f.fail(`JSON does not satisfy: .mode == "idle"`)
	}
}

func TestStatusRejectsUnknownArguments(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.run("status", "--yaml")
	f.assertRC(2)
	f.run("status", "--json", "extra")
	f.assertRC(2)
}

// Beyond the bash suite.

// A late check warns; the next one, 5 minutes on, is past the deadline but
// must still wait until the warning is 15 minutes old.
func TestPowerOffWaitsForAWarningFifteenMinutesOld(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)
	f.state("last-active", t0)
	f.clock(5 * h)
	f.run("check")
	f.assertCalled(`^wall`)
	f.assertOut(`^herdr-autostop: warned, powering off at ` + at(t0+5*h+900) + `$`)
	f.clock(5 * 60)
	f.run("check")
	f.notPoweredOff()
	f.clock(10 * 60)
	f.run("check")
	f.assertOut(`^herdr-autostop: powering off \(idle 3h\)$`)
	f.poweredOff()
	f.assertNoState("snooze-until")
}

func TestStatusTextLineByLine(t *testing.T) {
	f := setup(t)
	f.conf("after", 8)
	f.state("snooze-until", t0+8*h)
	f.state("warned-at", t0+8*h-60)
	f.clock(8*h - 60)
	f.run("status")

	want := "mode:     after 8h (8 hours after boot)\n" +
		"snoozed:  until 16:00 UTC\n" +
		"power-off: 16:14 UTC (warned)\n"
	if f.stdout != want {
		f.fail("status is not\n%s", want)
	}

	f.conf("idle", 3)
	f.who = tty
	f.run("status")

	want = "mode:     idle 3h (after 3 hours without sessions or working hc terminals)\n" +
		"activity: 1 terminal session(s)\n" +
		"power-off: not while active, then 3h later\n"
	if f.stdout != want {
		f.fail("status is not\n%s", want)
	}

	f.conf("off", 3)
	f.run("status")

	if f.stdout != "mode:     off (never powers off)\n" {
		f.fail("status is not the off line")
	}
}

func TestSnoozeDefaultsToAnHour(t *testing.T) {
	f := setup(t)
	f.conf("idle", 3)

	for _, args := range [][]string{{"snooze"}, {"snooze", ""}} {
		f.run(args...)
		f.assertRC(0)
		f.assertState("snooze-until", t0+h)
	}

	f.run("snooze", "1h", "2h")
	f.assertRC(2)
}

func TestUsageErrorsNameTheCommand(t *testing.T) {
	f := setup(t)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"status", "--yaml"}, "herdr-autostop: usage: herdr-autostop status [--json]\n"},
		{[]string{"enable", "--idle"}, "herdr-autostop: usage: herdr-autostop enable --idle <N>h | --after <N>h\n"},
		{[]string{"enable", "--idle", "0h"}, "herdr-autostop: hours must be a whole number from 1 to 168, like 3h\n"},
		{[]string{"disable", "now"}, "herdr-autostop: usage: herdr-autostop disable\n"},
		{[]string{"snooze", "0h"}, "herdr-autostop: hours must be a whole number from 1 to 168, like 1h\n"},
	} {
		f.run(tc.args...)
		f.assertRC(2)

		if f.stderr != tc.want || f.stdout != "" {
			f.fail("%q: want only %q on stderr", tc.args, tc.want)
		}
	}
}
