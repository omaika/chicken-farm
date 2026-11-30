package local

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// treeOf maps every file under dir to its content (and size), to compare a directory before and
// after.
func treeOf(t *testing.T, dir string) (map[string]string, int64) {
	t.Helper()
	out, total := map[string]string{}, int64(0)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = string(b)
		total += int64(len(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, total
}

// A participant with four runs whose current one (run_id) is neither the newest file nor the last
// by name: a dry run touches no byte and reports what the real one then frees, to the byte; the
// real one keeps the current run's log and no other; cutting again frees nothing.
func TestTrimLogsDryRunTouchesNothingAndFreedIsWhatWentOff(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs", "w1")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	var big strings.Builder
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&big, "{\"type\":\"turn_end\",\"n\":%d}\n", i)
	}
	now := time.Now()
	for i, r := range []string{"r1", "r2", "r3", "r4"} { // r2 is current; r4 is the newest, r3 the last by name but one
		body := "{\"type\":\"turn_end\"}\n"
		if r == "r2" {
			body = big.String()
		}
		for ext, content := range map[string]string{".jsonl": body, ".stderr": strings.Repeat("err\n", 40000)} {
			p := filepath.Join(logs, r+ext)
			if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(p, now, now.Add(time.Duration(i-5)*24*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	before, sizeBefore := treeOf(t, dir)

	dryFreed, err := TrimLogs(dir, "w1", "r2", true)
	if err != nil || dryFreed <= 0 {
		t.Fatalf("dry TrimLogs = %d, %v", dryFreed, err)
	}
	if after, _ := treeOf(t, dir); !sameTree(before, after) {
		t.Fatal("a dry run changed the directory")
	}

	freed, err := TrimLogs(dir, "w1", "r2", false)
	after, sizeAfter := treeOf(t, dir)
	if err != nil || freed != dryFreed || freed != sizeBefore-sizeAfter {
		t.Fatalf("freed %d (dry said %d), the directory lost %d: %v", freed, dryFreed, sizeBefore-sizeAfter, err)
	}
	if len(after) != 2 || after[filepath.Join(logs, "r2.jsonl")] == "" || after[filepath.Join(logs, "r2.stderr")] == "" {
		t.Fatalf("kept %d files; want r2's log and stderr only", len(after))
	}
	if again, err := TrimLogs(dir, "w1", "r2", false); err != nil || again != 0 {
		t.Fatalf("cut again freed %d, %v", again, err)
	}
}

func sameTree(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// A worker resumed after gc chose it writes a new run's log in the same directory: gc, which still
// has the run it read before, leaves every log of it alone instead of deleting the new one.
func TestTrimLogsLeavesAWorkerThatRunsAgain(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs", "w1")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	for _, r := range []string{"r1", "r2"} {
		p := filepath.Join(logs, r+".jsonl")
		if err := os.WriteFile(p, []byte(strings.Repeat("{\"type\":\"turn_end\"}\n", 2000)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(logs, "r3.jsonl"), []byte("{\"type\":\"agent_start\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := treeOf(t, dir)
	if freed, err := TrimLogs(dir, "w1", "r2", false); err != nil || freed != 0 {
		t.Fatalf("TrimLogs = %d, %v; want nothing freed", freed, err)
	}
	if after, _ := treeOf(t, dir); !sameTree(before, after) {
		t.Fatal("the logs of a worker that runs again were changed")
	}
}
