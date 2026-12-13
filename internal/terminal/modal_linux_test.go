package terminal

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestModalWheelAtBottomDoesNotEnterInsert(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &policy
	e.Transcript = func(int) string { return "conversation" }
	done := make(chan string, 1)
	go func() {
		parts, err := e.Read(nil, nil, nil)
		done <- fmt.Sprint(parts, " ", err)
	}()
	waitForPTYSequence(t, master, "conversation")
	if _, err := unix.Write(master, []byte("\x1b[<65;1;8Mix\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if !strings.Contains(got, "{x ") || !strings.HasSuffix(got, "<nil>") {
			t.Fatal(got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("draft not submitted")
	}
}

func TestModalMenuPreservesDraftAndAuxPromptStartsInInsert(t *testing.T) {
	master, slave := openScrollPTY(t)
	e := New(slave, slave)
	policy := DefaultBrowserPolicy()
	e.ModalEditing, e.BrowserPolicy = true, &policy
	e.Transcript = func(int) string { return "conversation" }
	e.Suggest = func(string) []Completion { return []Completion{{Value: "/model ", Label: "Model"}} }
	type result struct {
		parts []Part
		err   error
	}
	done := make(chan result, 1)
	go func() {
		parts, err := e.Read([]Part{{Text: "draft"}}, nil, nil)
		done <- result{parts, err}
	}()
	waitForPTYSequence(t, master, "conversation")
	if _, err := unix.Write(master, []byte("  ")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.err != nil || len(got.parts) != 1 || !got.parts[0].FromReader || got.parts[0].Text != "/model" {
			t.Fatalf("command = %+v, err = %v", got.parts, got.err)
		}
		if draft := e.TakeReaderDraft(); len(draft) != 1 || draft[0].Text != "draft" {
			t.Fatalf("draft = %+v", draft)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("menu did not return a command")
	}
	go func() {
		parts, err := e.ReadText()
		done <- result{parts, err}
	}()
	waitForPTYSequence(t, master, prompt)
	if _, err := unix.Write(master, []byte("name\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.err != nil || len(got.parts) != 1 || got.parts[0].Text != "name" {
			t.Fatalf("prompt = %+v, err = %v", got.parts, got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("auxiliary prompt did not accept direct input")
	}
}

func TestModalBusyInput(t *testing.T) {
	for _, tc := range []struct{ name, keys, want string }{
		{"search interrupt", "/needle\x03", "interrupt"},
		{"menu interrupt", " \x03", "interrupt"},
		{"busy menu selection stays in normal", " hh\x03", "interrupt"},
		{"follow-up returns to normal", "ix\x1b\rj\x03", "later:x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openScrollPTY(t)
			e := New(slave, slave)
			policy := DefaultBrowserPolicy()
			e.ModalEditing, e.BrowserPolicy = true, &policy
			e.Transcript = func(int) string { return "conversation" }
			e.Suggest = func(string) []Completion { return []Completion{{Value: "/help", Label: "help"}} }
			var actions []string
			e.BusyQueue = func(parts []Part, followUp bool) {
				actions = append(actions, fmt.Sprintf("%t:%s", followUp, parts[0].Text))
			}
			var saved []Part
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			stop := make(chan struct{})
			interrupted := make(chan struct{}, 1)
			go func() {
				done <- e.WatchBusyBrowser(ctx, stop, nil, nil, nil, func() { actions = append(actions, "interrupt"); interrupted <- struct{}{} }, &saved, func() func() { return func() {} })
			}()
			stopReader := sync.OnceFunc(func() { close(stop) })
			defer stopReader()
			waitForPTYSequence(t, master, "conversation")
			if _, err := unix.Write(master, []byte(tc.keys)); err != nil {
				t.Fatal(err)
			}
			select {
			case <-interrupted:
				cancel()
				stopReader()
			case <-time.After(time.Second):
				t.Fatal("Ctrl+C did not interrupt")
			}
			// Reader shutdown is driven by stop rather than the request context.
			select {
			case err := <-done:
				want := "interrupt"
				if tc.want == "later:x" {
					want = "true:x,interrupt"
				}
				if err != nil || strings.Join(actions, ",") != want || len(saved) != 0 {
					t.Fatalf("actions=%v draft=%+v err=%v", actions, saved, err)
				}
			case <-time.After(500 * time.Millisecond):
				t.Fatal("Ctrl+C did not interrupt")
			}
		})
	}
}
