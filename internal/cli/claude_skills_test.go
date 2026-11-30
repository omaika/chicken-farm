package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func writeSkill(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readSkill(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Claude sees piggery's skills through links into the library, so there is one copy: a skill not
// there yet is linked, a copy identical to the library's becomes a link, and what is the Human's
// own (a different copy, a link elsewhere) is kept and named. Removing takes out only piggery's
// links and leaves the Human's skills.
func TestClaudeSkillsLinkedFromTheLibrary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need Developer Mode on Windows; junctions are made by mklink")
	}
	home, claude, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	lib := filepath.Join(home, "skills")
	for _, n := range []string{"new", "same", "mine", "other"} {
		writeSkill(t, lib, n, "piggery's "+n)
	}
	writeSkill(t, claude, "same", "piggery's same")
	writeSkill(t, claude, "mine", "my own version")
	writeSkill(t, elsewhere, "other", "from elsewhere")
	if err := os.Symlink(filepath.Join(elsewhere, "other"), filepath.Join(claude, "other")); err != nil {
		t.Fatal(err)
	}

	did, kept, err := syncClaudeSkills(home, claude)
	if err != nil {
		t.Fatal(err)
	}
	if len(did) != 2 || len(kept) != 2 || !strings.Contains(strings.Join(kept, "\n"), "mine") || !strings.Contains(strings.Join(kept, "\n"), "other") {
		t.Fatalf("did %q, kept %q; want new and same linked, mine and other kept", did, kept)
	}
	for _, n := range []string{"new", "same"} {
		if fi, err := os.Lstat(filepath.Join(claude, n)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s is not a link: %v", n, err)
		}
	}
	if readSkill(t, claude, "mine") != "my own version" || readSkill(t, claude, "other") != "from elsewhere" {
		t.Fatal("the Human's own skills changed")
	}
	writeSkill(t, lib, "new", "piggery's new, updated")
	if got := readSkill(t, claude, "new"); got != "piggery's new, updated" {
		t.Fatalf("claude reads %q; want the library's current text", got)
	}
	if did, _, err := syncClaudeSkills(home, claude); err != nil || len(did) != 0 {
		t.Fatalf("second sync did %q, %v; want nothing", did, err)
	}

	if _, err := unlinkClaudeSkills(home, claude); err != nil {
		t.Fatal(err)
	}
	var left []string
	ents, _ := os.ReadDir(claude)
	for _, e := range ents {
		left = append(left, e.Name())
	}
	if !slices.Equal(left, []string{"mine", "other"}) || readSkill(t, lib, "new") == "" {
		t.Fatalf("after remove %v; want only the Human's mine and other, the library intact", left)
	}
}

// Where no link can be made (a volume or policy that refuses both kinds), each skill is copied with
// a marker; the next sync brings a changed skill up to date, and remove takes the copies out.
func TestClaudeSkillsCopiedWhenLinksFail(t *testing.T) {
	old := linkDir
	linkDir = func(string, string) error { return errors.New("no links here") }
	defer func() { linkDir = old }()
	home, claude := t.TempDir(), t.TempDir()
	lib := filepath.Join(home, "skills")
	writeSkill(t, lib, "a", "v1")

	if did, _, err := syncClaudeSkills(home, claude); err != nil || len(did) != 1 || readSkill(t, claude, "a") != "v1" {
		t.Fatalf("sync did %q, %v", did, err)
	}
	writeSkill(t, lib, "a", "v2")
	if did, _, err := syncClaudeSkills(home, claude); err != nil || len(did) != 1 || readSkill(t, claude, "a") != "v2" {
		t.Fatalf("resync did %q, %v; want the copy brought to v2", did, err)
	}
	if _, err := unlinkClaudeSkills(home, claude); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(claude, "a")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("copy left after remove: %v", err)
	}
}
