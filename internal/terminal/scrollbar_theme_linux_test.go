//go:build linux

package terminal

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/theme"
	"golang.org/x/sys/unix"
)

func TestScrollbarThemeSwitchPTY(t *testing.T) {
	old := theme.Current()
	defer theme.SetTheme(old)
	theme.Set("default")
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	p := DefaultBrowserPolicy()
	e.Color, e.ModalEditing, e.BrowserPolicy = true, true, &p
	e.Transcript = func(int) string {
		var rows []string
		for i := 0; i < 80; i++ {
			rows = append(rows, fmt.Sprintf("theme-line-%03d", i))
		}
		return strings.Join(rows, "\n")
	}
	done := make(chan struct{})
	go func() { _, _ = e.Read(nil, nil, nil); close(done) }()
	waitForPTYSequence(t, master, "theme-line-079")
	theme.Set("blue")
	_, _ = unix.Write(master, []byte{21})
	frame := waitForPTYSequence(t, master, "theme-line-050")
	want := "\x1b[0;" + theme.Current().ScrollbarTrackBG + "m"
	if !strings.Contains(frame, want) {
		t.Fatalf("new theme scrollbar style %q absent from frame", want)
	}
	_, _ = unix.Write(master, []byte("iok\r"))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("editor did not exit")
	}
}
