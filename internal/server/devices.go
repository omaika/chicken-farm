package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A slot named android or ios watches the devices of its kind: the daemon counts them (more than
// the slot allows is told as a notice) and shuts down the ones a command in the slot started once
// it is done (slots.go). What runs is read from the machine, not from how it was started, so an
// emulator started by its full path, by flutter or by xcodebuild counts the same. Which command
// started an emulator is read from its environment: `piggery slot run` puts its own pid there as
// slotPIDVar, and an emulator keeps it however it was launched (capture ps-env.txt: launched
// detached, its parent gone). A simulator runs under CoreSimulator, with nothing of the command's.

// slotPIDVar is the variable `piggery slot run` sets for its command: its own pid.
const slotPIDVar = "PIGGERY_SLOT_PID"

// device is one running emulator or simulator.
type device struct {
	ID   string // what shutdown needs: an emulator's pid, a simulator's udid
	Name string // the AVD or the simulator's name
	// Traced: its kind reads which slot run started it, StartedBy, that run's pid (0: none, or
	// unreadable). Untraced (a simulator): it counts as the holders' that held the slot when it
	// appeared.
	Traced    bool
	StartedBy int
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
// Who started one is read from its environment: macOS's ps shows it (-E), Linux's /proc does;
// elsewhere none is read, and no emulator is shut down.
type androidEmulators struct{}

func (androidEmulators) list(ctx context.Context) ([]device, error) {
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	args := []string{"-A", "-o", "pid=,ppid=,command="}
	if runtime.GOOS == "darwin" {
		args = []string{"-A", "-E", "-ww", "-o", "pid=,ppid=,command="}
	}
	out, err := exec.CommandContext(ctx, "ps", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	list := parseEmulators(string(out))
	if runtime.GOOS == "linux" {
		for i := range list {
			if env, err := os.ReadFile("/proc/" + list[i].ID + "/environ"); err == nil {
				list[i].StartedBy = slotPID(strings.Split(string(env), "\x00"))
			}
		}
	}
	return list, nil
}

// slotPID is the pid slotPIDVar names among fields (0: none). The last one counts: ps -E shows the
// environment after the command's arguments.
func slotPID(fields []string) int {
	for _, f := range slices.Backward(fields) {
		if v, ok := strings.CutPrefix(f, slotPIDVar+"="); ok {
			n, _ := strconv.Atoi(v)
			return n
		}
	}
	return 0
}

// parseEmulators reads `ps -A -o pid=,ppid=,command=`, with -E each process's environment after its
// command: each emulator's pid, AVD name and the slot run that started it.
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
		out = append(out, device{ID: f[0], Name: name, Traced: true, StartedBy: slotPID(args[1:])})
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
