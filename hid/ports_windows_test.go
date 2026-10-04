//go:build windows

package hid

import (
	"testing"

	"go.bug.st/serial/enumerator"
)

func TestMatchingPortsRequiresUSBAndFirmwareIdentity(t *testing.T) {
	details := []*enumerator.PortDetails{
		nil,
		{Name: "COM1", VID: "046D", PID: "C223"},
		{Name: "COM2", IsUSB: true, VID: "2341", PID: "8036"},
		{Name: "COM4", IsUSB: true, VID: "046D", PID: "0001"},
		{Name: " ", IsUSB: true, VID: "046D", PID: "C223"},
		{Name: "COM3", IsUSB: true, VID: "046d", PID: "c223", SerialNumber: "board-1", Manufacturer: "Logitech", Product: "CDC"},
	}
	ports := matchingPorts(details)
	want := Port{Name: "COM3", VID: "046D", PID: "C223", SerialNumber: "board-1", Manufacturer: "Logitech", Product: "CDC"}
	if len(ports) != 1 || ports[0] != want {
		t.Fatalf("matchingPorts=%+v, want [%+v]", ports, want)
	}
}
