//go:build linux

package terminal

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestDeviceLoginPopupCancelAndComplete(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
	}{{"cancel", true}, {"complete", false}} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openScrollPTY(t)
			if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
				t.Fatal(err)
			}
			e := New(slave, slave)
			result := make(chan error, 1)
			finished := make(chan bool, 1)
			go func() {
				_, cancelled := e.DeviceLoginPopup(context.Background(), "Sign in", "https://example.test/device", "TEST-CODE", "Waiting", "Y copy · Esc cancel", "https://example.test/device", "Copy request sent", "Copy failed", result)
				finished <- cancelled
			}()
			waitForPTYSequence(t, master, "TEST-CODE")
			for _, key := range []byte{'y', 'Y'} {
				if _, err := unix.Write(master, []byte{key}); err != nil {
					t.Fatal(err)
				}
				waitForPTYSequence(t, master, "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte("https://example.test/device"))+"\a")
			}
			if tc.cancel {
				if _, err := unix.Write(master, []byte{3}); err != nil {
					t.Fatal(err)
				}
			} else {
				result <- errors.New("finished")
			}
			select {
			case got := <-finished:
				if got != tc.cancel {
					t.Fatalf("cancelled = %v", got)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("popup did not close")
			}
		})
	}
}
