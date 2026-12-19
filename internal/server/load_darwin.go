package server

import (
	"encoding/binary"
	"fmt"

	"golang.org/x/sys/unix"
)

// readLoad on macOS: vm.loadavg (struct loadavg: fixpt_t ldavg[3], long fscale) and
// kern.memorystatus_level, the free share of memory `memory_pressure` prints.
func readLoad() (machineLoad, error) {
	b, err := unix.SysctlRaw("vm.loadavg")
	if err != nil {
		return machineLoad{}, fmt.Errorf("sysctl vm.loadavg: %w", err)
	}
	if len(b) < 24 {
		return machineLoad{}, fmt.Errorf("sysctl vm.loadavg: %d bytes", len(b))
	}
	scale := binary.LittleEndian.Uint64(b[16:24])
	if scale == 0 {
		return machineLoad{}, fmt.Errorf("sysctl vm.loadavg: no fscale")
	}
	free, err := unix.SysctlUint32("kern.memorystatus_level")
	if err != nil {
		return machineLoad{}, fmt.Errorf("sysctl kern.memorystatus_level: %w", err)
	}
	return machineLoad{CPU: float64(binary.LittleEndian.Uint32(b[0:4])) / float64(scale), Memory: 1 - float64(free)/100}, nil
}
