//go:build windows

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// linkDir makes dst a directory junction to src: unlike a symlink it needs neither administrator
// rights nor Developer Mode. mklink is a cmd.exe builtin.
var linkDir = func(src, dst string) error {
	out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", dst, src).CombinedOutput()
	if err != nil {
		return fmt.Errorf("mklink /J: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// linkTarget is where the symlink or junction at path (fi: its Lstat) points; false when it is
// neither. Go reports a junction as irregular, not as a symlink, and reads its target with Readlink.
func linkTarget(path string, fi os.FileInfo) (string, bool) {
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
		return "", false
	}
	t, err := os.Readlink(path)
	if err != nil {
		return "", false
	}
	return strings.TrimPrefix(t, `\??\`), true
}
