//go:build linux

package terminal

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/tabs"
	"golang.org/x/sys/unix"
)

type scrollTestController struct{ session *tabs.Session }

func (c *scrollTestController) Views() ([]tabs.View, string) {
	return []tabs.View{{ID: "one", Name: "one", Open: true, Session: c.session}}, "one"
}
func (c *scrollTestController) Action(string, string) {}
func (c *scrollTestController) Resize(w, h int)       { _ = c.session.Resize(w, h) }
func (c *scrollTestController) Tick() bool            { return false }

func TestControlPageThroughTabHostPTY(t *testing.T) {
	if os.Getenv("HOSHI_SCROLL_TEST_CHILD") == "1" {
		e := New(os.Stdin, os.Stdout)
		p := DefaultBrowserPolicy()
		e.ModalEditing, e.BrowserPolicy = true, &p
		e.InAltScreen, e.ComposerRows = true, 1
		e.Transcript = func(int) string {
			var lines []string
			for i := 0; i < 80; i++ {
				lines = append(lines, fmt.Sprintf("tab-line-%03d", i))
			}
			return strings.Join(lines, "\n")
		}
		_, _ = e.Read(nil, nil, nil)
		return
	}
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 80, Row: 24}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := tabs.Start(ctx, os.Args[0], []string{"-test.run=^TestControlPageThroughTabHostPTY$"}, "", []string{"HOSHI_SCROLL_TEST_CHILD=1"}, 80, 23)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	done := make(chan error, 1)
	go func() { done <- tabs.Run(ctx, slave, slave, &scrollTestController{session: s}) }()
	waitForPTYSequence(t, master, "tab-line-079")
	if _, err = unix.Write(master, []byte{21}); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "tab-line-050")
	if _, err = unix.Write(master, []byte{4}); err != nil {
		t.Fatal(err)
	}
	waitForPTYSequence(t, master, "tab-line-079")
	_, _ = unix.Write(master, []byte("iok\r"))
	select {
	case <-s.Done:
	case <-time.After(3 * time.Second):
		t.Fatal("tab child unresponsive after Ctrl+D")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("tab host did not stop")
	}
}
