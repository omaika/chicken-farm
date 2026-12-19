package server

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sting8k/piggery/internal/proto"
)

// Machine slots (config.yaml slots) bound heavy work across every team and session at once: a slot
// has up to a number of places, a command takes one with `piggery slot run <slot> -- <cmd>` and
// holds it while its connection is open, and the others wait in line, oldest first. A place ends
// with its connection, so a command that dies never keeps one.
//
// How many places a slot gives follows the machine's load (config.yaml load, loadGate): the first
// place of a slot is always given, so every slot moves; a further one only while the CPU and memory
// are under their limits and the last place given anywhere was given settle ago or more. A place
// given now shows in the load only once its work has started (an emulator's boot takes a minute,
// the load average follows over a minute), so places are given one at a time, each after the
// load had time to show the one before. A place held is never taken back.
//
// A slot named for a device kind (android, ios: devices.go) also watches that kind. Every look at
// the devices (at each place taken or given back, and every slotWatchEvery) marks a device seen for
// the first time with the holders that may have started it: the one whose slot run its environment
// names (an emulator), or for a kind that cannot tell (a simulator), every holder of the slot since
// the look before. A device with no such holder is the Human's and is never touched. When the last
// of a device's holders gives its place back, the device is shut down. And when more devices run
// than the slot has places, the Human is told once, until the count is back within it.

// slotWatchEvery is how often the daemon looks at the devices of a device slot.
const slotWatchEvery = 30 * time.Second

// slotRetryEvery is how often a slot with commands in line checks the load again.
const slotRetryEvery = 5 * time.Second

// loadGate is when a slot may give more than its first place (config.yaml load).
type loadGate struct {
	measure     func() (machineLoad, error)
	cpu, memory float64       // the limits; 0: not checked
	settle      time.Duration // the least time between two places given (any slot)
}

// slotClient is one command in a slot: a connection taking or waiting for a place.
type slotClient struct {
	key   any // its connection (one place per connection)
	id    uint64
	who   string
	pid   int
	since time.Time
	grant func() // tells a waiting client its place is free
}

// seenDevice is a device of a slot's kind seen at the last look.
type seenDevice struct {
	device
	owners map[uint64]bool // holders that may have booted it; empty: nobody's left, or the Human's
	booted bool            // first seen with owners: shut down when they are done
}

type slot struct {
	name string
	max  int
	kind deviceKind // nil: a slot that watches no device

	mu      sync.Mutex // the slot's changes and its looks at devices, in order
	holders []*slotClient
	waiting []*slotClient
	seen    map[string]*seenDevice
	devices int  // how many ran at the last look
	over    bool // the last look counted more devices than max: told once
}

// slots are the daemon's machine slots.
type slots struct {
	byName map[string]*slot
	notice func(body string) // tells the Human (core.HostNotice)
	warn   func(msg string, args ...any)
	now    func() time.Time
	gate   *loadGate // nil: a slot gives all its places at once

	mu        sync.Mutex // next, lastGiven, loadErr; taken after a slot's mu, never before
	next      uint64
	lastGiven time.Time // when the last place was given, in any slot
	loadErr   bool      // a failed load reading was warned about
}

func newSlots(limits map[string]int, kinds map[string]deviceKind, gate *loadGate, notice func(string), warn func(string, ...any)) *slots {
	s := &slots{byName: map[string]*slot{}, notice: notice, warn: warn, now: time.Now, gate: gate}
	for name, max := range limits {
		s.byName[name] = &slot{name: name, max: max, kind: kinds[name], seen: map[string]*seenDevice{}, devices: -1}
	}
	return s
}

// acquire gives key a place in slot name now, or puts it in line (grant is called when its place
// is free). It reports false for a slot config.yaml does not have.
func (s *slots) acquire(ctx context.Context, name string, key any, who string, pid int, grant func()) (proto.SlotAcquireResult, bool) {
	sl := s.byName[name]
	if sl == nil {
		return proto.SlotAcquireResult{}, false
	}
	s.mu.Lock()
	s.next++
	c := &slotClient{key: key, id: s.next, who: who, pid: pid, since: s.now(), grant: grant}
	s.mu.Unlock()
	sl.mu.Lock()
	defer sl.mu.Unlock()
	var r proto.SlotAcquireResult
	if len(sl.waiting) == 0 {
		r.Granted, r.Why = s.mayGive(sl)
	} else {
		r.Why = "in line"
	}
	if r.Granted {
		s.give(ctx, sl, c)
	} else {
		r.Ahead = len(sl.waiting)
		sl.waiting = append(sl.waiting, c)
	}
	r.Slot = sl.view()
	return r, true
}

// mayGive says whether sl may give a place now (sl.mu held), and else why not. A yes is counted as
// given: the caller gives it.
func (s *slots) mayGive(sl *slot) (bool, string) {
	if len(sl.holders) >= sl.max {
		return false, fmt.Sprintf("%d of %d places held", len(sl.holders), sl.max)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if len(sl.holders) > 0 && s.gate != nil {
		if wait := s.gate.settle - now.Sub(s.lastGiven); wait > 0 {
			return false, fmt.Sprintf("the machine settles: next place in %s at the earliest", wait.Round(time.Second))
		}
		l, err := s.gate.measure()
		switch {
		case err != nil:
			if !s.loadErr { // places by number alone, as with no load limits
				s.warn("slot load", "err", err)
				s.loadErr = true
			}
		case s.gate.cpu > 0 && l.CPU > s.gate.cpu:
			return false, fmt.Sprintf("CPU load %.2f per core, over %.2f", l.CPU, s.gate.cpu)
		case s.gate.memory > 0 && l.Memory > s.gate.memory:
			return false, fmt.Sprintf("memory %.0f%% in use, over %.0f%%", 100*l.Memory, 100*s.gate.memory)
		}
	}
	s.lastGiven = now
	return true, ""
}

// give makes c a holder of sl (sl.mu held), after a look at the devices: what runs now was booted
// before c came.
func (s *slots) give(ctx context.Context, sl *slot, c *slotClient) {
	s.look(ctx, sl)
	c.since = s.now()
	sl.holders = append(sl.holders, c)
}

// giveWaiting gives the places sl may give now to the first in line (sl.mu held).
func (s *slots) giveWaiting(ctx context.Context, sl *slot) {
	for len(sl.waiting) > 0 {
		if ok, _ := s.mayGive(sl); !ok {
			return
		}
		next := sl.waiting[0]
		sl.waiting = sl.waiting[1:]
		s.give(ctx, sl, next)
		next.grant()
	}
}

// retry gives the places the load allows now in every slot with a line, every slotRetryEvery until
// ctx ends.
func (s *slots) retry(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(slotRetryEvery):
		}
		s.retryOnce(ctx)
	}
}

func (s *slots) retryOnce(ctx context.Context) {
	for _, sl := range s.byName {
		sl.mu.Lock()
		s.giveWaiting(ctx, sl)
		sl.mu.Unlock()
	}
}

// drop ends key's place or its wait, in every slot: its connection closed. A holder's devices
// whose owners are all done are shut down, then the next in line get the free places. While the
// daemon stops (ctx done), the place only ends: its command goes on with its devices, and the
// ones in line, whose connections close too, get nothing.
func (s *slots) drop(ctx context.Context, key any) {
	for _, sl := range s.byName {
		sl.mu.Lock()
		sl.waiting = slices.DeleteFunc(sl.waiting, func(c *slotClient) bool { return c.key == key })
		i := slices.IndexFunc(sl.holders, func(c *slotClient) bool { return c.key == key })
		if i < 0 || ctx.Err() != nil {
			if i >= 0 {
				sl.holders = slices.Delete(sl.holders, i, i+1)
			}
			sl.mu.Unlock()
			continue
		}
		s.look(ctx, sl) // what it may have booted since the last look is marked as its own
		gone := sl.holders[i]
		sl.holders = slices.Delete(sl.holders, i, i+1)
		for _, d := range sl.seen {
			if !d.owners[gone.id] {
				continue
			}
			delete(d.owners, gone.id)
			if len(d.owners) == 0 && d.booted {
				d.booted = false // asked once; it stays seen until it is gone
				if err := sl.kind.shutdown(ctx, d.device); err != nil {
					s.warn("slot shutdown", "slot", sl.name, "device", d.Name, "err", err)
				} else {
					sl.devices-- // as ps shows it until the next look
				}
			}
		}
		s.giveWaiting(ctx, sl)
		sl.mu.Unlock()
	}
}

// look reads the devices of sl's kind (sl.mu held): a device seen for the first time is marked with
// the holders since the last look, one gone is forgotten, and a count over max is told once.
func (s *slots) look(ctx context.Context, sl *slot) {
	if sl.kind == nil {
		return
	}
	list, err := sl.kind.list(ctx)
	if err != nil {
		s.warn("slot devices", "slot", sl.name, "err", err)
		return
	}
	now := map[string]bool{}
	for _, d := range list {
		now[d.ID] = true
		if _, ok := sl.seen[d.ID]; ok {
			continue
		}
		owners := map[uint64]bool{}
		for _, h := range sl.holders {
			if !d.Traced || h.pid == d.StartedBy {
				owners[h.id] = true
			}
		}
		sl.seen[d.ID] = &seenDevice{device: d, owners: owners, booted: len(owners) > 0}
	}
	maps.DeleteFunc(sl.seen, func(id string, _ *seenDevice) bool { return !now[id] })
	sl.devices = len(list)
	over := len(list) > sl.max
	if over && !sl.over {
		names := make([]string, len(list))
		for i, d := range list {
			names[i] = d.Name
		}
		slices.Sort(names)
		s.notice(fmt.Sprintf("%d %s devices run, more than slots.%s allows (%d): %s. One started outside `piggery slot run %s` holds no place; shut down the ones not in use.",
			len(list), sl.name, sl.name, sl.max, strings.Join(names, ", "), sl.name))
	}
	sl.over = over
}

// watch looks at the devices of every device slot now and every slotWatchEvery until ctx ends.
func (s *slots) watch(ctx context.Context) {
	for {
		s.watchOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(slotWatchEvery):
		}
	}
}

// watchOnce looks at the devices of every device slot.
func (s *slots) watchOnce(ctx context.Context) {
	for _, sl := range s.byName {
		if sl.kind == nil {
			continue
		}
		sl.mu.Lock()
		s.look(ctx, sl)
		sl.mu.Unlock()
	}
}

// load is the machine's load and its limits as ps shows them; nil with no load limits, or where
// the load cannot be read.
func (s *slots) load() *proto.MachineLoad {
	if s.gate == nil || len(s.byName) == 0 {
		return nil
	}
	l, err := s.gate.measure()
	if err != nil {
		return nil
	}
	return &proto.MachineLoad{CPU: l.CPU, Memory: l.Memory, MaxCPU: s.gate.cpu, MaxMemory: s.gate.memory}
}

// list is every slot as ps shows it, by name.
func (s *slots) list() []proto.Slot {
	out := make([]proto.Slot, 0, len(s.byName))
	for _, name := range slices.Sorted(maps.Keys(s.byName)) {
		sl := s.byName[name]
		sl.mu.Lock()
		out = append(out, sl.view())
		sl.mu.Unlock()
	}
	return out
}

// view is sl as the wire shows it (sl.mu held).
func (sl *slot) view() proto.Slot {
	v := proto.Slot{Name: sl.name, Max: sl.max, Holders: []proto.SlotHolder{}, Waiting: []proto.SlotHolder{}, Devices: -1}
	if sl.kind != nil {
		v.Devices = sl.devices
	}
	for _, c := range sl.holders {
		v.Holders = append(v.Holders, proto.SlotHolder{Who: c.who, PID: c.pid, Since: c.since.UnixMilli()})
	}
	for _, c := range sl.waiting {
		v.Waiting = append(v.Waiting, proto.SlotHolder{Who: c.who, PID: c.pid, Since: c.since.UnixMilli()})
	}
	return v
}

// slotCard is what every role card says of the machine slots (nothing when there are none): which
// there are, and that heavy work runs inside one.
func slotCard(limits map[string]int) string {
	if len(limits) == 0 {
		return ""
	}
	var names []string
	for _, n := range slices.Sorted(maps.Keys(limits)) {
		names = append(names, fmt.Sprintf("`%s` (up to %d at once)", n, limits[n]))
	}
	var b strings.Builder
	b.WriteString("\n## Machine slots\nThis machine is shared by every team. It limits heavy work with slots: " + strings.Join(names, ", ") + ".\n")
	b.WriteString("Run such work inside its slot, as one command from start to end: `piggery slot run <slot> -- <command>`. It waits its turn, longer while the machine is busy (run it in the background when the wait may be long), runs the command, and gives the place back when the command ends.\n")
	if limits["android"] > 0 || limits["ios"] > 0 {
		b.WriteString("Anything that boots an Android emulator goes in `android`, an iOS Simulator in `ios`, with the tests that use it: an emulator or simulator booted inside the command is shut down when it ends. Do not boot one outside a slot.\n")
	}
	return b.String()
}
