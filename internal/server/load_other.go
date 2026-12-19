//go:build !darwin && !linux

package server

import (
	"errors"
	"runtime"
)

// readLoad: piggery reads no load on this OS; slots give places by their number alone.
func readLoad() (machineLoad, error) {
	return machineLoad{}, errors.New("no load reading on " + runtime.GOOS)
}
