// Package status is the contract of `herdr-autostop status --json`: one JSON
// object on one line, read by herdrctl and the Herdr mod.
//
// Fields may be added within a version. Renaming or removing one, or changing
// its meaning, raises Version. Times are epoch seconds.
package status

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Version is the contract version this package writes and reads.
const Version = 1

// Mode is how the machine powers itself off.
type Mode string

const (
	// ModeOff never powers off.
	ModeOff Mode = "off"
	// ModeIdle powers off after Hours without sessions or working hc terminals.
	ModeIdle Mode = "idle"
	// ModeAfter powers off Hours after boot.
	ModeAfter Mode = "after"
)

// ErrVersion is returned by Decode for an object of another contract version.
var ErrVersion = errors.New("unsupported status version")

// Status is what `herdr-autostop status --json` prints. The field order is the
// order on the wire.
type Status struct {
	// Version is the contract version, Version.
	Version int `json:"version"`
	// Mode is off, idle or after.
	Mode Mode `json:"mode"`
	// Hours is the limit in hours; nil when off.
	Hours *int `json:"hours"`
	// Activity is, in idle mode, what keeps the machine up, for display only;
	// nil when nothing does or the mode is not idle.
	Activity *string `json:"activity"`
	// Deadline is when the machine powers off, including a snooze and the 15
	// minutes a warning guarantees; nil when off or while activity holds it up.
	Deadline *int64 `json:"deadline"`
	// SnoozedUntil is the snooze, while it is in the future.
	SnoozedUntil *int64 `json:"snoozed_until"`
	// WarnedAt is when the power-off warning went out, since the last boot.
	WarnedAt *int64 `json:"warned_at"`
	// Now is the machine's clock, to compare the other times with.
	Now int64 `json:"now"`
}

// Encode writes s as one line of JSON, byte for byte what the original
// script's jq -c printed: no HTML escaping, a trailing newline.
func (s Status) Encode(w io.Writer) error {
	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(s); err != nil {
		return fmt.Errorf("encode status: %w", err)
	}

	_, err := w.Write(buf.Bytes())

	return err
}

// Decode reads one status object from r. Unknown fields are ignored, as later
// releases may add them; an object of another version fails with ErrVersion.
func Decode(r io.Reader) (Status, error) {
	var s Status

	if err := json.NewDecoder(r).Decode(&s); err != nil {
		return Status{}, fmt.Errorf("decode status: %w", err)
	}

	if s.Version != Version {
		return Status{}, fmt.Errorf("%w %d, want %d", ErrVersion, s.Version, Version)
	}

	return s, nil
}
