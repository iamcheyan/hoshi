package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"github.com/iamcheyan/hoshi/internal/theme"
)

func TestDeliveredQueueMessagesColorOnlyPromptMarker(t *testing.T) {
	for _, color := range []bool{false, true} {
		var out bytes.Buffer
		a := app{out: &out, color: color}
		a.echoSupplement("first message\ncontinued")
		a.echoSupplement("second message\ncontinued again")
		prefix := terminal.PromptPrefix
		if color {
			prefix = "\x1b[" + theme.Current().Prompt + "m" + prefix + "\x1b[0m"
		}
		body := "first message\n" + terminal.ChatIndent + "continued"
		body2 := "second message\n" + terminal.ChatIndent + "continued again"
		if color {
			seq := "\x1b[" + theme.Current().UserMessage + "m"
			body = seq + strings.ReplaceAll(body, "\n", "\x1b[0m\n"+seq) + "\x1b[0m"
			body2 = seq + strings.ReplaceAll(body2, "\n", "\x1b[0m\n"+seq) + "\x1b[0m"
		}
		want := "\n" + prefix + body + "\n\n" + "\n" + prefix + body2 + "\n\n"
		if got := out.String(); got != want {
			t.Errorf("color=%t: got %q, want %q", color, got, want)
		}
	}
}

func TestQueueFileAttachmentAndRestoreOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "attachment.txt")
	if err := os.WriteFile(path, []byte("file contents\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a := app{}
	file, err := a.readFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wantFile := "<file path=" + strconv.Quote(path) + ">\nfile contents\n\n</file>"
	a.enqueueMessage([]terminal.Part{file}, true)
	a.enqueueMessage([]terminal.Part{{Text: "steer"}}, false)
	a.enqueueMessage([]terminal.Part{{Text: "last"}}, true)
	if got := a.queuedMessages(); len(got) != 3 || got[0].Text != wantFile {
		t.Fatalf("queued file: %#v", got)
	}
	want := []terminal.Part{{Text: wantFile}, {Text: "\n\n"}, {Text: "steer"}, {Text: "\n\n"}, {Text: "last"}}
	if got := a.restoreQueuedParts(); !reflect.DeepEqual(got, want) {
		t.Fatalf("restore = %#v, want %#v", got, want)
	}
	a.enqueueMessage([]terminal.Part{{Text: "before"}, file, {Text: "after"}}, false)
	if got := a.takeQueuedPrompts(false); len(got) != 1 || got[0].Text != "before\n"+wantFile+"\nafter" {
		t.Fatalf("delivered file: %#v", got)
	}
}

func TestQueueRestoreDropAndClear(t *testing.T) {
	var out bytes.Buffer
	a := app{out: &out, lang: "en", queued: []queuedMessage{{Text: "first"}, {Text: "second", FollowUp: true}}}
	a.queueCommand([]string{"later", "1"})
	if !a.queuedMessages()[0].FollowUp {
		t.Fatal("later did not change delivery mode")
	}
	a.queueCommand([]string{"steer", "1"})
	if a.queuedMessages()[0].FollowUp {
		t.Fatal("steer did not change delivery mode")
	}
	a.queueCommand([]string{"drop", "1"})
	if got := a.queuedMessages(); len(got) != 1 || got[0].Text != "second" {
		t.Fatalf("after drop: %#v", got)
	}
	a.queueCommand([]string{"restore"})
	if len(a.queuedMessages()) != 0 {
		t.Fatal("restore should remove restored messages from queue")
	}
	want := []terminal.Part{{Text: "second"}}
	if len(a.draft) != len(want) || a.draft[0].Text != want[0].Text {
		t.Fatalf("restored draft: %#v", a.draft)
	}
	a.queued = []queuedMessage{{Text: "third"}}
	a.queueCommand([]string{"clear"})
	if len(a.queuedMessages()) != 0 {
		t.Fatal("clear left messages queued")
	}
}

func TestQueueCommandsConcurrentWithConsumption(t *testing.T) {
	a := app{out: io.Discard, lang: "en"}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 2000; i++ {
			a.enqueueMessage([]terminal.Part{{Text: "queued"}}, false)
			a.takeQueuedPrompts(i%2 == 0)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 2000; i++ {
			for _, action := range []string{"later", "steer", "drop"} {
				a.queueCommand([]string{action, "1"})
			}
			a.queueCommand([]string{"clear"})
		}
	}()
	wg.Wait()
}

func TestPendingQueueMatchesPiDisplay(t *testing.T) {
	a := app{}
	a.enqueueMessage([]terminal.Part{{Text: "later"}}, true)
	a.enqueueMessage([]terminal.Part{{Text: "now"}}, false)
	rows := a.queueRows(80)
	if len(rows) != 3 || !strings.Contains(rows[0], "Steering: now") || !strings.Contains(rows[1], "Follow-up: later") || !strings.Contains(rows[2], "Alt+↑") {
		t.Fatalf("rows: %#v", rows)
	}
	for _, row := range a.queueRows(20) {
		if ansi.StringWidth(row) > 19 {
			t.Fatal(row)
		}
	}
}

func TestPinnedQueueSanitizesTerminalControls(t *testing.T) {
	a := app{lang: "en"}
	a.enqueueMessage([]terminal.Part{{Text: "hello\x1b[2J\x00\nnext"}}, false)
	rows := a.queueRows(80)
	if len(rows) != 2 || strings.ContainsAny(rows[0], "\x1b\x00\n\r") || !strings.Contains(rows[0], "hello") {
		t.Fatalf("unsafe queue row: %#v", rows)
	}
}

func TestQueueConsumesSteeringBeforeEarlierFollowUp(t *testing.T) {
	a := app{}
	a.enqueueMessage([]terminal.Part{{Text: "later"}}, true)
	a.enqueueMessage([]terminal.Part{{Text: "now"}}, false)
	if got := a.takeQueuedPrompts(false); len(got) != 1 || got[0].Text != "now" {
		t.Fatalf("steering=%v", got)
	}
	if rows := a.queueRows(80); len(rows) != 2 || !strings.Contains(rows[0], "later") {
		t.Fatalf("delivered steering remains pinned: %#v", rows)
	}
	if got := a.takeQueuedPrompts(true); len(got) != 1 || got[0].Text != "later" {
		t.Fatalf("follow-up=%v", got)
	}
	if rows := a.queueRows(80); len(rows) != 0 {
		t.Fatalf("delivered follow-up remains pinned: %#v", rows)
	}
}

func TestDeliveredQueueVisibleWhileBrowsingInBothModes(t *testing.T) {
	for _, cleanMode := range []bool{false, true} {
		var output bytes.Buffer
		v := terminal.NewChatWindow(&output, func() (int, int, int) { return 80, 1, 20 })
		if cleanMode {
			v.ToggleFocusedTools()
		}
		v.SetReading(true)
		a := app{out: v, chatWindow: v}
		a.enqueueMessage([]terminal.Part{{Text: "补充消息"}}, false)
		if rows := a.queueRows(80); len(rows) == 0 || !strings.Contains(rows[0], "补充消息") {
			t.Fatalf("queue: %v", rows)
		}
		prompts := a.takeQueuedPrompts(false)
		a.showDeliveredPrompts(prompts, true)
		if len(a.queueRows(80)) != 0 {
			t.Fatal("delivered item still queued")
		}
		if got := ansi.Strip(v.Transcript(80)); !strings.Contains(got, "› 补充消息") {
			t.Fatalf("clean=%v: %q", cleanMode, got)
		}
	}
}

func TestDeliveredQueuedImagesAreVisible(t *testing.T) {
	for _, text := range []string{"", "请看"} {
		var out bytes.Buffer
		a := app{out: &out, lang: "en"}
		a.showDeliveredPrompts([]chat.Prompt{{Text: text, Images: []chat.Image{{}, {}}}}, false)
		got := ansi.Strip(out.String())
		if !strings.Contains(got, "[2 image(s) attached]") || (text != "" && !strings.Contains(got, text)) {
			t.Fatalf("text=%q output=%q", text, got)
		}
	}
}
