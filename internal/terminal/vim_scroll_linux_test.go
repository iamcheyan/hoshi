//go:build linux

package terminal

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestModalControlPageKeysPTY(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &policy
	var lines []string
	for i := 0; i < 80; i++ {
		lines = append(lines, fmt.Sprintf("unique-line-%03d", i))
	}
	e.Transcript = func(int) string { return strings.Join(lines, "\n") }
	done := make(chan struct{})
	go func() { _, _ = e.Read(nil, nil, nil); close(done) }()
	waitForPTYSequence(t, master, "unique-line-079")
	for _, tc := range []struct {
		key  byte
		want string
	}{{21, "unique-line-050"}, {2, "unique-line-030"}, {6, "unique-line-050"}, {4, "unique-line-079"}} {
		if _, err := unix.Write(master, []byte{tc.key}); err != nil {
			t.Fatal(err)
		}
		waitForPTYSequence(t, master, tc.want)
	}
	_, _ = unix.Write(master, []byte("iok\r"))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("editor did not exit")
	}
}
