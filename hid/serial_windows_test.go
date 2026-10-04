//go:build windows

package hid

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestOpenRejectsCanceledContextBeforePortAccess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Open(ctx, "not-a-real-COM-port"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Open = %v, want context cancellation before port access", err)
	}
	if _, err := Open(nil, "not-a-real-COM-port"); err == nil || err.Error() != "hid: context is nil" {
		t.Fatalf("nil-context Open = %v", err)
	}
}

func TestOpenPortDiscoveryFailuresNeverOpenTransport(t *testing.T) {
	failure := errors.New("enumeration failed")
	for _, test := range []struct {
		name  string
		ports []Port
		err   error
	}{
		{name: "absent"},
		{name: "ambiguous", ports: []Port{{Name: "COM3"}, {Name: "COM8"}}},
		{name: "enumeration failed", err: failure},
	} {
		t.Run(test.name, func(t *testing.T) {
			device, err := openPort(t.Context(), "", func() ([]Port, error) {
				return test.ports, test.err
			}, func(string) (io.ReadWriteCloser, error) {
				t.Fatal("discovery failure opened a transport")
				return nil, nil
			})
			if device != nil || err == nil {
				t.Fatalf("device=%v err=%v", device, err)
			}
		})
	}
}

func TestOpenPortExplicitFailureDoesNotFallBack(t *testing.T) {
	failure := errors.New("port unavailable")
	_, err := openPort(t.Context(), " COM9 ", func() ([]Port, error) {
		t.Fatal("explicit port triggered discovery")
		return nil, nil
	}, func(name string) (io.ReadWriteCloser, error) {
		if name != "COM9" {
			t.Fatalf("opening %q, want COM9", name)
		}
		return nil, failure
	})
	if !errors.Is(err, failure) || !strings.Contains(err.Error(), "COM9") {
		t.Fatalf("open error lost: %v", err)
	}
}

func TestOpenPortCancellationPreventsDiscoveryAndOpening(t *testing.T) {
	for _, duringDiscovery := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		if !duringDiscovery {
			cancel()
		}
		_, err := openPort(ctx, "", func() ([]Port, error) {
			if !duringDiscovery {
				t.Fatal("canceled request enumerated ports")
			}
			cancel()
			return []Port{{Name: "COM3"}}, nil
		}, func(string) (io.ReadWriteCloser, error) {
			t.Fatal("canceled request opened a transport")
			return nil, nil
		})
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", err)
		}
	}
}

func TestOpenPortDiscoveryRequiresFirmwareHandshake(t *testing.T) {
	for _, version := range []byte{protocolVersion, protocolVersion + 1} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			clientSide, serverSide := net.Pipe()
			t.Cleanup(func() { clientSide.Close(); serverSide.Close() })
			observed := make(chan wireFrame, 1)
			done := make(chan error, 1)
			go func() {
				request, err := readFrame(bufio.NewReader(serverSide), requestMagic)
				if err != nil {
					done <- err
					return
				}
				observed <- request
				response, err := encodeFrame(responseMagic, request.sequence, byte(statusOK), []byte{1, 8, version, 0, 0, maxPayload, 30})
				if err == nil {
					err = writeAll(serverSide, response)
				}
				done <- err
			}()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			device, err := openPort(ctx, "", func() ([]Port, error) {
				return []Port{{Name: "COM3"}}, nil
			}, func(name string) (io.ReadWriteCloser, error) {
				if name != "COM3" {
					t.Fatalf("opening %q, want discovered COM3", name)
				}
				return clientSide, nil
			}, WithTapDelay(100*time.Millisecond))
			if serverErr := <-done; serverErr != nil {
				t.Fatal(serverErr)
			}
			assertCommand(t, <-observed, opInfo, nil)
			if version == protocolVersion {
				if err != nil {
					t.Fatal(err)
				}
				defer device.shutdown()
				if device.tapDelay != 100*time.Millisecond {
					t.Fatalf("tap delay lost: %s", device.tapDelay)
				}
			} else {
				if device != nil || err == nil || !strings.Contains(err.Error(), "handshake on COM3") {
					t.Fatalf("incompatible firmware accepted: device=%v err=%v", device, err)
				}
				if _, err := serverSide.Write([]byte{0}); err != io.ErrClosedPipe {
					t.Fatalf("failed handshake left transport open: %v", err)
				}
			}
		})
	}
}
