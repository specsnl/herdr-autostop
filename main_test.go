package main

import (
	"bytes"
	"errors"
	"testing"

	"github.com/specsnl/herdr-autostop/internal/autostop"
)

func TestReport(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.New("boom"), "herdr-autostop: boom\n"},
		{autostop.UsageError("usage: herdr-autostop disable"), "herdr-autostop: usage: herdr-autostop disable\n"},
		{autostop.UsageError(""), ""},
	} {
		var buf bytes.Buffer

		report(&buf, tc.err)

		if got := buf.String(); got != tc.want {
			t.Errorf("report(%q) wrote %q, want %q", tc.err, got, tc.want)
		}
	}
}
