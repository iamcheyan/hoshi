//go:build unix

package images

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestReadRejectsFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fifo")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if _, err := Read(path, 100, 2000); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("unexpected FIFO result: %v", err)
	}
}
