//go:build windows

package hid

import (
	"fmt"
	"strings"

	"go.bug.st/serial/enumerator"
)

// FindPorts returns USB serial ports with the firmware's Logitech VID/PID.
// It does not open a port or generate any keyboard/mouse input.
func FindPorts() ([]Port, error) {
	details, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, fmt.Errorf("hid: enumerate serial ports: %w", err)
	}
	return matchingPorts(details), nil
}

func matchingPorts(details []*enumerator.PortDetails) []Port {
	var ports []Port
	for _, detail := range details {
		if detail == nil || strings.TrimSpace(detail.Name) == "" || !detail.IsUSB || !strings.EqualFold(detail.VID, LogitechVendorID) ||
			!strings.EqualFold(detail.PID, LogitechProductID) {
			continue
		}
		ports = append(ports, Port{
			Name:         detail.Name,
			VID:          strings.ToUpper(detail.VID),
			PID:          strings.ToUpper(detail.PID),
			SerialNumber: detail.SerialNumber,
			Manufacturer: detail.Manufacturer,
			Product:      detail.Product,
		})
	}
	return ports
}
