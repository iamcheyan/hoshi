//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"golang.org/x/sys/unix"
)

func TestOutsideWriteApprovalContextCancellation(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial_code=%t", partial), func(t *testing.T) {
			master, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY, 0)
			if err != nil {
				t.Skipf("no PTY: %v", err)
			}
			defer unix.Close(master)
			if err := unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
				t.Fatal(err)
			}
			n, err := unix.IoctlGetInt(master, unix.TIOCGPTN)
			if err != nil {
				t.Fatal(err)
			}
			slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer slave.Close()
			editor := terminal.New(slave, slave)
			shown := make(chan string, 1)
			editor.ApprovalNotice = func(_, prompt string) {
				if prompt != "" {
					shown <- prompt
				}
			}
			a := app{cfg: store.Settings{Harness: store.HarnessFull}, interactive: true, editor: editor, out: slave, lang: "en"}
			path := filepath.Join(t.TempDir(), "outside.txt")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := fullToolHandlerWithApproval(ctx, chat.ToolCall{Name: "write", Arguments: fmt.Sprintf(`{"path":%q,"content":"x"}`, path)}, a.authorizeFullTool)
				done <- err
			}()
			var prompt string
			select {
			case prompt = <-shown:
			case <-time.After(time.Second):
				t.Fatal("approval prompt not shown")
			}
			if partial {
				code := prompt[strings.LastIndex(prompt, " ")+1:]
				if len(code) != 32 {
					t.Fatal("missing challenge")
				}
				if _, err := unix.Write(master, []byte(code[:1])); err != nil {
					t.Fatal(err)
				}
				time.Sleep(30 * time.Millisecond)
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got %v, want context cancellation", err)
				}
			case <-time.After(time.Second):
				unix.Write(master, []byte("x"))
				t.Fatal("approval blocked after cancellation")
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("unauthorized write occurred: %v", err)
			}
		})
	}
}
