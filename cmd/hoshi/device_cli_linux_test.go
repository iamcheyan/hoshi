//go:build linux

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestCLIDeviceLoginInteractivePopup(t *testing.T) {
	t.Setenv("TERM", "xterm")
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
	slave, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	if err := unix.IoctlSetWinsize(master, unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		result <- cliDeviceLogin(context.Background(), slave, slave, "state", "Codex", func(ctx context.Context, _ string, _ *http.Client, display func(string, string)) error {
			display("https://example.test", "test-code")
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	if err := unix.SetNonblock(master, true); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(output.String(), "test-code") && time.Now().Before(deadline) {
		buf := make([]byte, 4096)
		n, _ := unix.Read(master, buf)
		if n > 0 {
			output.Write(buf[:n])
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(output.String(), "╭") || !strings.Contains(output.String(), "test-code") {
		t.Fatalf("missing popup: %q", output.String())
	}
	if _, err := unix.Write(master, []byte{27}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("login did not cancel")
	}
}
