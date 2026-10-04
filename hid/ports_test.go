package hid

import (
	"errors"
	"strings"
	"testing"
)

func TestResolvePort(t *testing.T) {
	failure := errors.New("enumeration failed")
	board := Port{Name: "COM3", VID: LogitechVendorID, PID: LogitechProductID, SerialNumber: "board-1"}
	for _, test := range []struct {
		name, requested string
		ports           []Port
		findErr         error
		want            Port
		wantErr         string
		wantFinds       int
	}{
		{name: "renumbered board", ports: []Port{board}, want: board, wantFinds: 1},
		{name: "whitespace enables discovery", requested: " \t ", ports: []Port{board}, want: board, wantFinds: 1},
		{name: "explicit override", requested: " COM9 ", ports: []Port{board}, want: Port{Name: "COM9"}},
		{name: "explicit override bypasses enumeration failure", requested: "COM9", findErr: failure, want: Port{Name: "COM9"}},
		{name: "no board", wantErr: "found 0 (none)", wantFinds: 1},
		{name: "multiple boards", ports: []Port{board, {Name: "COM8"}}, wantErr: "found 2 (COM3, COM8)", wantFinds: 1},
		{name: "enumeration failure", findErr: failure, wantErr: failure.Error(), wantFinds: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			finds := 0
			got, err := resolvePort(test.requested, func() ([]Port, error) {
				finds++
				return test.ports, test.findErr
			})
			if finds != test.wantFinds || got != test.want {
				t.Fatalf("port=%+v finds=%d, want %+v finds=%d", got, finds, test.want, test.wantFinds)
			}
			if test.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error=%v, want %q", err, test.wantErr)
			}
			if test.findErr != nil && test.wantFinds > 0 && !errors.Is(err, test.findErr) {
				t.Fatalf("enumeration error lost: %v", err)
			}
			if test.wantErr != "" && test.findErr == nil && !strings.Contains(err.Error(), "-port COMx") {
				t.Fatalf("missing explicit-port guidance: %v", err)
			}
		})
	}
}

func TestResolvePortRediscoversAfterRenumbering(t *testing.T) {
	names := []string{"COM10", "COM3"}
	finds := 0
	find := func() ([]Port, error) {
		port := Port{Name: names[finds]}
		finds++
		return []Port{port}, nil
	}
	for _, want := range names {
		port, err := resolvePort("", find)
		if err != nil || port.Name != want {
			t.Fatalf("port=%+v err=%v, want %s", port, err, want)
		}
	}
}
