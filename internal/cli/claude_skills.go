package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sting8k/piggery/manifests"
)

// piggery's skills (manifests.SkillsDir) are named in role cards by path, which works in every
// harness. Claude Code also lists the skills in its own skills directory; setup claude puts a link
// there to each of piggery's, so Claude's list and the role cards read one copy, updated by piggery.
// A link is a symlink, or on Windows a directory junction (no privilege needed); where neither can
// be made, a copy marked with copyMarker, which the next setup brings up to date.

// copyMarker marks a skill directory setup claude copied (not linked): only such copies and links
// into the library are piggery's to replace or remove.
const copyMarker = ".piggery-copy"

// claudeSkillsDir is Claude's user skills directory (CLAUDE_CONFIG_DIR, else ~/.claude).
func claudeSkillsDir() string {
	return filepath.Join(filepath.Dir(claudeSettingsPath()), "skills")
}

// librarySkills are the skills in home's library: directories with a SKILL.md, by name.
func librarySkills(home string) []string {
	ents, err := os.ReadDir(manifests.SkillsDir(home))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(manifests.SkillsDir(home), e.Name(), manifests.SkillFile)); err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

// skillEntry is what dst holds for a skill: nothing, a link to src, a copy of setup's, or the
// Human's own (a link elsewhere, or a directory with no marker).
type skillEntry int

const (
	skillAbsent skillEntry = iota
	skillLinked
	skillCopied
	skillOwn
)

func entryOf(src, dst string) skillEntry {
	fi, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return skillAbsent
	}
	if err != nil {
		return skillOwn
	}
	if target, ok := linkTarget(dst, fi); ok {
		if samePath(target, src) {
			return skillLinked
		}
		return skillOwn
	}
	if _, err := os.Stat(filepath.Join(dst, copyMarker)); fi.IsDir() && err == nil {
		return skillCopied
	}
	return skillOwn
}

// syncClaudeSkills makes claude (Claude's skills directory) show every skill of home's library:
// a link where there is none, a link instead of a copy identical to the library's, a copy brought
// up to date. The Human's own entries are kept, and named in kept.
func syncClaudeSkills(home, claude string) (did, kept []string, err error) {
	names := librarySkills(home)
	if len(names) == 0 {
		return nil, nil, nil
	}
	if err := os.MkdirAll(claude, 0o700); err != nil {
		return nil, nil, err
	}
	for _, n := range names {
		src, dst := filepath.Join(manifests.SkillsDir(home), n), filepath.Join(claude, n)
		switch entryOf(src, dst) {
		case skillLinked:
			continue
		case skillCopied:
			if sameTree(src, dst) {
				continue
			}
			if err := os.RemoveAll(dst); err != nil {
				return did, kept, err
			}
		case skillOwn:
			if fi, err := os.Lstat(dst); err != nil || !fi.IsDir() || !sameTree(src, dst) {
				kept = append(kept, fmt.Sprintf("%s (your own; remove it to use piggery's)", dst))
				continue
			}
			if err := os.RemoveAll(dst); err != nil { // the same files as the library's: nothing is lost
				return did, kept, err
			}
		}
		how, err := placeSkill(src, dst)
		if err != nil {
			return did, kept, fmt.Errorf("skill %s: %w", n, err)
		}
		did = append(did, how+" "+dst)
	}
	return did, kept, nil
}

// placeSkill links dst to src, else copies src there with the marker; it says which.
func placeSkill(src, dst string) (string, error) {
	if err := linkDir(src, dst); err == nil {
		return "linked", nil
	}
	if err := copyTree(src, dst); err != nil {
		os.RemoveAll(dst)
		return "", err
	}
	return "copied (no link could be made)", os.WriteFile(filepath.Join(dst, copyMarker), []byte(src+"\n"), 0o600)
}

// unlinkClaudeSkills removes from claude the links into home's library and setup's copies.
func unlinkClaudeSkills(home, claude string) ([]string, error) {
	var did []string
	for _, n := range librarySkills(home) {
		src, dst := filepath.Join(manifests.SkillsDir(home), n), filepath.Join(claude, n)
		var err error
		switch entryOf(src, dst) {
		case skillLinked:
			err = os.Remove(dst) // the link only, never what it points to
		case skillCopied:
			err = os.RemoveAll(dst)
		default:
			continue
		}
		if err != nil {
			return did, err
		}
		did = append(did, "removed "+dst)
	}
	return did, nil
}

// claudeSkillsMissing are the library's skills Claude's directory has no link or copy of.
func claudeSkillsMissing(home, claude string) []string {
	var out []string
	for _, n := range librarySkills(home) {
		e := entryOf(filepath.Join(manifests.SkillsDir(home), n), filepath.Join(claude, n))
		if e == skillAbsent {
			out = append(out, n)
		}
	}
	return out
}

// sameTree reports whether directories a and b hold the same files with the same bytes, leaving
// out the copy marker and Finder's .DS_Store.
func sameTree(a, b string) bool {
	fa, errA := treeFiles(a)
	fb, errB := treeFiles(b)
	if errA != nil || errB != nil || len(fa) != len(fb) {
		return false
	}
	for p, x := range fa {
		if y, ok := fb[p]; !ok || !bytes.Equal(x, y) {
			return false
		}
	}
	return true
}

func treeFiles(root string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if n := d.Name(); n == copyMarker || n == ".DS_Store" {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		b, err := os.ReadFile(p)
		out[filepath.ToSlash(rel)] = b
		return err
	})
	return out, err
}

// copyTree copies the regular files of src under dst.
func copyTree(src, dst string) error {
	files, err := treeFiles(src)
	if err != nil {
		return err
	}
	rels := make([]string, 0, len(files))
	for r := range files {
		rels = append(rels, r)
	}
	sort.Strings(rels)
	for _, r := range rels {
		p := filepath.Join(dst, filepath.FromSlash(r))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, files[r], 0o600); err != nil {
			return err
		}
	}
	return nil
}
