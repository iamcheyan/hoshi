package tabs

import (
	"bytes"
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	cvt "charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/xpty"
)

type sharedTestListener struct {
	net.Listener
	connections chan net.Conn
	closed      chan struct{}
	closeOnce   sync.Once
}

func (l *sharedTestListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.connections:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *sharedTestListener) Close() error {
	l.closeOnce.Do(func() { close(l.closed) })
	return nil
}

type sharedTestPTY struct {
	xpty.Pty
	writes chan string
	stop   <-chan struct{}
}

func (p *sharedTestPTY) Write(data []byte) (int, error) {
	select {
	case p.writes <- string(data):
		return len(data), nil
	case <-p.stop:
		return 0, io.ErrClosedPipe
	}
}

func sharedTestTab(t *testing.T, id string, buffer int) (View, <-chan string) {
	t.Helper()
	stop := make(chan struct{})
	p := &sharedTestPTY{writes: make(chan string, buffer), stop: stop}
	session := &Session{PTY: p, Screen: cvt.NewSafeEmulator(80, 23), closed: stop}
	t.Cleanup(func() { close(stop); _ = session.Screen.Close() })
	return View{ID: id, Name: id, Open: true, Session: session}, p.writes
}

func sharedTestServer(t *testing.T, controller Controller) (func() net.Conn, <-chan error) {
	t.Helper()
	listener := &sharedTestListener{connections: make(chan net.Conn), closed: make(chan struct{})}
	shared := NewShared(listener, "test-token")
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		err := shared.Run(ctx, controller)
		shared.Close()
		stopped <- err
		close(stopped)
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	})
	return func() net.Conn {
		t.Helper()
		client, server := net.Pipe()
		t.Cleanup(func() { _ = client.Close() })
		listener.connections <- server
		if err := writeFrame(client, frameAttach, append(frontendSize{80, 24}.encode(), "test-token"...)); err != nil {
			t.Fatal(err)
		}
		if kind, _, err := readFrame(client, 0); err != nil || kind != frameReady {
			t.Fatalf("attach: frame %d, %v", kind, err)
		}
		return client
	}, stopped
}

func sharedTestInput(t *testing.T, conn net.Conn, data []byte) {
	t.Helper()
	if err := writeFrame(conn, frameInput, data); err != nil {
		t.Fatal(err)
	}
}

func sharedTestFrame(t *testing.T, conn net.Conn, want byte) []byte {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	defer conn.SetReadDeadline(time.Time{})
	for {
		kind, data, err := readFrame(conn, maxFramePaint)
		if err != nil {
			t.Fatal(err)
		}
		if kind == want {
			return data
		}
		if kind == frameEnd {
			t.Fatalf("frontend disconnected: %s", data)
		}
	}
}

func TestSharedBackgroundWorkSurvivesLastFrontend(t *testing.T) {
	for _, mode := range []string{"quit", "disconnect", "child exit"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				view, _ := sharedTestTab(t, "background", 1)
				view.Open, view.Status = false, "running"
				start := time.Now()
				c := &fakeController{views: []View{view}}
				c.tick = func() bool {
					if time.Since(start) >= 12*time.Second {
						c.views[0].Status = "idle"
					}
					return mode == "child exit"
				}
				attach, stopped := sharedTestServer(t, c)
				conn := attach()
				if mode == "quit" {
					sharedTestInput(t, conn, []byte("\x1bq"))
				} else if mode == "disconnect" {
					_ = conn.Close()
				}
				synctest.Wait()
				time.Sleep(11 * time.Second)
				synctest.Wait()
				select {
				case <-stopped:
					t.Fatal("owner stopped while background work was running")
				default:
				}
				time.Sleep(6 * time.Second)
				synctest.Wait()
				select {
				case <-stopped:
				default:
					t.Fatal("owner did not stop after background work completed")
				}
			})
		})
	}
}

func TestSharedStopsAfterLastFrontendDetaches(t *testing.T) {
	for _, test := range []string{"terminal closed", "input overflow during tick"} {
		t.Run(test, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				view, _ := sharedTestTab(t, "main", 0)
				attach, stopped := sharedTestServer(t, &fakeController{views: []View{view}, active: view.ID})
				conn := attach()
				if test == "terminal closed" {
					_ = conn.Close()
				} else {
					// Block the writer on the first byte, then fill its queue.
					sharedTestInput(t, conn, []byte("x"))
					synctest.Wait()
					for range 128 {
						sharedTestInput(t, conn, []byte("x"))
					}
					// Escape is only delivered by the tick's pending-input flush.
					sharedTestInput(t, conn, []byte("\x1b"))
					if got := sharedTestFrame(t, conn, frameEnd); !strings.Contains(string(got), "input queue is full") {
						t.Fatalf("detach message = %q", got)
					}
				}
				synctest.Wait()
				time.Sleep(5*time.Second - time.Millisecond)
				select {
				case <-stopped:
					t.Fatal("owner exited before the reconnect grace period")
				default:
				}
				time.Sleep(2 * time.Millisecond)
				synctest.Wait()
				select {
				case err := <-stopped:
					if err != nil {
						t.Fatal(err)
					}
				default:
					t.Fatal("owner remained alive after the reconnect grace period")
				}
			})
		})
	}
}

func TestSharedInputStaysWithWindowSelection(t *testing.T) {
	for _, test := range []struct{ name, input string }{{"before redraw", "x"}, {"pending escape at tick", "\x1b"}} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				one, firstWrites := sharedTestTab(t, "one", 1)
				two, secondWrites := sharedTestTab(t, "two", 1)
				attach, _ := sharedTestServer(t, &fakeController{views: []View{one, two}, active: one.ID})
				first, second := attach(), attach()
				if test.input == "\x1b" {
					sharedTestInput(t, second, []byte(test.input))
					synctest.Wait()
				}
				sharedTestInput(t, first, []byte("\x1b[1;3C"))
				synctest.Wait()
				if test.input == "\x1b" {
					time.Sleep(40 * time.Millisecond)
				} else {
					sharedTestInput(t, second, []byte(test.input))
				}
				synctest.Wait()
				select {
				case got := <-secondWrites:
					t.Fatalf("other window's tab received %q", got)
				default:
				}
				select {
				case got := <-firstWrites:
					if got != test.input {
						t.Fatalf("active tab received %q, want %q", got, test.input)
					}
				default:
					t.Fatal("active tab did not receive the input")
				}
			})
		})
	}
}

func TestSharedOversizedPasteIsReportedLocally(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		view, writes := sharedTestTab(t, "main", 4)
		attach, _ := sharedTestServer(t, &fakeController{views: []View{view}, active: view.ID})
		first, second := attach(), attach()
		chunk := bytes.Repeat([]byte{'x'}, maxFrameInput)
		fillPaste := func() {
			sharedTestInput(t, first, []byte("\x1b[200~"))
			for range (8 << 20) / len(chunk) {
				sharedTestInput(t, first, chunk)
			}
		}
		fillPaste()
		sharedTestInput(t, first, []byte("x\x1b[201~\r"))
		synctest.Wait()
		select {
		case got := <-writes:
			t.Fatalf("rejected paste forwarded %q to the tab", got)
		default:
		}
		time.Sleep(40 * time.Millisecond)
		firstPaint := ansi.Strip(string(sharedTestFrame(t, first, framePaint)))
		secondPaint := ansi.Strip(string(sharedTestFrame(t, second, framePaint)))
		if !strings.Contains(firstPaint, "8 MiB") || strings.Contains(secondPaint, "8 MiB") {
			t.Fatalf("paste notice should be visible only on the originating frontend, got %q and %q", firstPaint, secondPaint)
		}
		expectInput := func(want string) {
			t.Helper()
			synctest.Wait()
			select {
			case got := <-writes:
				if got != want {
					t.Fatalf("tab received %q, want %q", got, want)
				}
			default:
				t.Fatalf("tab did not receive %q", want)
			}
		}
		sharedTestInput(t, second, []byte("other"))
		synctest.Wait()
		select {
		case got := <-writes:
			t.Fatalf("observer wrote to the owner's tab: %q", got)
		default:
		}
		sharedTestInput(t, first, []byte("\x1b"))
		time.Sleep(40 * time.Millisecond)
		synctest.Wait()
		sharedTestInput(t, first, []byte("ready"))
		expectInput("ready")
		fillPaste()
		sharedTestInput(t, first, []byte("\x1b[20"))
		sharedTestInput(t, first, []byte("1~"))
		synctest.Wait()
		select {
		case got := <-writes:
			if payload, ok := strings.CutPrefix(got, "\x1b[200~"); !ok || len(payload) != (8<<20)+len("\x1b[201~") || !strings.HasSuffix(payload, "\x1b[201~") {
				t.Fatalf("8 MiB paste delivered an invalid frame of %d bytes", len(got))
			}
		default:
			t.Fatal("8 MiB paste did not reach the tab")
		}
	})
}
