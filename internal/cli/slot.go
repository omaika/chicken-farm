package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/proto"
	"github.com/sting8k/piggery/internal/view"
)

// exitCode ends the CLI with this code and prints nothing: slot run passes on its command's.
type exitCode int

func (c exitCode) Error() string { return "exit " + strconv.Itoa(int(c)) }

func (e *env) errOut() io.Writer {
	if e.stderr == nil {
		return os.Stderr
	}
	return e.stderr
}

// slotRun is `piggery slot run <slot> -- <command>`: it waits for a place in the slot, runs the
// command with this terminal, gives the place back when it ends, and exits with its code. A slot
// config.yaml does not have limits nothing: the command runs at once, with a warning.
func (e *env) slotRun(args []string) error {
	i := slices.Index(args, "--")
	if i < 0 || i == len(args)-1 {
		return fmt.Errorf("%w: slot run <slot> -- <command> [args]", errUsage)
	}
	pos, err := parse(e.flags("slot run"), args[:i])
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("%w: slot run <slot> -- <command> [args]", errUsage)
	}
	name, command := pos[0], args[i+1:]
	held, err := e.slotWait(name)
	if err != nil {
		return err
	}
	var done atomic.Bool
	if held != nil {
		defer held.Close()
		go func() { // the daemon's end is the place's end: say so, the command goes on
			io.Copy(io.Discard, held.r)
			if !done.Load() {
				fmt.Fprintf(e.errOut(), "piggery slot %s: lost the daemon; the command goes on without its place\n", name)
			}
		}()
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, e.stdout, e.errOut()
	// An emulator the command starts keeps this in its environment: the daemon shuts down only the
	// ones of a command when it ends (server/devices.go).
	cmd.Env = append(os.Environ(), "PIGGERY_SLOT_PID="+strconv.Itoa(os.Getpid()))
	// Ctrl-C reaches the command from the terminal; a signal sent to this process alone is passed on.
	// SIGINT is caught and dropped, not ignored: an ignored signal stays ignored in the command.
	ints := make(chan os.Signal, 1)
	signal.Notify(ints, os.Interrupt)
	defer signal.Stop(ints)
	go func() {
		for range ints {
		}
	}()
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		for s := range sigs {
			cmd.Process.Signal(s)
		}
	}()
	err = cmd.Wait()
	done.Store(true)
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return err
	}
	code := ee.ExitCode()
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		code = 128 + int(ws.Signal())
	}
	if code <= 0 {
		code = 1
	}
	return exitCode(code)
}

// slotWait takes a place in slot name, waiting in line, and returns the connection that holds it;
// nil when config.yaml has no such slot. A daemon that goes away while it waits (a restart) is
// waited for again, at the end of the line.
func (e *env) slotWait(name string) (*Client, error) {
	a := proto.SlotAcquireArgs{Name: name, Participant: os.Getenv("PIGGERY_ID"), PID: os.Getpid()}
	if wd, err := os.Getwd(); err == nil {
		a.Cwd = wd
		if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(wd, home) {
			a.Cwd = "~" + strings.TrimPrefix(wd, home)
		}
	}
	for {
		c, err := Dial(e.dir, true)
		if err != nil {
			return nil, err
		}
		err = c.slotAcquire(a, func(r proto.SlotAcquireResult) {
			var who []string
			for _, h := range r.Slot.Holders {
				who = append(who, fmt.Sprintf("%s (%s)", h.Who, view.Ago(h.Since, time.Now())))
			}
			fmt.Fprintf(e.errOut(), "piggery slot %s: waiting, %d ahead (%s); held by %s\n", name, r.Ahead, r.Why, strings.Join(who, ", "))
		})
		if err == nil {
			return c, nil
		}
		c.Close()
		var ce *core.Error
		switch {
		case errors.As(err, &ce) && ce.Code == core.CodeNotFound:
			fmt.Fprintf(e.errOut(), "piggery slot %s: %s; running without a slot\n", name, ce.Message)
			return nil, nil
		case errors.As(err, &ce):
			return nil, err
		}
		fmt.Fprintf(e.errOut(), "piggery slot %s: lost the daemon while waiting (%v); waiting again\n", name, err)
		time.Sleep(time.Second)
	}
}

// slotAcquire asks for a place and reads until it is granted: in the answer, or in an EventSlot
// push, which may come before the answer (onWait is called for an answer that is not a grant).
// A daemon's error is a *core.Error; anything else is the connection's.
func (c *Client) slotAcquire(a proto.SlotAcquireArgs, onWait func(proto.SlotAcquireResult)) error {
	c.next++
	id := strconv.Itoa(c.next)
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	line, err := json.Marshal(proto.Request{ID: id, Verb: proto.VerbSlotAcquire, Args: raw})
	if err != nil {
		return err
	}
	if _, err := c.conn.Write(append(line, '\n')); err != nil {
		return err
	}
	for {
		b, err := c.r.ReadBytes('\n')
		if err != nil {
			return err
		}
		var f struct {
			proto.Response
			Event string `json:"event"`
		}
		if err := json.Unmarshal(b, &f); err != nil {
			return fmt.Errorf("bad frame: %w", err)
		}
		switch {
		case f.Event == proto.EventSlot:
			return nil
		case f.ID != id:
			continue
		case f.Error != nil:
			return f.Error
		}
		var r proto.SlotAcquireResult
		if err := json.Unmarshal(f.Result, &r); err != nil {
			return fmt.Errorf("bad response: %w", err)
		}
		if r.Granted {
			return nil
		}
		onWait(r)
	}
}

// slotList is `piggery slot ls`.
func (e *env) slotList(args []string) error {
	pos, err := parse(e.flags("slot ls"), args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return fmt.Errorf("%w: slot ls takes no arguments", errUsage)
	}
	c, err := Dial(e.dir, !e.noStart) // no auth: any shell of this user may look
	if err != nil {
		return err
	}
	defer c.Close()
	var res proto.SlotsResult
	raw, err := c.CallInto(proto.VerbSlots, nil, &res)
	if err != nil {
		return err
	}
	if e.json {
		fmt.Fprintln(e.stdout, string(raw))
		return nil
	}
	func(w io.Writer) {
		if len(res.Slots) == 0 {
			fmt.Fprintln(w, "no slots: add some to config.yaml, e.g. slots: {android: 3, ios: 3, e2e: 4}")
			return
		}
		if l := res.Load; l != nil {
			limit := func(v float64, f string) string {
				if v == 0 {
					return "off"
				}
				return fmt.Sprintf(f, v)
			}
			fmt.Fprintf(w, "load  %s (more than a first place while cpu <= %s, memory <= %s)\n", l, limit(l.MaxCPU, "%.2f"), limit(100*l.MaxMemory, "%.0f%%"))
		}
		now := time.Now()
		for _, s := range res.Slots {
			line := fmt.Sprintf("%s  %d/%d", s.Name, len(s.Holders), s.Max)
			if s.Devices >= 0 {
				line += fmt.Sprintf("  devices running: %d", s.Devices)
			}
			fmt.Fprintln(w, line)
			for _, h := range s.Holders {
				fmt.Fprintf(w, "  holds  %s, %s\n", h.Who, view.Ago(h.Since, now))
			}
			for _, h := range s.Waiting {
				fmt.Fprintf(w, "  waits  %s, %s\n", h.Who, view.Ago(h.Since, now))
			}
		}
	}(e.stdout)
	return nil
}
