//go:build linux

package terminal

import (
	"golang.org/x/sys/unix"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSettingSelectorDoesNotCommitOutcome(t *testing.T) {
	master, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer unix.Close(master)
	if err = unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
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
	var out lockedOutput
	e := New(slave, &out)
	drawn := make(chan struct{}, 1)
	outcomes := make(chan string, 10)
	e.InlineSelection = func(rows []string, outcome string) error {
		if len(rows) > 0 {
			select {
			case drawn <- struct{}{}:
			default:
			}
		}
		if outcome != "" {
			outcomes <- outcome
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { _, err := e.SelectSetting("ECO", []string{"off", "on"}); done <- err }()
	select {
	case <-drawn:
	case <-time.After(time.Second):
		t.Fatal("picker not drawn")
	}
	_, _ = unix.Write(master, []byte("\r"))
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("picker did not finish")
	}
	select {
	case got := <-outcomes:
		t.Fatalf("setting selection committed redundant outcome %q", got)
	default:
	}
}

func TestSessionPickerClearsOnAcceptAndCancel(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		accept    bool
	}{
		{"accept", "\r", true},
		{"cancel", "\x1b", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, inline := range []bool{false, true} {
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
				var out lockedOutput
				e := New(slave, &out)
				if inline {
					e.InlineSelection = func(rows []string, outcome string) error {
						if outcome != "" {
							_, _ = out.Write([]byte(outcome))
						}
						if len(rows) > 0 {
							_, _ = out.Write([]byte(rows[0]))
						} else {
							_, _ = out.Write([]byte("[cleared]"))
						}
						return nil
					}
				}
				done := make(chan error, 1)
				go func() {
					_, err := e.SelectSessions("Session picker", []Choice{{Label: "One"}, {Label: "Two"}})
					done <- err
				}()
				for stop := time.Now().Add(time.Second); !strings.Contains(out.String(), "Session picker"); {
					if time.Now().After(stop) {
						t.Fatal("picker not drawn")
					}
					time.Sleep(time.Millisecond)
				}
				_, _ = unix.Write(master, []byte(tc.key))
				select {
				case err := <-done:
					if tc.accept != (err == nil) {
						t.Fatalf("selection: %v", err)
					}
				case <-time.After(time.Second):
					t.Fatal("picker did not return")
				}
				frame := out.String()
				if strings.ContainsAny(frame, "✓×") {
					t.Fatalf("unexpected committed result: %q", frame)
				}
				end := clearSelectorRows(5)
				if inline {
					end = "[cleared]"
				}
				if !strings.HasSuffix(frame, end) {
					t.Fatalf("picker did not clear: %q", frame)
				}
			}
		})
	}
}

func TestCommandPickerPopupFiltersAndCloses(t *testing.T) {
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
	var out lockedOutput
	e := New(slave, &out)
	e.MenuCommand = "/model"
	e.anchor = bottomAnchor{active: true, width: 80, height: 24, lines: 1, composer: 1}
	e.ComposerRows = 1
	done := make(chan int, 1)
	go func() {
		i, _ := e.SelectItems("Models", []Choice{{Label: "first"}, {Label: "second", Detail: "Context 32000"}})
		done <- i
	}()
	for stop := time.Now().Add(time.Second); !strings.Contains(out.String(), "first"); {
		if time.Now().After(stop) {
			t.Fatal("popup not drawn")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := unix.Write(master, []byte("second\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got != 1 {
			t.Fatalf("filtered choice = %d", got)
		}
	case <-time.After(time.Second):
		t.Fatal("picker did not close")
	}
	if !strings.Contains(out.String(), "Context 32000") {
		t.Fatal("focused model detail missing")
	}
}

func TestPopupBackReturnsOnEscapeAndRowSelection(t *testing.T) {
	for _, tc := range []struct{ name, input string }{{"escape", "\x1b"}, {"row", "\x1b[A\r"}, {"mouse", "\x1b[<0;4;19M"}} {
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
			var out lockedOutput
			e := New(slave, &out)
			e.MenuCommand = "/model"
			e.MenuBackLabel = "Back to parent"
			e.anchor = bottomAnchor{active: true, width: 80, height: 24, lines: 1, composer: 1}
			e.ComposerRows = 1
			done := make(chan error, 1)
			go func() { _, err := e.SelectItems("Models", []Choice{{Label: "first"}, {Label: "second"}}); done <- err }()
			for stop := time.Now().Add(time.Second); !strings.Contains(out.String(), "Back to parent"); {
				if time.Now().After(stop) {
					t.Fatal("back row not drawn")
				}
				time.Sleep(time.Millisecond)
			}
			if _, err := unix.Write(master, []byte(tc.input)); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil || !e.MenuBackRequested {
					t.Fatalf("back not requested: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("picker did not return")
			}
		})
	}
}
