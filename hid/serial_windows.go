//go:build windows

package hid

import (
	"context"
	"fmt"
	"io"

	"go.bug.st/serial"
)

// Open opens a Windows COM port at 115200 baud and verifies that compatible
// firmware is responding. Native USB CDC ignores the nominal baud rate, but a
// conventional value keeps diagnostics predictable. An empty or whitespace-only
// portName discovers exactly one matching USB CDC port through ResolvePort.
func Open(ctx context.Context, portName string, options ...Option) (*Client, error) {
	return openPort(ctx, portName, FindPorts, func(name string) (io.ReadWriteCloser, error) {
		return serial.Open(name, &serial.Mode{BaudRate: 115200})
	}, options...)
}

func openPort(ctx context.Context, requested string, find func() ([]Port, error), open func(string) (io.ReadWriteCloser, error), options ...Option) (*Client, error) {
	if ctx == nil {
		return nil, fmt.Errorf("hid: context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	selected, err := resolvePort(requested, find)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	portName := selected.Name
	port, err := open(portName)
	if err != nil {
		return nil, fmt.Errorf("hid: open %s: %w", portName, err)
	}
	client, err := NewClient(port, options...)
	if err != nil {
		_ = port.Close()
		return nil, err
	}
	if _, err := client.Info(ctx); err != nil {
		_ = client.shutdown()
		return nil, fmt.Errorf("hid: handshake on %s: %w", portName, err)
	}
	return client, nil
}
