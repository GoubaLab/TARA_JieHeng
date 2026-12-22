//go:build !windows

package assurance

import (
	"fmt"
	"io/fs"
	"os"
)

func ownerOnly(_ string, info fs.FileInfo) (bool, error) {
	return info.Mode().Perm()&0077 == 0, nil
}

func createPrivateFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
}

func restrictFile(path string) error { return os.Chmod(path, 0600) }

// restrictDir: os.Mkdir and os.MkdirAll already created it 0700 (less the umask).
func restrictDir(string) error { return nil }

// PrivateFileHint tells the user how to make path private.
func PrivateFileHint(path string) string {
	return fmt.Sprintf("可运行 chmod 600 %q", path)
}
