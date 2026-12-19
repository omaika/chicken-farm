package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sting8k/piggery/internal/driver/local"
	"github.com/sting8k/piggery/internal/proto"
	"github.com/sting8k/piggery/internal/server"
)

// An agy session's SessionStart hook identifies it through the daemon on a connection that ends
// with the hook: the session stays live after it (the hook's connection is not the session's), so
// its next hook finds it instead of rejoining a session the daemon took for gone.
func TestAgySessionStartHookLeavesSessionLive(t *testing.T) {
	dir, err := os.MkdirTemp(shortTemp(), "pg") // short: unix socket paths are limited on macOS
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, server.Config{Dir: dir}) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if c, err := Dial(dir, false); err == nil {
			c.Close()
			break
		} else if time.Now().After(deadline) {
			t.Fatal("server did not come up")
		}
	}
	// This process plays agy: the daemon accepts its connections as the host's.
	hostID := fmt.Sprintf("agy:%d:%d", os.Getpid(), local.ProcessStartTime(os.Getpid()))
	old := sessionHost
	sessionHost = func(...string) string { return hostID }
	t.Cleanup(func() { sessionHost = old })
	t.Setenv("PIGGERY_ID", "")
	t.Setenv("PIGGERY_TOKEN", "")
	t.Setenv("PIGGERY_DISABLED", "")

	start := readAgyHooks(t, "hooks-session.jsonl")[0]
	var in map[string]any
	if err := json.Unmarshal(start.Input, &in); err != nil {
		t.Fatal(err)
	}
	in["cwd"], _ = filepath.EvalSymlinks(t.TempDir())
	raw, _ := json.Marshal(in)
	e := &env{dir: dir, stdout: io.Discard}
	e.runHook("agy", start.Event, bytes.NewReader(raw), io.Discard)

	state := func() string { // ps lists no gone solo
		var out, errOut bytes.Buffer
		if code := Main(dir, []string{"ps", "--json"}, &out, &errOut); code != 0 {
			t.Fatalf("ps: exit %d\n%s", code, errOut.String())
		}
		var r proto.PsResult
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if len(r.State.Solos) != 1 {
			return "gone"
		}
		return r.State.Solos[0].State
	}
	// The hook's connection closes as it returns; the daemon handles that a moment later.
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if s := state(); s == "gone" {
			t.Fatal("after its SessionStart hook the session is gone (taken as ended when the hook's connection closed)")
		}
	}
}
