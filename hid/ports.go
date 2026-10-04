package hid

import (
	"fmt"
	"strings"
)

const (
	LogitechVendorID  = "046D"
	LogitechProductID = "C223"
)

// Port describes a matching Leonardo CDC command port.
type Port struct {
	Name         string
	VID          string
	PID          string
	SerialNumber string
	Manufacturer string
	Product      string
}

// ResolvePort trims an explicit port name, or discovers exactly one firmware
// USB CDC candidate when requested is empty. Explicit names bypass discovery
// and never fall back to another board. Discovery neither opens ports nor sends
// input; Open must still verify the firmware protocol before use.
func ResolvePort(requested string) (Port, error) {
	return resolvePort(requested, FindPorts)
}

func resolvePort(requested string, find func() ([]Port, error)) (Port, error) {
	if name := strings.TrimSpace(requested); name != "" {
		return Port{Name: name}, nil
	}
	ports, err := find()
	if err != nil {
		return Port{}, err
	}
	if len(ports) == 1 {
		return ports[0], nil
	}
	names := make([]string, len(ports))
	for index, port := range ports {
		names[index] = port.Name
	}
	detail := "none"
	if len(names) > 0 {
		detail = strings.Join(names, ", ")
	}
	return Port{}, fmt.Errorf(
		"hid: expected exactly one %s:%s command port, found %d (%s); connect one board or specify a port explicitly (-port COMx)",
		LogitechVendorID, LogitechProductID, len(ports), detail,
	)
}
