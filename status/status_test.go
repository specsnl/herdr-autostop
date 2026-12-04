package status_test

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/specsnl/herdr-autostop/status"
)

// The want lines are what the bash script's jq filter printed for the same
// values, so a reader written against the script reads these unchanged.
var golden = []struct {
	name string
	in   status.Status
	want string
}{
	{
		"off",
		status.Status{Version: 1, Mode: status.ModeOff, Now: 1800000000},
		`{"version":1,"mode":"off","hours":null,"activity":null,"deadline":null,"snoozed_until":null,"warned_at":null,"now":1800000000}`,
	},
	{
		"idle without activity",
		status.Status{Version: 1, Mode: status.ModeIdle, Hours: new(3), Deadline: new(int64(1800010800)), Now: 1800000000},
		`{"version":1,"mode":"idle","hours":3,"activity":null,"deadline":1800010800,"snoozed_until":null,"warned_at":null,"now":1800000000}`,
	},
	{
		"idle with activity",
		status.Status{
			Version: 1, Mode: status.ModeIdle, Hours: new(3),
			Activity: new("1 terminal session(s) 2 SSH session(s) without a terminal hc not answering"),
			Now:      1800000000,
		},
		`{"version":1,"mode":"idle","hours":3,"activity":"1 terminal session(s) 2 SSH session(s) without a terminal hc not answering","deadline":null,"snoozed_until":null,"warned_at":null,"now":1800000000}`,
	},
	{
		"after, snoozed and warned",
		status.Status{
			Version: 1, Mode: status.ModeAfter, Hours: new(8),
			Deadline: new(int64(1800025200)), SnoozedUntil: new(int64(1800018000)), WarnedAt: new(int64(1800010800)),
			Now: 1800000000,
		},
		`{"version":1,"mode":"after","hours":8,"activity":null,"deadline":1800025200,"snoozed_until":1800018000,"warned_at":1800010800,"now":1800000000}`,
	},
	{
		"escaping as jq does it",
		status.Status{
			Version: 1, Mode: status.ModeIdle, Hours: new(168), Activity: new(`a <b> & "c" \ é`),
			Deadline: new(int64(1)), SnoozedUntil: new(int64(2)), WarnedAt: new(int64(3)), Now: 4,
		},
		`{"version":1,"mode":"idle","hours":168,"activity":"a <b> & \"c\" \\ é","deadline":1,"snoozed_until":2,"warned_at":3,"now":4}`,
	},
}

func TestEncode_Golden(t *testing.T) {
	for _, tc := range golden {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := tc.in.Encode(&buf); err != nil {
				t.Fatal(err)
			}

			if got, want := buf.String(), tc.want+"\n"; got != want {
				t.Errorf("Encode wrote\n  %s\nwant\n  %s", got, want)
			}
		})
	}
}

func TestDecode_RoundTrip(t *testing.T) {
	for _, tc := range golden {
		t.Run(tc.name, func(t *testing.T) {
			got, err := status.Decode(strings.NewReader(tc.want))
			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, tc.in) {
				t.Errorf("Decode = %+v, want %+v", got, tc.in)
			}
		})
	}
}

// Later releases may add fields within version 1.
func TestDecode_IgnoresAddedFields(t *testing.T) {
	got, err := status.Decode(strings.NewReader(`{"version":1,"mode":"off","hours":null,"now":5,"later":true}`))
	if err != nil {
		t.Fatal(err)
	}

	if got.Mode != status.ModeOff || got.Now != 5 {
		t.Errorf("Decode = %+v", got)
	}
}

func TestDecode_RejectsOtherVersions(t *testing.T) {
	for _, in := range []string{`{"version":2,"mode":"off"}`, `{"mode":"off"}`} {
		if _, err := status.Decode(strings.NewReader(in)); !errors.Is(err, status.ErrVersion) {
			t.Errorf("Decode(%s) error = %v, want ErrVersion", in, err)
		}
	}
}

func TestDecode_RejectsNonJSON(t *testing.T) {
	if _, err := status.Decode(strings.NewReader("mode: off")); err == nil {
		t.Error("want an error, got none")
	}
}

func TestVersion(t *testing.T) {
	if status.Version != 1 {
		t.Errorf("Version = %d, want 1", status.Version)
	}
}
