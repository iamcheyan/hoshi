//go:build linux

package terminal

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestConfirmChallengeRejectsPretypedInput(t *testing.T) {
	for _, buffered := range []bool{false, true} {
		t.Run(map[bool]string{false: "terminal", true: "reader"}[buffered], func(t *testing.T) {
			master, slave := openScrollPTY(t)
			e := New(slave, slave)
			// Raw mode makes the pretyped byte available without a newline.
			state, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			raw := *state
			raw.Lflag &^= unix.ICANON | unix.ECHO
			if err := unix.IoctlSetTermios(int(slave.Fd()), unix.TCSETS, &raw); err != nil {
				t.Fatal(err)
			}
			defer unix.IoctlSetTermios(int(slave.Fd()), unix.TCSETS, state)
			if _, err := unix.Write(master, []byte("y")); err != nil {
				t.Fatal(err)
			}
			if buffered {
				if _, err := e.input.r.Peek(1); err != nil {
					t.Fatal(err)
				}
			}
			e.DiscardQueuedBusyInput()
			ok, err := e.ConfirmChallenge("permission", "code:")
			if err != nil || ok {
				t.Fatalf("pretyped y authorized: ok=%v err=%v", ok, err)
			}
		})
	}
}

func TestConfirmChallengeAcceptsFreshCode(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	notice := make(chan string, 1)
	e.ApprovalNotice = func(_ string, prompt string) {
		if prompt != "" {
			notice <- prompt
		}
	}
	result := make(chan bool, 1)
	go func() { ok, err := e.ConfirmChallenge("permission", "code:"); result <- ok && err == nil }()
	select {
	case prompt := <-notice:
		code := strings.TrimPrefix(prompt, "code: ")
		if len(code) != 32 {
			t.Fatalf("invalid challenge length: %d", len(code))
		}
		if _, err := unix.Write(master, []byte(code+"\r")); err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("no challenge")
	}
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("fresh challenge rejected")
		}
	case <-time.After(time.Second):
		t.Fatal("confirmation blocked")
	}
}
