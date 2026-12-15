//go:build !windows

package tabs

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

// This subprocess is an actual raw-mode child of Session's PTY.
func TestHostPTYChild(t *testing.T) {
	if os.Getenv("HOSHI_HOST_PTY_HELPER") != "1" {
		return
	}
	state, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		os.Exit(2)
	}
	defer term.Restore(int(os.Stdin.Fd()), state)
	expected, _ := hex.DecodeString(os.Getenv("HOSHI_HOST_PTY_BYTES"))
	fmt.Print("\x1b]52;c;SGVsbG8=\aREADY\r\n")
	b := make([]byte, len(expected))
	if _, err := io.ReadFull(os.Stdin, b); err != nil {
		os.Exit(3)
	}
	fmt.Printf("\r\nCAPTURE:%s\r\n", hex.EncodeToString(b))
	// Stay alive until the parent closes the session, preserving output.
	var wait [1]byte
	_, _ = os.Stdin.Read(wait[:])
}

type ptyController struct {
	fakeController
	session *Session
}

func (c *ptyController) Resize(w, h int) {
	c.fakeController.Resize(w, h)
	if c.session != nil {
		_ = c.session.Resize(w, h)
	}
}

func TestRunRealPTYRawPasteMouseResizeAndRestore(t *testing.T) {
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if err := pty.Setsize(master, &pty.Winsize{Cols: 100, Rows: 12}); err != nil {
		t.Fatal(err)
	}
	before, err := term.GetState(int(slave.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Ctrl+C, an extended Ctrl+Enter sequence, paste containing an Alt+n
	// shortcut, and SGR mouse press/release translated below the tab bar.
	raw := "leading\x1b\x1bx\x03\x1b[13;5u\x1b[200~hello\x1bn\n\x1b[201~"
	expected := raw + "\x1b[<0;5;2M\x1b[<32;7;3M\x1b[<0;7;3m"
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	session, err := Start(ctx, executable, []string{"-test.run=^TestHostPTYChild$"}, "", []string{"HOSHI_HOST_PTY_HELPER=1", "HOSHI_HOST_PTY_BYTES=" + hex.EncodeToString([]byte(expected))}, 100, 11)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	c := &ptyController{fakeController: fakeController{views: []View{{ID: "one", Name: "child", Open: true, Session: session}}, active: "one"}, session: session}
	sent := false
	captured := false
	c.tick = func() bool {
		if len(c.sizes) == 0 {
			t.Error("Tick preceded Resize")
			return true
		}
		screen := session.Render()
		if !sent && strings.Contains(screen, "READY") {
			sent = true
			// Split the paste terminator and extended key across terminal reads.
			_, _ = master.Write([]byte(raw[:7]))
			_, _ = master.Write([]byte(raw[7 : len(raw)-2]))
			_, _ = master.Write([]byte(raw[len(raw)-2:] + "\x1b[<35;5;1M\x1b[<35;5;2M" + "\x1b[<0;5;3M\x1b[<32;7;4M\x1b[<0;7;4m"))
			_ = pty.Setsize(master, &pty.Winsize{Cols: 120, Rows: 15})
		}
		// The hex capture can wrap when the child resizes while writing it.
		captured = strings.Contains(strings.Join(strings.Fields(ansi.Strip(screen)), ""), "CAPTURE:"+hex.EncodeToString([]byte(expected)))
		return captured && len(c.sizes) > 1
	}
	// Drain the outer terminal so its kernel buffer cannot block rendering.
	var output bytes.Buffer
	drainReader, err := cancelreader.NewReader(master)
	if err != nil {
		t.Fatal(err)
	}
	defer drainReader.Close()
	drain := make(chan struct{})
	go func() { _, _ = io.Copy(&output, drainReader); close(drain) }()
	runErr := Run(ctx, slave, slave, c)
	after, stateErr := term.GetState(int(slave.Fd()))
	// Close the slave so the master drains all output, including Run's final
	// escape sequence, before the reader exits.
	_ = slave.Close()
	select {
	case <-drain:
	case <-ctx.Done():
		drainReader.Cancel()
		<-drain
		t.Fatal("timed out draining terminal output")
	}
	if runErr != nil {
		t.Fatalf("Run: %v; screen=%q", runErr, session.Render())
	}
	if stateErr != nil || fmt.Sprintf("%#v", before) != fmt.Sprintf("%#v", after) {
		t.Fatal("raw mode was not restored")
	}
	if !captured || len(c.actions) != 0 {
		t.Fatalf("captured=%v actions=%v screen=%q", captured, c.actions, session.Render())
	}
	if c.sizes[0] != [2]int{100, 11} || c.sizes[len(c.sizes)-1] != [2]int{120, 14} {
		t.Fatalf("content dimensions=%v", c.sizes)
	}
	if strings.Count(output.String(), "\x1b]52;c;SGVsbG8=\a") != 1 {
		t.Fatal("startup OSC 52 copy was not forwarded exactly once")
	}
	if !strings.Contains(output.String(), "\x1b[?1003h") || !strings.Contains(output.String(), "\x1b[?1003l") {
		t.Fatal("any-event mouse mode was not enabled and restored")
	}
	if !strings.Contains(output.String(), "\x1b[?1049l\x1b8") {
		t.Fatal("terminal cursor/screen restoration missing")
	}
}

func TestRunContextCancellationRestoresTerminal(t *testing.T) {
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	_ = pty.Setsize(master, &pty.Winsize{Cols: 20, Rows: 4})
	c := &fakeController{}
	ctx, cancel := context.WithCancel(context.Background())
	c.tick = func() bool { cancel(); return false }
	if err := Run(ctx, slave, slave, c); err != context.Canceled {
		t.Fatalf("Run=%v", err)
	}
	if len(c.sizes) != 1 || c.sizes[0] != [2]int{20, 3} {
		t.Fatalf("resize=%v", c.sizes)
	}
}
