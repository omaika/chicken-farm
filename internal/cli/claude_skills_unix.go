//go:build !windows

package cli

import "os"

// linkDir makes dst a symlink to the directory src.
var linkDir = os.Symlink

// linkTarget is where the link at path (fi: its Lstat) points; false when it is no link.
func linkTarget(path string, fi os.FileInfo) (string, bool) {
	if fi.Mode()&os.ModeSymlink == 0 {
		return "", false
	}
	t, err := os.Readlink(path)
	return t, err == nil
}
