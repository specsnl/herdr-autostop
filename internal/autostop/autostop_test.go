package autostop

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/specsnl/herdr-autostop/status"
)

// The behaviour is tested through the command tree in internal/cmd, with the
// bash suite's cases. These cover the parsing the script did with grep, read,
// awk and jq, on input that suite never gave it.

func TestParseHours(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
		ok   bool
	}{
		{"3", 3, true},
		{"3h", 3, true},
		{"1h", 1, true},
		{"168h", 168, true},
		{"007h", 7, true},
		{"0h", 0, false},
		{"169", 0, false},
		{"", 0, false},
		{"h", 0, false},
		{"3hh", 0, false},
		{"-1h", 0, false},
		{"+3", 0, false},
		{" 3", 0, false},
		{"3.5h", 0, false},
		{"99999999999999999999999", 0, false},
	} {
		got, ok := ParseHours(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseHours(%q) = %d, %v, want %d, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// As `IFS='=' read -r key value`, checked against bash 5, then without spaces.
func TestSplitAssignment(t *testing.T) {
	for _, tc := range []struct{ in, key, value string }{
		{"mode=idle", "mode", "idle"},
		{"  mode = idle ", "mode", "idle"},
		{"mode=idle=", "mode", "idle"},
		{"mode=a==", "mode", "a=="},
		{"mode=a=b=", "mode", "a=b="},
		{"mode==a", "mode", "=a"},
		{"hours=\t3\r", "hours", "3"},
	} {
		key, value := splitAssignment(tc.in)
		if key != tc.key || value != tc.value {
			t.Errorf("splitAssignment(%q) = %q, %q, want %q, %q", tc.in, key, value, tc.key, tc.value)
		}
	}
}

func TestLoadConfig(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content *string
		want    Config
		warning string
	}{
		{"missing is off, silently", nil, Config{status.ModeOff, 3}, ""},
		{"empty is off, with a warning", new(""), Config{status.ModeOff, 3}, "mode '' is not off, idle or after"},
		{"off keeps the default hours", new("mode=off\nhours=5\n"), Config{status.ModeOff, 3}, ""},
		{"spaces and comments", new("# mode=after\n  mode = idle\n\thours =2h\n"), Config{status.ModeIdle, 2}, ""},
		{"the last line wins", new("mode=after\nhours=4\nmode=idle\n"), Config{status.ModeIdle, 4}, ""},
		{"no final newline", new("mode=after\nhours=4"), Config{status.ModeAfter, 4}, ""},
		{"other keys are ignored", new("modes=after\nmode=idle\nhours=4\nhour=9\n"), Config{status.ModeIdle, 4}, ""},
		{"bad hours are off", new("mode=idle\nhours=0\n"), Config{status.ModeOff, 3}, "hours '0' is not 1-168"},
		{"missing hours are off", new("mode=after\n"), Config{status.ModeOff, 3}, "hours '' is not 1-168"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer

			m := &Machine{ConfPath: filepath.Join(t.TempDir(), "herdr-autostop.conf"), Stderr: &stderr}
			if tc.content != nil {
				if err := os.WriteFile(m.ConfPath, []byte(*tc.content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			if got := m.loadConfig(); got != tc.want {
				t.Errorf("loadConfig = %+v, want %+v", got, tc.want)
			}

			if tc.warning == "" && stderr.Len() > 0 || !strings.Contains(stderr.String(), tc.warning) {
				t.Errorf("stderr = %q, want %q", stderr.String(), tc.warning)
			}
		})
	}
}

func TestConfigRoundTrip(t *testing.T) {
	m := &Machine{ConfPath: filepath.Join(t.TempDir(), "herdr-autostop.conf"), Stderr: &bytes.Buffer{}}

	if err := m.writeConfig(status.ModeAfter, 8); err != nil {
		t.Fatal(err)
	}

	if got := m.loadConfig(); got != (Config{status.ModeAfter, 8}) {
		t.Errorf("loadConfig = %+v after writing after 8", got)
	}

	info, err := os.Stat(m.ConfPath)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o644 {
		t.Errorf("config mode = %v, want 0644", info.Mode().Perm())
	}
}

func TestReadState(t *testing.T) {
	m := &Machine{StateDir: t.TempDir()}

	for _, tc := range []struct {
		content string
		want    int64
		ok      bool
	}{
		{"1800000000\n", 1800000000, true},
		{"1800000000\n\n", 1800000000, true},
		{"1800000000", 1800000000, true},
		{"", 0, false},
		{"\n", 0, false},
		{" 1800000000\n", 0, false},
		{"18e8\n", 0, false},
		{"-5\n", 0, false},
	} {
		if err := os.WriteFile(filepath.Join(m.StateDir, warnedAt), []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}

		if got, ok := m.readState(warnedAt); got != tc.want || ok != tc.ok {
			t.Errorf("readState(%q) = %d, %v, want %d, %v", tc.content, got, ok, tc.want, tc.ok)
		}
	}

	if _, ok := m.readState(lastActive); ok {
		t.Error("a missing state file reads as set")
	}
}

func TestCountNottySessions(t *testing.T) {
	for _, tc := range []struct {
		name string
		ps   string
		want int
	}{
		{"none", "    1     0 /sbin/init\n", 0},
		{"sshd before 9.8 names the session sshd", "  500     1 sshd: code@notty\n", 1},
		{"a pty is not notty", "  500     1 sshd-session: code@pts/0\n", 0},
		{"spaces in the args collapse", "  500     1 sshd-session:   code@notty\n", 1},
		{"two sessions", "  701   700 sshd-session: code@notty\n  801   800 sshd-session: code@notty\n", 2},
		{
			"herdr-core connect under a shell",
			"  801   800 sshd-session: code@notty\n  802   801 sh -c exec herdr-core\n  803   802 herdr-core connect\n",
			0,
		},
		{
			"herdr-core connect in one session only",
			"  701   700 sshd-session: code@notty\n  801   800 sshd-session: code@notty\n  802   801 /usr/local/bin/herdr-core connect\n",
			1,
		},
		{"herdr-core outside a session", "  802     1 herdr-core connect\n", 0},
		{"another command named like it", "  801   800 sshd-session: code@notty\n  802   801 my-herdr-core connect\n", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := countNottySessions(tc.ps); got != tc.want {
				t.Errorf("countNottySessions = %d, want %d", got, tc.want)
			}
		})
	}
}

// As the script's jq filter on the same output.
func TestCountWorking(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  string
		want int
		ok   bool
	}{
		{"no output", "", 0, true},
		{"no terminals", `{"terminals":[]}`, 0, true},
		{"null terminals", `{"terminals":null}`, 0, true},
		{"no terminals key", `{}`, 0, true},
		{"working ones", `{"terminals":[{"address":"t1","status":"working"},{"status":"working"},{"address":"t3","status":"idle"}]}`, 2, true},
		{"remote and own", `{"terminals":[{"address":"box/t1","status":"working"},{"address":"t2","name":"herdr-autostop","status":"working"}]}`, 0, true},
		{"not JSON", "hc: no core", 0, false},
		{"an array", `[]`, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := countWorking([]byte(tc.out))
			if got != tc.want || ok != tc.ok {
				t.Errorf("countWorking = %d, %v, want %d, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestUptimeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "uptime")

	for _, tc := range []struct {
		content string
		want    int64
		ok      bool
	}{
		{"3600.25 1000.00\n", 3600, true},
		{"42 7\n", 42, true},
		{"", 0, false},
		{"abc 1\n", 0, false},
	} {
		if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}

		got, err := UptimeFile(path).Seconds()
		if got != tc.want || (err == nil) != tc.ok {
			t.Errorf("Seconds(%q) = %d, %v, want %d, ok %v", tc.content, got, err, tc.want, tc.ok)
		}
	}

	if _, err := UptimeFile(filepath.Join(t.TempDir(), "missing")).Seconds(); err == nil {
		t.Error("a missing uptime file reads")
	}
}

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

// As `date -d @t '+%H:%M %Z'`, in the clock's zone.
func TestFmtTime(t *testing.T) {
	cet := time.FixedZone("CET", 3600)
	m := &Machine{Clock: fixedClock(time.Unix(0, 0).In(cet))}

	if got, want := m.fmtTime(1800000000), "09:00 CET"; got != want {
		t.Errorf("fmtTime = %q, want %q", got, want)
	}
}

func TestAsDevUser_SameUserRunsDirectly(t *testing.T) {
	m := &Machine{User: "code", DevUser: "code"}

	c, err := m.asDevUser("hc", "ls", "--json")
	if err != nil {
		t.Fatal(err)
	}

	if got := c.String(); got != "hc ls --json" {
		t.Errorf("command = %q, want hc ls --json", got)
	}
}
