package hid

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

var sendInputProc = user32DLL.NewProc("SendInput")

func openWindowsInput(tapDelay time.Duration) (*WindowsClient, error) {
	if err := sendInputProc.Find(); err != nil {
		return nil, err
	}
	return &WindowsClient{tapDelay: tapDelay, send: sendWindowsInputs}, nil
}

func sendWindowsInputs(inputs []windowsInput) (int, error) {
	count, _, err := sendInputProc.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	if count == uintptr(len(inputs)) {
		return int(count), nil
	}
	if err == syscall.Errno(0) {
		err = errors.New("Windows rejected the input")
	}
	return int(count), err
}

func moveWindowsPointer(ctx context.Context, x, y int, send func([]windowsInput) (int, error)) error {
	restoreDPI := usePhysicalScreenCoordinates()
	defer restoreDPI()
	desktop, err := readVirtualDesktop(systemMetric)
	if err != nil {
		return err
	}
	if x < desktop.left || y < desktop.top || x >= desktop.left+desktop.width || y >= desktop.top+desktop.height {
		return fmt.Errorf("hid: target (%d, %d) is outside the Windows desktop", x, y)
	}
	currentX, currentY, err := cursorPosition()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if x == currentX && y == currentY {
		return nil
	}
	input := mouseEvent(mouseMove|mouseAbsolute|mouseVirtualDesktop|mouseNoCoalesce, 0)
	input.mouse.x = normalizeWindowsPixel(x-desktop.left, desktop.width)
	input.mouse.y = normalizeWindowsPixel(y-desktop.top, desktop.height)
	move := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := send([]windowsInput{input})
		return err
	}
	if err := move(); err != nil {
		return err
	}
	reassert := func() error {
		// Only resend the same movement. ClickPrepared still verifies the
		// cursor before sending a button event.
		return reassertWindowsPointer(desktop, systemMetric, move)
	}
	return waitForCursorTarget(ctx, "Windows", x, y, time.Now().Add(absolutePointerSettleTimeout), reassert, true)
}

func reassertWindowsPointer(desktop virtualDesktop, metric func(int) int, move func() error) error {
	currentDesktop, err := readVirtualDesktop(metric)
	if err != nil {
		return err
	}
	if desktop != currentDesktop {
		return errors.New("hid: Windows desktop bounds changed during cursor movement")
	}
	return move()
}

func normalizeWindowsPixel(offset, span int) int32 {
	// Target the center of the pixel's interval in the 16-bit unit square.
	return int32((int64(offset)*65536 + 32768) / int64(span))
}
