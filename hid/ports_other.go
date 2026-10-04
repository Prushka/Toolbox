//go:build !windows

package hid

func FindPorts() ([]Port, error) {
	return nil, ErrUnsupported
}
