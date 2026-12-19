package server_test

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sting8k/piggery/internal/cli"
	"github.com/sting8k/piggery/internal/proto"
)

// slot run waits while the slot's one place is held, gets it (a push on its own connection) when
// the holder's connection closes, runs its command, and exits with the command's code.
func TestSlotRunWaitsForThePlace(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := startServerWith(t, "slots: {e2e: 1}\n")
	holder := dial(t, dir)
	var r proto.SlotAcquireResult
	if _, err := holder.CallInto(proto.VerbSlotAcquire, proto.SlotAcquireArgs{Name: "e2e", PID: 1}, &r); err != nil || !r.Granted {
		t.Fatalf("first acquire: %+v, %v: want granted", r, err)
	}
	var out, errb bytes.Buffer
	code := make(chan int, 1)
	go func() {
		code <- cli.Main(dir, []string{"slot", "run", "e2e", "--", "sh", "-c", "echo ran; exit 3"}, &out, &errb)
	}()

	look := dial(t, dir)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var res proto.SlotsResult
		if _, err := look.CallInto(proto.VerbSlots, nil, &res); err != nil {
			t.Fatal(err)
		}
		if len(res.Slots) == 1 && len(res.Slots[0].Waiting) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("slot run never waited: %+v", res)
		}
	}
	select {
	case c := <-code:
		t.Fatalf("slot run ended (%d) while the place was held: %s", c, errb.String())
	case <-time.After(200 * time.Millisecond):
	}
	holder.Close()
	select {
	case c := <-code:
		if c != 3 || out.String() != "ran\n" || !strings.Contains(errb.String(), "waiting, 0 ahead (1 of 1 places held); held by pid 1") {
			t.Fatalf("exit %d, stdout %q, stderr %q: want 3, the command's output, the wait told", c, out.String(), errb.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("slot run did not get the place given back")
	}
}

// Ctrl-C ends the command slot run runs: it starts with SIGINT's default action, not ignored
// (a command that starts with SIGINT ignored, such as a shell script, cannot take it back).
func TestSlotRunCommandKeepsCtrlC(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil || runtime.GOOS == "windows" {
		t.Skip("no sh, or no SIGINT")
	}
	dir := startServerWith(t, "slots: {e2e: 1}\n")
	var out, errb bytes.Buffer
	if c := cli.Main(dir, []string{"slot", "run", "e2e", "--", "sh", "-c", "kill -INT $$; exit 0"}, &out, &errb); c != 130 {
		t.Fatalf("exit %d, stderr %q: want 130, the command ended by its SIGINT", c, errb.String())
	}
}

// slot run gives its command PIGGERY_SLOT_PID, its own pid, the pid its place is held with: an
// emulator the command starts keeps it, and the daemon shuts down only such ones when it ends.
func TestSlotRunMarksItsCommand(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := startServerWith(t, "slots: {e2e: 1}\n")
	var out, errb bytes.Buffer
	if c := cli.Main(dir, []string{"slot", "run", "e2e", "--", "sh", "-c", `printf %s "$PIGGERY_SLOT_PID"`}, &out, &errb); c != 0 || out.String() != strconv.Itoa(os.Getpid()) {
		t.Fatalf("exit %d, PIGGERY_SLOT_PID %q, stderr %q: want this process's pid %d", c, out.String(), errb.String(), os.Getpid())
	}
}
