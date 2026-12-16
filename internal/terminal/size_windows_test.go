package terminal

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

func TestEditorConsoleSizeWindows(t *testing.T) {
	// Resize only a private console, never the developer's terminal.
	if os.Getenv("HOSHI_TEST_PRIVATE_CONSOLE") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestEditorConsoleSizeWindows$")
		cmd.Env = append(os.Environ(), "HOSHI_TEST_PRIVATE_CONSOLE=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE, HideWindow: true}
		if log, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("console test: %v\n%s", err, log)
		}
		return
	}
	open := func(name string) *os.File {
		f, err := os.OpenFile(name, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	in, out := open("CONIN$"), open("CONOUT$")
	ed := New(in, out)
	var buf bytes.Buffer
	ed.SetOutput((&FullScreen{Out: out}).BackgroundWriter(&buf))
	ed.SetBottom(func(int) []string { return []string{"status"} })
	ed.ComposerRows = 1
	resize := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleWindowInfo")
	for _, rect := range []windows.SmallRect{{Right: 71, Bottom: 19}, {Right: 60, Bottom: 16}} {
		if ok, _, err := resize.Call(out.Fd(), 1, uintptr(unsafe.Pointer(&rect))); ok == 0 {
			t.Fatal(err)
		}
		w, h, err := term.GetSize(int(out.Fd()))
		if err != nil || w != int(rect.Right)+1 || h != int(rect.Bottom)+1 {
			t.Fatalf("console size %dx%d: %v", w, h, err)
		}
		ed.PaintBottom()
		if ed.anchor.width != w || ed.anchor.height != h {
			t.Errorf("footer size %dx%d, want %dx%d", ed.anchor.width, ed.anchor.height, w, h)
		}
		buf.Reset()
		ed.input.enqueue(keyText, "x")
		ed.input.enqueue('\r', "")
		if _, err := ed.ReadText(); err != nil {
			t.Fatal(err)
		}
		position := fmt.Sprintf("\x1b[%d;1H\x1b[2K", h-1)
		if !bytes.Contains(buf.Bytes(), []byte(position)) || ed.anchor.width != w {
			t.Errorf("expected composer on row %d at width %d, got %q", h-1, w, buf.String())
		}
	}
}
