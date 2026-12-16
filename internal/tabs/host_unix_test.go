//go:build !windows

package tabs

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net"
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
	fmt.Print("\x1b[?1004h\x1b]52;c;SGVsbG8=\aREADY\r\n")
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
	expected := raw + "\x1b[<0;5;2M\x1b[<32;7;3M\x1b[<0;7;3m" + "\x1b[<0;5;2M\x1b[<32;7;1M\x1b[<0;7;1m" + "\x1b[I\x1b[O"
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
			_, _ = master.Write([]byte(raw[len(raw)-2:] + "\x1b[<35;5;1M\x1b[<35;5;2M" + "\x1b[<0;5;3M\x1b[<32;7;4M\x1b[<0;7;4m" + "\x1b[<0;5;3M\x1b[<32;7;1M\x1b[<0;7;1m" + "\x1b[I\x1b[O"))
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
	if !strings.Contains(output.String(), "\x1b[?1004h") || !strings.Contains(output.String(), "\x1b[?1004l") {
		t.Fatal("focus reporting was not enabled and restored")
	}
	if !strings.Contains(output.String(), "\x1b[?1049l\x1b8") {
		t.Fatal("terminal cursor/screen restoration missing")
	}
}

func TestSharedFrontendNegotiatesLivePTYSize(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	session, err := Start(ctx, executable, []string{"-test.run=^TestHostPTYEchoChild$"}, "", []string{"HOSHI_HOST_PTY_ECHO=1"}, 80, 23)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	shared := NewShared(listener, "test-token")
	c := &ptyController{session: session}
	c.views = []View{{ID: "one", Name: "child", Open: true, Session: session}}
	c.active = "one"
	stopped := make(chan error, 1)
	go func() {
		err := shared.Run(ctx, c)
		shared.Close()
		stopped <- err
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	})
	attach := func(w, h int) net.Conn {
		t.Helper()
		conn, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if err := writeFrame(conn, frameAttach, append(frontendSize{w, h}.encode(), "test-token"...)); err != nil {
			t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		if kind, _, err := readFrame(conn, 0); err != nil || kind != frameReady {
			t.Fatalf("attach: frame %d, %v", kind, err)
		}
		return conn
	}
	waitSize := func(w, h int) {
		t.Helper()
		pty := session.PTY.(interface{ Size() (int, int, error) })
		for {
			width, height, err := pty.Size()
			if err != nil {
				t.Fatal(err)
			}
			if width == w && height == h {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("child PTY is %dx%d, want %dx%d", width, height, w, h)
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	first := attach(120, 35)
	waitSize(120, 34)
	second := attach(68, 40)
	waitSize(68, 34)
	if err := writeFrame(first, frameResize, (frontendSize{105, 21}).encode()); err != nil {
		t.Fatal(err)
	}
	waitSize(68, 20)
	_ = second.Close()
	waitSize(105, 20)
	_ = first.Close()
	attach(88, 22)
	waitSize(88, 21)
}

func TestRunFocusReportingMode(t *testing.T) {
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if err := pty.Setsize(master, &pty.Winsize{Cols: 20, Rows: 4}); err != nil {
		t.Fatal(err)
	}
	c := &fakeController{tick: func() bool { return true }}
	if err := Run(context.Background(), slave, slave, c); err != nil {
		t.Fatal(err)
	}
	_ = slave.Close()
	output, err := io.ReadAll(master)
	if err != nil && len(output) == 0 {
		t.Fatal(err)
	}
	if !bytes.Contains(output, []byte("\x1b[?1004h")) || !bytes.Contains(output, []byte("\x1b[?1004l")) {
		t.Fatalf("focus reporting not enabled and restored: %q", output)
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

// TestHostPTYEchoChild logs every received byte as "RX:<name>:<hex>\r\n" so
// real multi-tab PTY tests can verify exact focus routing, paste preservation,
// overlay blocking, Escape focus return, and hidden-tab liveness.
func TestHostPTYEchoChild(t *testing.T) {
	if os.Getenv("HOSHI_HOST_PTY_ECHO") != "1" {
		return
	}
	state, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		os.Exit(2)
	}
	defer term.Restore(int(os.Stdin.Fd()), state)
	name := os.Getenv("HOSHI_HOST_PTY_NAME")
	fmt.Printf("READY:%s\r\n", name)
	buf := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			fmt.Printf("RX:%s:%s\r\n", name, hex.EncodeToString(buf[:n]))
		}
		if err != nil {
			return
		}
	}
}

type multiPTYController struct {
	views   []View
	active  string
	actions [][2]string
	sizes   [][2]int
	tick    func() bool
}

func (c *multiPTYController) Views() ([]View, string) { return c.views, c.active }
func (c *multiPTYController) Action(a, id string) {
	c.actions = append(c.actions, [2]string{a, id})
	switch a {
	case "select":
		c.active = id
		for i := range c.views {
			if c.views[i].ID == id {
				c.views[i].Open = true
			}
		}
	case "close":
		for i := range c.views {
			if c.views[i].ID == id {
				c.views[i].Open = false
			}
		}
	case "dismiss":
		for i := range c.views {
			if c.views[i].ID == id {
				c.views[i].Message = ""
			}
		}
	}
}
func (c *multiPTYController) Resize(w, h int) {
	c.sizes = append(c.sizes, [2]int{w, h})
	for _, v := range c.views {
		if v.Session != nil {
			_ = v.Session.Resize(w, h)
		}
	}
}
func (c *multiPTYController) Tick() bool {
	if c.tick != nil {
		return c.tick()
	}
	return false
}

func decodeEchoBytes(screen, name string) string {
	prefix := "RX:" + name + ":"
	var joined strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(screen, "\r\n", "\n"), "\n") {
		idx := strings.Index(line, prefix)
		if idx < 0 {
			continue
		}
		hexPart := strings.TrimSpace(line[idx+len(prefix):])
		if b, err := hex.DecodeString(hexPart); err == nil {
			joined.Write(b)
		}
	}
	return joined.String()
}

func TestRunRealPTYMultiTabFocusIsolationPasteEscapeAndClosedTab(t *testing.T) {
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if err := pty.Setsize(master, &pty.Winsize{Cols: 100, Rows: 20}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	startChild := func(name string) *Session {
		t.Helper()
		s, err := Start(ctx, exe, []string{"-test.run=^TestHostPTYEchoChild$"}, "", []string{"HOSHI_HOST_PTY_ECHO=1", "HOSHI_HOST_PTY_NAME=" + name}, 100, 19)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s1 := startChild("t1")
	defer s1.Close()
	s2 := startChild("t2")
	defer s2.Close()
	s3 := startChild("t3")
	defer s3.Close()

	c := &multiPTYController{
		views: []View{
			{ID: "one", Name: "tab1", Open: true, Status: "ready", Session: s1},
			{ID: "two", Name: "tab2", Open: true, Status: "ready", Session: s2},
			{ID: "three", Name: "tab3", Open: false, Status: "running", Session: s3},
		},
		active: "one",
	}

	pasteWithShortcuts := "\x1b[200~pa\x1bn\x1bw\x1bt\x1b[1;3C\x1b\x1b[C\x1b[201~"
	tab1Input := "A\x1b[A\x1b[13;5u\x03" + pasteWithShortcuts
	stage := 0
	var stageAt time.Time
	c.tick = func() bool {
		switch stage {
		case 0:
			if strings.Contains(s1.Render(), "READY:t1") && strings.Contains(s2.Render(), "READY:t2") && strings.Contains(s3.Render(), "READY:t3") {
				_, _ = master.Write([]byte(tab1Input))
				stage = 1
			}
		case 1:
			if strings.Contains(decodeEchoBytes(s1.Render(), "t1"), tab1Input) {
				// Switch to Tab 2 using fragmented double-ESC Alt+Right (\x1b\x1b[C).
				_, _ = master.Write([]byte("\x1b"))
				_, _ = master.Write([]byte("\x1b[C"))
				stage = 2
			}
		case 2:
			if c.active == "two" {
				// Open tab list (Alt+t), paste while list is open (must be blocked
				// from reaching s2 and must not execute \x1bn), then press Escape.
				_, _ = master.Write([]byte("\x1bt\x1b[200~BLOCKED\x1bn\x1b[201~\x1b"))
				stage = 3
				stageAt = time.Now()
			}
		case 3:
			if time.Since(stageAt) >= 120*time.Millisecond {
				_, _ = master.Write([]byte("B"))
				stage = 4
			}
		case 4:
			if strings.Contains(decodeEchoBytes(s2.Render(), "t2"), "B") {
				// Close Tab 2 (Alt+w). Closed tab must not receive subsequent input,
				// while its background child PTY remains alive.
				_, _ = master.Write([]byte("\x1bwHIDDEN"))
				stage = 5
				stageAt = time.Now()
			}
		case 5:
			if !c.views[1].Open && time.Since(stageAt) >= 100*time.Millisecond {
				// Reopen closed Tab 3 via Alt+t, down to index 2, Enter.
				_, _ = master.Write([]byte("\x1bt\x1b[B\r"))
				stage = 6
			}
		case 6:
			if c.active == "three" && c.views[2].Open {
				// Dismiss message overlay with Escape, then send "C".
				c.views[2].Message = "diff preview"
				_, _ = master.Write([]byte("\x1b"))
				stage = 7
				stageAt = time.Now()
			}
		case 7:
			if c.views[2].Message == "" && time.Since(stageAt) >= 100*time.Millisecond {
				_, _ = master.Write([]byte("C"))
				stage = 8
			}
		case 8:
			if strings.Contains(decodeEchoBytes(s3.Render(), "t3"), "C") {
				return true
			}
		}
		return false
	}

	var output bytes.Buffer
	drainReader, err := cancelreader.NewReader(master)
	if err != nil {
		t.Fatal(err)
	}
	defer drainReader.Close()
	drain := make(chan struct{})
	go func() { _, _ = io.Copy(&output, drainReader); close(drain) }()
	runErr := Run(ctx, slave, slave, c)
	drainReader.Cancel()
	<-drain
	if runErr != nil {
		t.Fatalf("Run: %v (stage=%d active=%q actions=%v)", runErr, stage, c.active, c.actions)
	}

	got1 := decodeEchoBytes(s1.Render(), "t1")
	got2 := decodeEchoBytes(s2.Render(), "t2")
	got3 := decodeEchoBytes(s3.Render(), "t3")

	if got1 != tab1Input {
		t.Fatalf("tab1 received %q, want %q", got1, tab1Input)
	}
	if got2 != "B" {
		t.Fatalf("tab2 received %q, want only \"B\" (no paste behind overlay, no input after close)", got2)
	}
	if got3 != "C" {
		t.Fatalf("tab3 received %q, want only \"C\" (no input while closed)", got3)
	}
	select {
	case <-s2.Done:
		t.Fatal("closing tab terminated background child PTY")
	default:
	}
	for _, act := range c.actions {
		if act[0] == "new" {
			t.Fatalf("shortcut inside paste triggered action: %v", c.actions)
		}
	}
}

func TestRunRealPTYDynamicResizeAndNarrowClickHitRegions(t *testing.T) {
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if err := pty.Setsize(master, &pty.Winsize{Cols: 24, Rows: 6}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	c := &multiPTYController{
		views: []View{
			{ID: "one", Name: "日本語", Open: true, Status: "running"},
			{ID: "two", Name: "second", Open: true, Status: "ready"},
			{ID: "closed", Name: "archived", Open: false, Status: "idle"},
		},
		active: "one",
	}

	stage := 0
	var stageAt time.Time
	c.tick = func() bool {
		switch stage {
		case 0:
			// Resize wider (24 -> 80) and IMMEDIATELY click "+" at x=80, y=1
			// before waiting for the 40ms resize poll tick.
			_ = pty.Setsize(master, &pty.Winsize{Cols: 80, Rows: 10})
			_, _ = master.Write([]byte("\x1b[<0;80;1M"))
			stage = 1
		case 1:
			if len(c.actions) >= 1 && c.actions[0][0] == "new" {
				// At width 80: " 󰍜 " (cols 1..3), active " 󰈙 日本語    " (cols 4..17),
				// inactive " 󰈙 second   " (cols 18..29). Open list via col 2, then
				// click tab "two" at col 20 (must select "two" and close list).
				_, _ = master.Write([]byte("\x1b[<0;2;1M\x1b[<0;20;1M"))
				stage = 2
			}
		case 2:
			if c.active == "two" {
				// Dynamically resize narrower (80 -> 20) and IMMEDIATELY click "+"
				// at x=20, y=1. With stale 80-col hitboxes, x=20 would mis-hit a tab.
				_ = pty.Setsize(master, &pty.Winsize{Cols: 20, Rows: 4})
				_, _ = master.Write([]byte("\x1b[<0;20;1M"))
				stage = 3
				stageAt = time.Now()
			}
		case 3:
			if len(c.actions) >= 3 && c.actions[len(c.actions)-1][0] == "new" {
				return true
			}
			if time.Since(stageAt) > 2*time.Second {
				return true
			}
		}
		return false
	}

	var output bytes.Buffer
	drainReader, err := cancelreader.NewReader(master)
	if err != nil {
		t.Fatal(err)
	}
	defer drainReader.Close()
	drain := make(chan struct{})
	go func() { _, _ = io.Copy(&output, drainReader); close(drain) }()
	runErr := Run(ctx, slave, slave, c)
	drainReader.Cancel()
	<-drain
	if runErr != nil {
		t.Fatalf("Run: %v (stage=%d actions=%v sizes=%v)", runErr, stage, c.actions, c.sizes)
	}
	wantActions := [][2]string{{"new", "one"}, {"select", "two"}, {"new", "two"}}
	if len(c.actions) != len(wantActions) {
		t.Fatalf("actions=%v, want %v (sizes=%v)", c.actions, wantActions, c.sizes)
	}
	for i := range wantActions {
		if c.actions[i] != wantActions[i] {
			t.Fatalf("action[%d]=%v, want %v (all=%v)", i, c.actions[i], wantActions[i], c.actions)
		}
	}
}
