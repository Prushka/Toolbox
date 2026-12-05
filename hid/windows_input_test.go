package hid

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"unsafe"
)

func TestWindowsInputABI(t *testing.T) {
	wantSize, wantOffset := uintptr(28), uintptr(4)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantSize, wantOffset = 40, 8
	}
	var input windowsInput
	if unsafe.Sizeof(input) != wantSize || unsafe.Offsetof(input.mouse) != wantOffset {
		t.Fatalf("INPUT size=%d, union offset=%d", unsafe.Sizeof(input), unsafe.Offsetof(input.mouse))
	}
	input = keyEvent(windowsScanCode(KeyKeypadEnter), keyRelease)
	key := (*windowsKeyInput)(unsafe.Pointer(&input.mouse))
	if input.kind != inputKeyboard || key.scan != 0x1c || key.flags != keyScanCode|keyExtended|keyRelease {
		t.Fatalf("keypad Enter up encoded as %+v", *key)
	}
	for _, example := range []struct {
		key  Key
		scan uint16
	}{{'q', 0x10}, {',', 0x33}, {'.', 0x34}, {'/', 0x35}, {' ', 0x39}, {KeyPageUp, 0xe049}, {KeyPause, 0xe145}} {
		if got := windowsScanCode(example.key); got != example.scan {
			t.Errorf("key %#x mapped to scan %#x, want %#x", example.key, got, example.scan)
		}
	}
}

func TestWindowsInputCanceledTapPreservesHeldKey(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var sent []windowsInput
	client := &WindowsClient{tapDelay: time.Hour, send: func(inputs []windowsInput) (int, error) {
		sent = append(sent, inputs...)
		if len(sent) == 3 {
			cancel()
		}
		return len(inputs), nil
	}}
	if err := client.KeyDown(ctx, Shift); err != nil {
		t.Fatal(err)
	}
	if err := client.Press(ctx, Shift, 'q'); !errors.Is(err, context.Canceled) {
		t.Fatalf("Press returned %v", err)
	}
	shiftUp := keyEvent(0x2a, keyRelease)
	want := []windowsInput{keyEvent(0x2a, 0), keyEvent(0x2a, 0), keyEvent(0x10, 0), keyEvent(0x10, keyRelease)}
	if !slices.Equal(sent, want) || !slices.Equal(client.held, []windowsInput{shiftUp}) {
		t.Fatal("tap failed to release only its newly held key after cancellation")
	}
	if err := client.Close(); err != nil || len(client.held) != 0 || sent[len(sent)-1] != shiftUp {
		t.Fatalf("Close returned %v or left held input", err)
	}
}

func TestWindowsInputTracksPartialDispatch(t *testing.T) {
	ctx := t.Context()
	rejected := errors.New("rejected")
	var calls [][]windowsInput
	client := &WindowsClient{send: func(inputs []windowsInput) (int, error) {
		calls = append(calls, slices.Clone(inputs))
		if len(calls) <= 2 {
			return len(inputs) - 1, rejected
		}
		return len(inputs), nil
	}}
	if err := client.ButtonDown(ctx, ButtonLeft|ButtonRight); !errors.Is(err, rejected) {
		t.Fatalf("ButtonDown returned %v", err)
	}
	if err := client.ReleaseMouse(ctx); !errors.Is(err, rejected) {
		t.Fatalf("ReleaseMouse returned %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil || len(calls) != 3 {
		t.Fatalf("repeated Close returned %v after %d dispatches", err, len(calls))
	}
	want := []windowsInput{mouseEvent(0x0004, 0)}
	if !slices.Equal(calls[1], want) || !slices.Equal(calls[2], want) || len(client.held) != 0 {
		t.Fatal("cleanup must retry the accepted down event only")
	}
}
