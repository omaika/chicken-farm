package server

import "os"

func readLoad() (machineLoad, error) {
	la, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return machineLoad{}, err
	}
	mi, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return machineLoad{}, err
	}
	return parseProcLoad(string(la), string(mi))
}
