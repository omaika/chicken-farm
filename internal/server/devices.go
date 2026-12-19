package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A slot named android or ios watches the devices of its kind: the daemon counts them (more than
// the slot allows is told as a notice) and shuts down the ones booted while the slot was held once
// their holders are done (slots.go). What runs is read from the machine, not from how it was
// started, so an emulator started by its full path, by flutter or by xcodebuild counts the same.

// device is one running emulator or simulator.
type device struct {
	ID   string // what shutdown needs: an emulator's pid, a simulator's udid
	Name string // the AVD or the simulator's name
}

// deviceKind lists the running devices of one kind and shuts one down.
type deviceKind interface {
	list(ctx context.Context) ([]device, error)
	shutdown(ctx context.Context, d device) error
}

// deviceTimeout bounds one call of ps or simctl.
const deviceTimeout = 20 * time.Second

// deviceKinds are the kinds this machine can watch, by slot name: Android emulators where ps
// runs, iOS simulators on macOS.
func deviceKinds() map[string]deviceKind {
	kinds := map[string]deviceKind{}
	if runtime.GOOS != "windows" {
		kinds["android"] = androidEmulators{}
	}
	if runtime.GOOS == "darwin" {
		kinds["ios"] = iosSimulators{}
	}
	return kinds
}

// androidEmulators are the emulator processes: `emulator` replaces itself with
// qemu-system-<arch>[-headless], which carries -avd <name> (testdata/fixtures/android-emulator-*).
type androidEmulators struct{}

func (androidEmulators) list(ctx context.Context) ([]device, error) {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=,command=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	return parseEmulators(string(out)), nil
}

// parseEmulators reads `ps -A -o pid=,ppid=,command=`: each emulator's pid and AVD name.
func parseEmulators(ps string) []device {
	var out []device
	for line := range strings.SplitSeq(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		args := f[2:]
		exe := args[0][strings.LastIndexAny(args[0], `/\`)+1:]
		if !strings.HasPrefix(exe, "qemu-system-") {
			continue
		}
		name := "?"
		for i, a := range args[1:] {
			if a == "-avd" && i+2 < len(args) {
				name = args[i+2]
				break
			}
			if strings.HasPrefix(a, "@") && len(a) > 1 {
				name = a[1:]
				break
			}
		}
		out = append(out, device{ID: f[0], Name: name})
	}
	return out
}

// shutdown sends the emulator SIGTERM: it saves its quick-boot snapshot (unless it runs without)
// and exits.
func (androidEmulators) shutdown(_ context.Context, d device) error {
	pid, err := strconv.Atoi(d.ID)
	if err != nil {
		return err
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(syscall.SIGTERM)
}

// iosSimulators are the simulators simctl says are booted or booting.
type iosSimulators struct{}

func (iosSimulators) list(ctx context.Context) ([]device, error) {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "xcrun", "simctl", "list", "devices", "-j").Output()
	if err != nil {
		return nil, fmt.Errorf("xcrun simctl list: %w", err)
	}
	return parseSimulators(out)
}

// parseSimulators reads `xcrun simctl list devices -j` (testdata/fixtures/simctl-*): the
// simulators booted or booting, by udid.
func parseSimulators(b []byte) ([]device, error) {
	var doc struct {
		Devices map[string][]struct {
			UDID  string `json:"udid"`
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("xcrun simctl list: %w", err)
	}
	var out []device
	for _, list := range doc.Devices {
		for _, d := range list {
			if d.State == "Booted" || d.State == "Booting" {
				out = append(out, device{ID: d.UDID, Name: d.Name})
			}
		}
	}
	return out, nil
}

func (iosSimulators) shutdown(ctx context.Context, d device) error {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "xcrun", "simctl", "shutdown", d.ID).CombinedOutput(); err != nil {
		return fmt.Errorf("xcrun simctl shutdown %s: %v: %s", d.ID, err, strings.TrimSpace(string(out)))
	}
	return nil
}
