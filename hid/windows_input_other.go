//go:build !windows

package hid

import (
	"context"
	"time"
)

func openWindowsInput(time.Duration) (*WindowsClient, error) {
	return nil, ErrUnsupported
}

func moveWindowsPointer(context.Context, int, int, func([]windowsInput) (int, error)) error {
	return ErrUnsupported
}
