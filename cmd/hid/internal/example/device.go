// Package example contains shared setup used by the runnable HID examples.
package example

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Prushka/Toolbox/automation"
	"github.com/Prushka/Toolbox/hid"
)

// ActivateWindowByTitle brings one visible, exact-title match to the
// foreground. Keeping activation in the input process avoids another process
// taking focus between activation and the first Arduino HID report.
func ActivateWindowByTitle(title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	if err := automation.SetDPIAware(); err != nil && !errors.Is(err, automation.ErrUnsupported) {
		return err
	}
	windows, err := automation.FindWindows(automation.WindowQuery{Title: title, VisibleOnly: true})
	if err != nil {
		return err
	}
	if len(windows) != 1 {
		return fmt.Errorf("expected one visible window titled %q, found %d", title, len(windows))
	}
	return windows[0].Activate()
}

// ResolvePort uses an explicit COM port or requires exactly one matching board.
func ResolvePort(requested string) (hid.Port, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		ports, err := hid.FindPorts()
		if err == nil {
			for _, port := range ports {
				if strings.EqualFold(port.Name, requested) {
					return port, nil
				}
			}
		}
		return hid.Port{Name: requested}, nil
	}
	return hid.ResolvePort("")
}

// Open resolves a port and performs the firmware handshake.
func Open(ctx context.Context, requested string, options ...hid.Option) (*hid.Client, hid.Port, error) {
	port, err := ResolvePort(requested)
	if err != nil {
		return nil, hid.Port{}, err
	}
	device, err := hid.Open(ctx, port.Name, options...)
	if err != nil {
		return nil, hid.Port{}, err
	}
	return device, port, nil
}

// Close releases input and closes the command port.
func Close(device *hid.Client) error {
	if device == nil {
		return nil
	}
	return device.Close()
}
