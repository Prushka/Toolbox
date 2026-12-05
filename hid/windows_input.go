package hid

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
	"unsafe"
)

const (
	inputMouse          = 0
	inputKeyboard       = 1
	keyExtended         = 0x0001
	keyRelease          = 0x0002
	keyScanCode         = 0x0008
	mouseMove           = 0x0001
	mouseWheel          = 0x0800
	mouseHWheel         = 0x1000
	mouseNoCoalesce     = 0x2000
	mouseVirtualDesktop = 0x4000
	mouseAbsolute       = 0x8000
)

// INPUT is aligned and sized by MOUSEINPUT, the largest union member.
type windowsInput struct {
	kind  uint32
	mouse windowsMouseInput
}

type windowsMouseInput struct {
	x, y, data  int32
	flags, time uint32
	extra       uintptr
}

type windowsKeyInput struct {
	virtualKey, scan uint16
	flags, time      uint32
	extra            uintptr
}

type windowsInputPair struct {
	down, up windowsInput
}

// WindowsClient sends keyboard and mouse input to the interactive Windows
// desktop. It uses physical US keyboard positions and tracks its own held
// inputs so ReleaseAll and Close can clean up without a hardware device.
type WindowsClient struct {
	mu       sync.Mutex
	tapDelay time.Duration
	send     func([]windowsInput) (int, error)
	held     []windowsInput // release events in press order
	closed   bool
	closeErr error
}

// OpenWindows creates a software input client. tapDelay is the time between
// button or key down and up in Click and Press. The caller owns foreground
// targeting. OpenWindows returns ErrUnsupported outside Windows.
func OpenWindows(tapDelay time.Duration) (*WindowsClient, error) {
	if tapDelay < 0 {
		return nil, errors.New("hid: negative Windows input tap delay")
	}
	return openWindowsInput(tapDelay)
}

func (c *WindowsClient) command(ctx context.Context, action func() error) error {
	if ctx == nil {
		return errors.New("hid: context is nil")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return action()
}

func (c *WindowsClient) dispatch(inputs []windowsInput) (int, error) {
	if len(inputs) == 0 {
		return 0, nil
	}
	count, err := c.send(inputs)
	if count != len(inputs) {
		return count, fmt.Errorf("hid: SendInput sent %d of %d events: %w", count, len(inputs), err)
	}
	return count, nil
}

func (c *WindowsClient) down(ctx context.Context, pairs []windowsInputPair) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	inputs := make([]windowsInput, 0, len(pairs))
	for _, pair := range pairs {
		inputs = append(inputs, pair.down)
	}
	count, err := c.dispatch(inputs)
	for _, pair := range pairs[:count] {
		if !slices.Contains(c.held, pair.up) {
			c.held = append(c.held, pair.up)
		}
	}
	return err
}

func (c *WindowsClient) up(ctx context.Context, inputs []windowsInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	count, err := c.dispatch(inputs)
	for _, input := range inputs[:count] {
		if index := slices.Index(c.held, input); index >= 0 {
			c.held = slices.Delete(c.held, index, index+1)
		}
	}
	return err
}

func (c *WindowsClient) change(ctx context.Context, pairs []windowsInputPair, release bool) error {
	if !release {
		return c.down(ctx, pairs)
	}
	inputs := make([]windowsInput, 0, len(pairs))
	for _, pair := range pairs {
		if slices.Contains(c.held, pair.up) {
			inputs = append(inputs, pair.up)
		}
	}
	return c.up(ctx, inputs)
}

func (c *WindowsClient) tap(ctx context.Context, pairs []windowsInputPair) error {
	// A tap must not release inputs that were already held before it began.
	inputs := make([]windowsInput, 0, len(pairs))
	for i := len(pairs) - 1; i >= 0; i-- {
		if !slices.Contains(c.held, pairs[i].up) {
			inputs = append(inputs, pairs[i].up)
		}
	}
	err := c.down(ctx, pairs)
	if err == nil {
		err = waitContext(ctx, c.tapDelay)
	}
	inputs = slices.DeleteFunc(inputs, func(input windowsInput) bool { return !slices.Contains(c.held, input) })
	return errors.Join(err, c.up(context.WithoutCancel(ctx), inputs))
}

// Press taps one or more keys, releasing them in reverse order.
func (c *WindowsClient) Press(ctx context.Context, keys ...Key) error {
	pairs, err := windowsKeys(keys)
	if err != nil {
		return err
	}
	return c.command(ctx, func() error { return c.tap(ctx, pairs) })
}

// KeyDown holds keys until KeyUp or cleanup.
func (c *WindowsClient) KeyDown(ctx context.Context, keys ...Key) error {
	return c.changeKeys(ctx, keys, false)
}

// KeyUp releases keys held by this client.
func (c *WindowsClient) KeyUp(ctx context.Context, keys ...Key) error {
	return c.changeKeys(ctx, keys, true)
}

func (c *WindowsClient) changeKeys(ctx context.Context, keys []Key, release bool) error {
	pairs, err := windowsKeys(keys)
	if err != nil {
		return err
	}
	return c.command(ctx, func() error { return c.change(ctx, pairs, release) })
}

// Click taps one or more mouse buttons.
func (c *WindowsClient) Click(ctx context.Context, buttons ...Button) error {
	pairs, err := windowsButtons(buttons)
	if err != nil {
		return err
	}
	return c.command(ctx, func() error { return c.tap(ctx, pairs) })
}

// ClickPrepared verifies the physical cursor position before button-down.
// ErrWindowPointerMoved means no button event was sent.
func (c *WindowsClient) ClickPrepared(ctx context.Context, x, y int, buttons ...Button) error {
	pairs, err := windowsButtons(buttons)
	if err != nil {
		return err
	}
	return c.command(ctx, func() error {
		currentX, currentY, err := CursorPosition()
		if err != nil {
			return err
		}
		if x != currentX || y != currentY {
			return ErrWindowPointerMoved
		}
		return c.tap(ctx, pairs)
	})
}

// ButtonDown holds mouse buttons until ButtonUp or cleanup.
func (c *WindowsClient) ButtonDown(ctx context.Context, buttons ...Button) error {
	return c.changeButtons(ctx, buttons, false)
}

// ButtonUp releases mouse buttons held by this client.
func (c *WindowsClient) ButtonUp(ctx context.Context, buttons ...Button) error {
	return c.changeButtons(ctx, buttons, true)
}

func (c *WindowsClient) changeButtons(ctx context.Context, buttons []Button, release bool) error {
	pairs, err := windowsButtons(buttons)
	if err != nil {
		return err
	}
	return c.command(ctx, func() error { return c.change(ctx, pairs, release) })
}

// MoveTo moves the Windows cursor to a physical desktop pixel and waits for
// cursor feedback. It supports monitors with negative desktop coordinates.
func (c *WindowsClient) MoveTo(ctx context.Context, x, y int) error {
	return c.command(ctx, func() error { return moveWindowsPointer(ctx, x, y, c.dispatch) })
}

// Scroll sends wheel detents. Positive values scroll up and right.
func (c *WindowsClient) Scroll(ctx context.Context, vertical, horizontal int) error {
	const limit = (1<<31 - 1) / 120
	if vertical < -limit || vertical > limit || horizontal < -limit || horizontal > limit {
		return errors.New("hid: Windows scroll distance out of range")
	}
	return c.command(ctx, func() error {
		var inputs []windowsInput
		if vertical != 0 {
			inputs = append(inputs, mouseEvent(mouseWheel, int32(vertical*120)))
		}
		if horizontal != 0 {
			inputs = append(inputs, mouseEvent(mouseHWheel, int32(horizontal*120)))
		}
		_, err := c.dispatch(inputs)
		return err
	})
}

// ReleaseAll releases this client's held keys and mouse buttons.
func (c *WindowsClient) ReleaseAll(ctx context.Context) error {
	return c.command(ctx, func() error { return c.release(ctx, false) })
}

// ReleaseMouse releases this client's held mouse buttons.
func (c *WindowsClient) ReleaseMouse(ctx context.Context) error {
	return c.command(ctx, func() error { return c.release(ctx, true) })
}

func (c *WindowsClient) release(ctx context.Context, mouseOnly bool) error {
	inputs := make([]windowsInput, 0, len(c.held))
	for i := len(c.held) - 1; i >= 0; i-- {
		if !mouseOnly || c.held[i].kind == inputMouse {
			inputs = append(inputs, c.held[i])
		}
	}
	return c.up(ctx, inputs)
}

// Close releases held input and closes the client. Repeated calls return the
// original cleanup result.
func (c *WindowsClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		c.closeErr = c.release(context.Background(), false)
	}
	return c.closeErr
}

func mouseEvent(flags uint32, data int32) windowsInput {
	return windowsInput{kind: inputMouse, mouse: windowsMouseInput{flags: flags, data: data}}
}

func windowsButtons(buttons []Button) ([]windowsInputPair, error) {
	mask, err := buttonMask(buttons)
	if err != nil {
		return nil, err
	}
	var pairs []windowsInputPair
	for _, mapping := range [...]struct {
		button   Button
		down, up uint32
		data     int32
	}{
		{ButtonLeft, 0x0002, 0x0004, 0},
		{ButtonRight, 0x0008, 0x0010, 0},
		{ButtonMiddle, 0x0020, 0x0040, 0},
		{ButtonBack, 0x0080, 0x0100, 1},
		{ButtonForward, 0x0080, 0x0100, 2},
	} {
		if mask&mapping.button != 0 {
			pairs = append(pairs, windowsInputPair{mouseEvent(mapping.down, mapping.data), mouseEvent(mapping.up, mapping.data)})
		}
	}
	return pairs, nil
}

func keyEvent(scan uint16, flags uint32) windowsInput {
	input := windowsInput{kind: inputKeyboard}
	key := (*windowsKeyInput)(unsafe.Pointer(&input.mouse))
	if scan == 0xe145 { // Pause uses the special E1 sequence.
		key.virtualKey, key.flags = 0x13, flags
	} else {
		key.scan, key.flags = scan&0xff, flags|keyScanCode
		if scan>>8 == 0xe0 {
			key.flags |= keyExtended
		}
	}
	return input
}

func windowsKeys(keys []Key) ([]windowsInputPair, error) {
	if len(keys) == 0 {
		return nil, errors.New("hid: at least one key is required")
	}
	pairs := make([]windowsInputPair, 0, len(keys))
	for _, key := range keys {
		scan := windowsScanCode(key)
		if scan == 0 {
			return nil, fmt.Errorf("hid: unsupported Windows input key 0x%02x", byte(key))
		}
		pair := windowsInputPair{keyEvent(scan, 0), keyEvent(scan, keyRelease)}
		if !slices.Contains(pairs, pair) {
			pairs = append(pairs, pair)
		}
	}
	return pairs, nil
}

func windowsScanCode(key Key) uint16 {
	// Parallel rows describe the same physical US keyboard positions.
	for _, row := range [...]struct {
		plain, shifted string
		first          uint16
	}{
		{"1234567890-=", "!@#$%^&*()_+", 0x02},
		{"qwertyuiop[]", "QWERTYUIOP{}", 0x10},
		{"asdfghjkl;'\x60", "ASDFGHJKL:\"~", 0x1e},
		{"\\zxcvbnm,./", "|ZXCVBNM<>?", 0x2b},
		{" ", " ", 0x39},
	} {
		for i := range len(row.plain) {
			if byte(key) == row.plain[i] || byte(key) == row.shifted[i] {
				return row.first + uint16(i)
			}
		}
	}
	return windowsNamedScanCodes[key]
}

var windowsNamedScanCodes = map[Key]uint16{
	KeyLeftCtrl: 0x1d, KeyLeftShift: 0x2a, KeyLeftAlt: 0x38, KeyLeftGUI: 0xe05b,
	KeyRightCtrl: 0xe01d, KeyRightShift: 0x36, KeyRightAlt: 0xe038, KeyRightGUI: 0xe05c,
	KeyEnter: 0x1c, KeyEscape: 0x01, KeyBackspace: 0x0e, KeyTab: 0x0f, KeyCapsLock: 0x3a,
	KeyF1: 0x3b, KeyF2: 0x3c, KeyF3: 0x3d, KeyF4: 0x3e, KeyF5: 0x3f, KeyF6: 0x40,
	KeyF7: 0x41, KeyF8: 0x42, KeyF9: 0x43, KeyF10: 0x44, KeyF11: 0x57, KeyF12: 0x58,
	KeyPrintScreen: 0xe037, KeyScrollLock: 0x46, KeyPause: 0xe145,
	KeyInsert: 0xe052, KeyHome: 0xe047, KeyPageUp: 0xe049, KeyDelete: 0xe053, KeyEnd: 0xe04f, KeyPageDown: 0xe051,
	KeyRight: 0xe04d, KeyLeft: 0xe04b, KeyDown: 0xe050, KeyUp: 0xe048, KeyNumLock: 0x45,
	KeyKeypadSlash: 0xe035, KeyKeypadAsterisk: 0x37, KeyKeypadMinus: 0x4a, KeyKeypadPlus: 0x4e, KeyKeypadEnter: 0xe01c,
	KeyKeypad1: 0x4f, KeyKeypad2: 0x50, KeyKeypad3: 0x51, KeyKeypad4: 0x4b, KeyKeypad5: 0x4c, KeyKeypad6: 0x4d,
	KeyKeypad7: 0x47, KeyKeypad8: 0x48, KeyKeypad9: 0x49, KeyKeypad0: 0x52, KeyKeypadDecimal: 0x53, KeyMenu: 0xe05d,
	KeyF13: 0x64, KeyF14: 0x65, KeyF15: 0x66, KeyF16: 0x67, KeyF17: 0x68, KeyF18: 0x69,
	KeyF19: 0x6a, KeyF20: 0x6b, KeyF21: 0x6c, KeyF22: 0x6d, KeyF23: 0x6e, KeyF24: 0x76,
}
