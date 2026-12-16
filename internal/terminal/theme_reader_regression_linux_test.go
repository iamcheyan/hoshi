//go:build linux

package terminal

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/theme"
	"golang.org/x/sys/unix"
)

func TestStandaloneFullscreenReaderAppliesThemeWithoutInputPTY(t *testing.T) {
	old := theme.Current()
	defer theme.SetTheme(old)
	theme.Set("default")
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	p := DefaultBrowserPolicy()
	e.Color, e.InAltScreen, e.LiveTranscript, e.BrowserPolicy = true, true, true, &p
	e.resumeReader = &transcriptView{fullscreenReading: true, row: -1, policy: p}
	var pending atomic.Bool
	applied := make(chan struct{}, 1)
	e.OnThemeTick = func() bool {
		if !pending.Swap(false) {
			return false
		}
		theme.Set("blue")
		applied <- struct{}{}
		return true
	}
	e.Transcript = func(int) string {
		var b strings.Builder
		for i := 0; i < 80; i++ {
			fmt.Fprintf(&b, "reader-line-%03d\n", i)
		}
		return b.String()
	}
	done := make(chan error, 1)
	go func() { done <- e.BrowseTranscript(e.Transcript) }()
	waitForPTYSequence(t, master, "reader-line-")
	pending.Store(true)
	select {
	case <-applied:
	case <-time.After(time.Second):
		t.Error("fullscreen reader did not process pending theme")
	}
	if theme.Current().Name == "blue" {
		waitForPTYSequence(t, master, "\x1b[0;"+theme.Blue().ScrollbarTrackBG+"m")
	}
	_, _ = unix.Write(master, []byte("q"))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not exit")
	}
}
