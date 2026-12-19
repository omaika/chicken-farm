package server

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
)

// machineLoad is how busy the machine is now: CPU is the 1-minute load average per core, Memory the
// share of RAM in use (0..1).
type machineLoad struct {
	CPU, Memory float64
}

// measureLoad reads the machine's load (load_<os>.go); an error where the OS gives none.
func measureLoad() (machineLoad, error) {
	l, err := readLoad()
	if err != nil {
		return l, err
	}
	l.CPU /= float64(runtime.NumCPU())
	return l, nil
}

// parseProcLoad reads Linux's /proc/loadavg and /proc/meminfo: the 1-minute load average and the
// share of memory not available (1 - MemAvailable/MemTotal).
func parseProcLoad(loadavg, meminfo string) (machineLoad, error) {
	var l machineLoad
	f := strings.Fields(loadavg)
	if len(f) == 0 {
		return l, fmt.Errorf("/proc/loadavg: %q", loadavg)
	}
	cpu, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return l, fmt.Errorf("/proc/loadavg: %w", err)
	}
	kb := map[string]float64{}
	for line := range strings.SplitSeq(meminfo, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if f := strings.Fields(v); ok && len(f) > 0 {
			kb[k], _ = strconv.ParseFloat(f[0], 64)
		}
	}
	if kb["MemTotal"] <= 0 {
		return l, fmt.Errorf("/proc/meminfo: no MemTotal")
	}
	return machineLoad{CPU: cpu, Memory: 1 - kb["MemAvailable"]/kb["MemTotal"]}, nil
}
