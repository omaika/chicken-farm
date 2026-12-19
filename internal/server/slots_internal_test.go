package server

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDevices is a device kind whose running devices the test sets; shutdown removes one.
type fakeDevices struct {
	mu   sync.Mutex
	runs []device
	shut []string
}

func (f *fakeDevices) list(context.Context) ([]device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.runs), nil
}

func (f *fakeDevices) shutdown(_ context.Context, d device) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shut = append(f.shut, d.Name)
	f.runs = slices.DeleteFunc(f.runs, func(x device) bool { return x.ID == d.ID })
	return nil
}

func (f *fakeDevices) boot(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, device{ID: name, Name: name})
}

// bootBy boots a device whose kind reads who started it: the slot run of pid by (0: none).
func (f *fakeDevices) bootBy(name string, by int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, device{ID: name, Name: name, Traced: true, StartedBy: by})
}

func (f *fakeDevices) shutDown() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.shut)
}

func testSlots(limits map[string]int, kinds map[string]deviceKind, gate *loadGate) (*slots, *[]string) {
	var notices []string
	return newSlots(limits, kinds, gate, func(b string) { notices = append(notices, b) }, func(string, ...any) {}), &notices
}

// A full slot puts the others in line, oldest first; a place ends with its connection, and only
// then does the next in line get it. One that stops waiting just leaves the line.
func TestSlotLineFirstComeFirstServed(t *testing.T) {
	ctx := context.Background()
	s, _ := testSlots(map[string]int{"e2e": 1}, nil, nil)
	granted := map[string]int{}
	acquire := func(who string) bool {
		r, ok := s.acquire(ctx, "e2e", who, who, 1, func() { granted[who]++ })
		if !ok {
			t.Fatal("e2e is a slot")
		}
		return r.Granted
	}
	if !acquire("a") || acquire("b") || acquire("c") || acquire("d") {
		t.Fatal("want only a granted, b c d in line")
	}
	s.drop(ctx, "c") // stops waiting
	if len(granted) != 0 {
		t.Fatalf("a waiter leaving frees no place: %v", granted)
	}
	s.drop(ctx, "a")
	if granted["b"] != 1 || granted["d"] != 0 {
		t.Fatalf("a done: want b granted, d still waiting: %v", granted)
	}
	s.drop(ctx, "b")
	if granted["d"] != 1 || granted["c"] != 0 {
		t.Fatalf("b done: want d granted, never c: %v", granted)
	}
	if _, ok := s.acquire(ctx, "android", "x", "x", 1, func() {}); ok {
		t.Fatal("a slot config.yaml does not have is no slot")
	}
}

// A slot gives its first place whatever the load, so every slot moves. A further place waits until
// the last place given in any slot is settle old, and then while the CPU and the memory are under
// their limits; the commands in line get it when the load allows, without asking again.
func TestSlotFurtherPlacesFollowTheLoad(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_000_000, 0)
	load := machineLoad{CPU: 2, Memory: 0.2}
	gate := &loadGate{measure: func() (machineLoad, error) { return load, nil }, cpu: 0.7, memory: 0.7, settle: 90 * time.Second}
	s, _ := testSlots(map[string]int{"e2e": 3, "ios": 3}, nil, gate)
	s.now = func() time.Time { return now }
	granted := map[string]bool{}
	acquire := func(slot, who string) (bool, string) {
		r, _ := s.acquire(ctx, slot, who, who, 1, func() { granted[who] = true })
		return r.Granted, r.Why
	}
	if ok, _ := acquire("e2e", "a"); !ok {
		t.Fatal("the first place of a slot is given at a CPU load of 2 per core")
	}
	if ok, why := acquire("e2e", "b"); ok || !strings.Contains(why, "settles") {
		t.Fatalf("b at once: granted %v (%s); want it to wait for the machine to settle", ok, why)
	}
	now = now.Add(91 * time.Second)
	s.retryOnce(ctx)
	if granted["b"] {
		t.Fatal("b got a place while the CPU load is over its limit")
	}
	load = machineLoad{CPU: 0.5, Memory: 0.8}
	s.retryOnce(ctx)
	if granted["b"] {
		t.Fatal("b got a place while the memory is over its limit")
	}
	load.Memory = 0.3
	s.retryOnce(ctx)
	if !granted["b"] {
		t.Fatal("b did not get a place once the load was under the limits")
	}
	if ok, _ := acquire("ios", "c"); !ok {
		t.Fatal("another slot's first place waits for the settle")
	}
	if ok, why := acquire("e2e", "d"); ok || !strings.Contains(why, "settles") {
		t.Fatalf("d right after b: granted %v (%s); want it to wait", ok, why)
	}
}

// Linux's /proc files are read as the kernel writes them.
func TestProcLoad(t *testing.T) {
	l, err := parseProcLoad("3.50 2.10 1.00 2/812 4242\n", "MemTotal:       16000000 kB\nMemFree:         1000000 kB\nMemAvailable:    4000000 kB\n")
	if err != nil || l.CPU != 3.5 || l.Memory != 0.75 {
		t.Fatalf("load %+v, %v: want cpu 3.5 (before the per-core division), memory 0.75", l, err)
	}
}

// A device whose kind cannot tell who started it (a simulator), first seen while the slot was held,
// is shut down when the last of the holders that may have booted it is done; a device that ran
// before anyone held the slot, or that was booted while nobody did, is the Human's and is never
// touched.
func TestSlotShutsDownOnlyWhatItsHoldersBooted(t *testing.T) {
	ctx := context.Background()
	dev := &fakeDevices{}
	s, _ := testSlots(map[string]int{"android": 2}, map[string]deviceKind{"android": dev}, nil)
	dev.boot("human-before")
	s.acquire(ctx, "android", "a", "a", 1, nil)
	dev.boot("booted-by-a")
	s.acquire(ctx, "android", "b", "b", 2, nil) // a holds since booted-by-a appeared: it is a's
	dev.boot("booted-by-a-or-b")
	s.drop(ctx, "a")
	if got := dev.shutDown(); !slices.Equal(got, []string{"booted-by-a"}) {
		t.Fatalf("a done: shut down %v, want only booted-by-a (b may still use the other)", got)
	}
	s.drop(ctx, "b")
	if got := dev.shutDown(); !slices.Equal(got, []string{"booted-by-a", "booted-by-a-or-b"}) {
		t.Fatalf("b done: shut down %v, want booted-by-a-or-b too", got)
	}
	dev.boot("human-later")
	s.watchOnce(ctx) // seen while nobody holds the slot
	s.acquire(ctx, "android", "c", "c", 3, nil)
	s.drop(ctx, "c")
	if got := dev.shutDown(); len(got) != 2 {
		t.Fatalf("the Human's devices were shut down: %v", got)
	}
}

// A device whose kind reads who started it (an emulator's PIGGERY_SLOT_PID) is shut down only when
// the slot run that started it is done: one the Human starts while a command holds the slot, or one
// another holder started, is not that command's.
func TestSlotShutsDownOnlyWhatItsCommandStarted(t *testing.T) {
	ctx := context.Background()
	dev := &fakeDevices{}
	s, _ := testSlots(map[string]int{"android": 2}, map[string]deviceKind{"android": dev}, nil)
	s.acquire(ctx, "android", "a", "a", 101, nil)
	s.acquire(ctx, "android", "b", "b", 102, nil)
	dev.bootBy("human-meanwhile", 0)
	dev.bootBy("started-by-a", 101)
	s.drop(ctx, "b")
	if got := dev.shutDown(); len(got) != 0 {
		t.Fatalf("b done: shut down %v, want nothing (b started none)", got)
	}
	s.drop(ctx, "a")
	if got := dev.shutDown(); !slices.Equal(got, []string{"started-by-a"}) {
		t.Fatalf("a done: shut down %v, want only started-by-a", got)
	}
}

// More devices than the slot's places is told once, and again only after the count was back
// within the slot.
func TestSlotOverLimitToldOncePerCrossing(t *testing.T) {
	ctx := context.Background()
	dev := &fakeDevices{}
	s, notices := testSlots(map[string]int{"ios": 1}, map[string]deviceKind{"ios": dev}, nil)
	dev.boot("iPhone 17")
	s.watchOnce(ctx)
	dev.boot("iPhone 18 Pro")
	s.watchOnce(ctx)
	s.watchOnce(ctx)
	if len(*notices) != 1 || !strings.Contains((*notices)[0], "2 ios devices run") || !strings.Contains((*notices)[0], "iPhone 18 Pro") {
		t.Fatalf("notices %q: want one, naming the count and the devices", *notices)
	}
	dev.shutdown(ctx, device{ID: "iPhone 17"})
	s.watchOnce(ctx)
	dev.boot("iPad Air")
	s.watchOnce(ctx)
	if len(*notices) != 2 {
		t.Fatalf("notices %q: want a second one after the count went back within the slot", *notices)
	}
}

// The process list and simctl's JSON are read as the real tools write them.
func TestDeviceListsFromCaptures(t *testing.T) {
	ps, err := os.ReadFile("../../testdata/fixtures/android-emulator-37.2.13/ps.txt")
	if err != nil {
		t.Fatal(err)
	}
	// the fixture is `ps -A -o pid=,ppid=,command=`; the Claude helper, crashpad_handler and netsimd are not emulators
	if got := parseEmulators(string(ps)); !slices.Equal(got, []device{{ID: "14211", Name: "dupless_api30", Traced: true}}) {
		t.Fatalf("emulators %v", got)
	}
	// `ps -A -E -ww -o pid=,ppid=,command=` (macOS) of an emulator launched detached (its parent
	// gone: ppid 1) with PIGGERY_SLOT_PID in its environment: the variable is still there.
	ps, err = os.ReadFile("../../testdata/fixtures/android-emulator-37.2.13/ps-env.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := parseEmulators(string(ps)); !slices.Equal(got, []device{{ID: "72197", Name: "dupless_api30", Traced: true, StartedBy: 4242}}) {
		t.Fatalf("emulators with their environment %v", got)
	}
	js, err := os.ReadFile("../../testdata/fixtures/simctl-xcode-27.3/list-devices.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseSimulators(js)
	if err != nil || len(got) != 1 || got[0].Name != "iPhone 18 Pro" || len(got[0].ID) != 36 {
		t.Fatalf("simulators %v, %v: want the one booted, by udid", got, err)
	}
}

// While the daemon stops, a place ends without shutting down its devices (its command goes on) and
// without giving it to the next in line (its connection is closing too).
func TestSlotStoppingDaemonLeavesDevicesAndLine(t *testing.T) {
	ctx := context.Background()
	dev := &fakeDevices{}
	s, _ := testSlots(map[string]int{"android": 1}, map[string]deviceKind{"android": dev}, nil)
	s.acquire(ctx, "android", "a", "a", 1, nil)
	dev.boot("booted-by-a")
	granted := false
	s.acquire(ctx, "android", "b", "b", 2, func() { granted = true })
	stopping, stop := context.WithCancel(ctx)
	stop()
	s.drop(stopping, "a")
	if got := dev.shutDown(); len(got) != 0 || granted {
		t.Fatalf("daemon stopping: shut down %v, b granted %v; want nothing shut down, b not granted", got, granted)
	}
}
