//go:build linux

package terminal

import (
	"golang.org/x/sys/unix"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSetupAndNextPickerStayInPopup(t *testing.T) {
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
	for _, title := range []string{"Service", "Model", "Action"} {
		start := len(out.String())
		done := make(chan int, 1)
		go func() {
			var i int
			switch title {
			case "Service":
				i, _ = e.SelectSetup(title, []string{"One", "Two"})
			case "Model":
				i, _ = e.SelectMenu(title, []Choice{{Label: "One"}, {Label: "Two"}}, MenuOptions{Large: true})
			default:
				i, _ = e.SelectSetting(title, []string{"One", "Two"})
			}
			done <- i
		}()
		for stop := time.Now().Add(time.Second); !strings.Contains(out.String()[start:], "Two"); {
			if time.Now().After(stop) {
				t.Fatal(title, "missing choices")
			}
			time.Sleep(time.Millisecond)
		}
		frame := out.String()[start:]
		if !strings.Contains(frame, "╭") || strings.Contains(frame, "[2]") {
			t.Error(title, "popup border missing or shortcut label visible")
		}
		unix.Write(master, []byte("2"))
		select {
		case i := <-done:
			if i != 1 {
				t.Fatal(title, i)
			}
		case <-time.After(time.Second):
			unix.Write(master, []byte("\x03"))
			t.Fatal(title, "no direct selection")
		}
	}
}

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
	for stop := time.Now().Add(time.Second); !strings.Contains(out.String(), "ECO"); {
		if time.Now().After(stop) {
			t.Fatal("picker not drawn")
		}
		time.Sleep(time.Millisecond)
	}
	if len(drawn) > 0 {
		t.Fatal("picker leaked into transcript")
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
				frame = strings.TrimSuffix(frame, "\x1b[?1006l\x1b[?1000l")
				if strings.ContainsAny(frame, "✓×") {
					t.Fatalf("unexpected committed result: %q", frame)
				}
				if !strings.Contains(frame, "╭") || !strings.HasSuffix(frame, "\x1b8") || strings.Contains(frame, "[cleared]") {
					t.Fatalf("picker did not clear: %q", frame)
				}
			}
		})
	}
}

func TestPickerWheelMovesFocus(t *testing.T) {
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
	done := make(chan int, 1)
	go func() {
		index, _ := e.SelectSessions("Wheel picker", []Choice{{Label: "One"}, {Label: "Two"}, {Label: "Three"}})
		done <- index
	}()
	for stop := time.Now().Add(time.Second); !strings.Contains(out.String(), "Wheel picker"); {
		if time.Now().After(stop) {
			t.Fatal("picker not drawn")
		}
		time.Sleep(time.Millisecond)
	}
	_, _ = unix.Write(master, []byte("\x1b[<65;5;5M\r"))
	select {
	case index := <-done:
		if index != 1 {
			t.Fatalf("wheel selected %d", index)
		}
	case <-time.After(time.Second):
		t.Fatal("picker did not finish")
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

func TestPopupEscapeReturnsAndFirstItemIsSelectable(t *testing.T) {
	for _, tc := range []struct{ name, input string }{{"escape", "\x1b"}, {"first", "\r"}} {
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
			type result struct {
				choice int
				err    error
			}
			done := make(chan result, 1)
			go func() {
				choice, err := e.SelectItems("Models", []Choice{{Label: "first"}, {Label: "second"}})
				done <- result{choice, err}
			}()
			for stop := time.Now().Add(time.Second); !strings.Contains(out.String(), "first"); {
				if time.Now().After(stop) {
					t.Fatal("choices not drawn")
				}
				time.Sleep(time.Millisecond)
			}
			if strings.Contains(out.String(), "Back to parent") {
				t.Fatal("unexpected back row")
			}
			if _, err := unix.Write(master, []byte(tc.input)); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-done:
				if tc.name == "escape" && (got.err == nil || !e.MenuBackRequested) {
					t.Fatalf("escape: %+v", got)
				}
				if tc.name == "first" && (got.err != nil || got.choice != 0) {
					t.Fatalf("first choice: %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("picker did not return")
			}
		})
	}
}
