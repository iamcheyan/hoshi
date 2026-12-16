//go:build linux

package tabs

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestNestedRunExit(t *testing.T) {
	if os.Getenv("HOSHI_NESTED_HELPER") == "1" {
		c := &fakeController{}
		c.tick = func() bool { return true }
		if err := Run(context.Background(), os.Stdin, os.Stdout, c); err != nil {
			os.Exit(2)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestNestedRunExit$")
	cmd.Env = append(os.Environ(), "HOSHI_NESTED_HELPER=1")
	master, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	go io.Copy(io.Discard, master)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("nested terminal reader failed to cancel")
	}
}

func TestCloseWithBlockedPTYInput(t *testing.T) {
	s, err := Start(context.Background(), "/bin/sh", []string{"-c", "stty -echo; printf ready; sleep 60"}, "", nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(s.Render(), "ready") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(s.Render(), "ready") {
		t.Fatal("child not ready")
	}
	go s.SendText(strings.Repeat("x", 1<<20))
	time.Sleep(100 * time.Millisecond)
	done := make(chan struct{})
	go func() { _ = s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close blocked with saturated PTY input")
	}
}
