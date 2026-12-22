//go:build !windows

package assurance

import (
	"os"
	"testing"
)

func shareWithEveryone(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
}
