//go:build linux

package terminal

import (
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestSetupSelectorUsesPopupWithoutComposer(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		index     int
		cancelled bool
	}{{"select", "\x1b[B\r", 1, false}, {"cancel", "\x1b", -1, true}} {
		t.Run(tc.name, func(t *testing.T) {
			master, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY, 0)
			if err != nil {
				t.Skip(err)
			}
			defer unix.Close(master)
			if err := unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
				t.Fatal(err)
			}
			n, err := unix.IoctlGetInt(master, unix.TIOCGPTN)
			if err != nil {
				t.Fatal(err)
			}
			slave, err := os.OpenFile("/dev/pts/"+itoa(n), os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer slave.Close()
			if err := unix.IoctlSetWinsize(master, unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
				t.Fatal(err)
			}
			var out lockedOutput
			e := New(slave, &out)
			type result struct {
				index int
				err   error
			}
			done := make(chan result, 1)
			go func() { i, err := e.SelectSetup("First use", []string{"Ollama", "Bedrock"}); done <- result{i, err} }()
			for deadline := time.Now().Add(time.Second); !strings.Contains(out.String(), "First use"); {
				if time.Now().After(deadline) {
					t.Fatal("popup not drawn")
				}
				time.Sleep(time.Millisecond)
			}
			if !strings.Contains(out.String(), "╭") {
				t.Fatal("missing popup border")
			}
			_, _ = unix.Write(master, []byte(tc.key))
			select {
			case got := <-done:
				if got.index != tc.index || (got.err != nil) != tc.cancelled {
					t.Fatalf("got %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("selector did not finish")
			}
		})
	}
}
