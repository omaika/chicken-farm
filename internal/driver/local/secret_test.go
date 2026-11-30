package local

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/sting8k/piggery/internal/core"
)

// envCodec is the pi codec with a launch of its own: a shell that writes $SECRET_X to a file.
type envCodec struct {
	piCodec
	out string
}

func (c envCodec) launch(core.Spec) (launch, error) {
	return launch{cmd: "sh", args: []string{"-c", `printf %s "$SECRET_X" > "$OUT"`},
		env: []string{"SECRET_X=keyring:piggery-test", "OUT=" + c.out}}, nil
}

func (envCodec) started(context.Context, *worker, launch) error { return nil }

// A profile env value keyring:<name> reaches the worker as the secret stored under that name (the
// profile file holds only the name). With no such secret the run does not start, and the error
// says how to store it.
func TestEnvFromKeyring(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stub worker is a POSIX shell")
	}
	keyring.MockInit()
	dir := t.TempDir()
	out := filepath.Join(dir, "got")
	d := newWith(dir, Options{}, envCodec{piCodec: piCodec{dir: dir}, out: out})
	ctx := context.Background()
	spec := core.Spec{ParticipantID: "p1", RunID: "r1", Token: "tok", Cwd: dir}

	_, err := d.Start(ctx, spec)
	if err == nil || !strings.Contains(err.Error(), "piggery secret set piggery-test") {
		t.Fatalf("start with no secret: %v; want refused, naming piggery secret set", err)
	}
	if _, serr := os.Stat(out); serr == nil {
		t.Fatal("the worker ran without its secret")
	}

	if err := SetSecret("piggery-test", "s3cret value"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Start(ctx, spec); err != nil {
		t.Fatal(err)
	}
	defer d.Stop(ctx, "p1")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if b, _ := os.ReadFile(out); string(b) == "s3cret value" {
			return
		}
	}
	b, _ := os.ReadFile(out)
	t.Fatalf("worker got SECRET_X=%q; want the stored secret", b)
}
