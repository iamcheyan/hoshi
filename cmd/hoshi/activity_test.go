package main

import (
	"context"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"io"
	"strings"
	"testing"
)

func TestActivityIconsDistinguishFileOperations(t *testing.T) {
	a := app{}
	edited := deltaRow(&a, "file", &chat.FileDelta{Before: "a", After: "b"})
	created := deltaRow(&a, "new", &chat.FileDelta{Created: true, After: "b"})
	if edited.Marker != " " || created.Marker != "󰝒 " || edited.Marker == created.Marker {
		t.Fatalf("icons: %q %q", edited.Marker, created.Marker)
	}
}

func TestSuccessfulCommandHasOneIcon(t *testing.T) {
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 20 })
	a := app{chatWindow: v}
	var b activityBook
	c := chat.ToolCall{ID: "ok", Name: "shell", Arguments: `{"command":"pwd"}`}
	b.start(&a, c, false)
	b.finish(&a, c, chat.ToolOutput{}, nil, 0)
	s := v.Transcript(80)
	if strings.ContainsAny(s, "✗▾") {
		t.Fatalf("extra status icon: %s", s)
	}
}
func TestActivityCommand(t *testing.T) {
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 20 })
	a := app{chatWindow: v}
	var b activityBook
	c := chat.ToolCall{ID: "x", Name: "shell", Arguments: `{"command":"rm missing"}`}
	b.start(&a, c, false)
	b.finish(&a, c, chat.ToolOutput{}, io.EOF, 0)
	s := v.Transcript(80)
	if !strings.Contains(s, " Error: $ rm missing · EOF") || strings.Contains(s, "└") || strings.Contains(s, "已删除") {
		t.Fatal(s)
	}
	if !mergeDelta(&chat.FileDelta{After: "a"}, &chat.FileDelta{Before: "b"}).Omitted {
		t.Fatal("external change attributed")
	}
}
func TestActivityErrorCompactAndExpandable(t *testing.T) {
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 100, 1, 24 })
	a := app{chatWindow: v}
	var b activityBook
	c := chat.ToolCall{ID: "bad", Name: "edit", Arguments: `{"path":"file.go"}`}
	b.start(&a, c, false)
	b.finish(&a, c, chat.ToolOutput{Text: "result detail"}, fmt.Errorf("first line\nfull error detail"), 0)
	got := v.Transcript(100)
	if !strings.Contains(got, " Error: edit file.go · first line") || strings.Contains(got, "└") || strings.Contains(got, "full error detail") {
		t.Fatal(got)
	}
	if !v.ToggleToolAtDocumentRow(0, 100) || !v.ToggleToolAtDocumentRow(1, 100) || !strings.Contains(v.Transcript(100), "full error detail") {
		t.Fatal(v.Transcript(100))
	}
}
func TestChangeList(t *testing.T) {
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 24 })
	a := app{chatWindow: v}
	b := activityBook{files: map[string]*chat.FileDelta{}}
	for _, p := range strings.Fields("a b c d e f") {
		b.files[p] = &chat.FileDelta{Before: "old", After: "new" + p}
	}
	b.end(&a)
	s := v.Transcript(80)
	if !strings.HasPrefix(s, "  文件工具变更") || strings.Count(s, "") != 5 || !strings.Contains(s, "Ctrl+O") || v.ToggleToolAtDocumentRow(0, 80) {
		t.Fatal(s)
	}
	if !v.ToggleToolAtDocumentRow(1, 80) || !strings.Contains(v.Transcript(80), "newa") {
		t.Fatal(v.Transcript(80))
	}
	v.ToggleToolsExpanded()
	if !strings.Contains(v.Transcript(80), "newf") {
		t.Fatal(v.Transcript(80))
	}
	v.ToggleToolsExpanded()
	if v.Transcript(80) != s {
		t.Fatal(v.Transcript(80))
	}
}
func TestPromptBreak(t *testing.T) {
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 24 })
	a := app{chatWindow: v, out: v}
	var b activityBook
	for _, id := range []string{"1", "2"} {
		c := chat.ToolCall{ID: id, Name: "read", Arguments: `{"path":"README.md"}`}
		b.start(&a, c, false)
		b.finish(&a, c, chat.ToolOutput{}, nil, 0)
		if id == "1" {
			b.last = nil
			a.echoSupplement("补充要求")
		}
	}
	s := ansi.Strip(v.Transcript(80))
	if strings.Contains(s, "▸") || !strings.Contains(s, "\n\n› 补充要求\n\n") || strings.Count(s, "README.md") != 2 {
		t.Fatal(s)
	}
}
func TestSearchUsesMagnifyingGlass(t *testing.T) {
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 20 })
	a := app{chatWindow: v}
	var b activityBook
	c := chat.ToolCall{ID: "search", Name: "grep", Arguments: `{"pattern":"KeyEsc"}`}
	b.start(&a, c, false)
	b.finish(&a, c, chat.ToolOutput{Text: "found"}, nil, 0)
	if got := v.Transcript(80); !strings.Contains(got, " 搜索") || !strings.Contains(got, "KeyEsc") {
		t.Fatalf("search marker: %q", got)
	}
	if !v.ToggleToolAtDocumentRow(0, 80) || !v.ToggleToolAtDocumentRow(1, 80) || !strings.Contains(v.Transcript(80), "found") {
		t.Fatalf("search cannot be expanded: %q", v.Transcript(80))
	}
}

func TestFocusedActivityStatusesAndPrivacy(t *testing.T) {
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 120, 1, 20 })
	a := app{chatWindow: v, out: v}
	var b activityBook
	failed := chat.ToolCall{ID: "1", Name: "shell", Arguments: `{"command":"private-value"}`}
	live := chat.ToolCall{ID: "2", Name: "read", Arguments: `{"path":"private-path"}`}
	b.start(&a, failed, false)
	b.finish(&a, failed, chat.ToolOutput{}, fmt.Errorf("failed"), 0)
	b.start(&a, live, false)
	got := v.FocusedTranscript(120)
	for _, want := range []string{"shell ×1", "read ×1", "failed 1", "running 1"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "private-") {
		t.Fatalf("summary exposed arguments: %q", got)
	}
	b.end(&a)
	got = v.FocusedTranscript(120)
	if !strings.Contains(got, "stopped 1") || strings.Contains(got, "running 1") {
		t.Fatalf("stopped: %q", got)
	}
}

func TestActivityFlow(t *testing.T) {
	t.Chdir(t.TempDir())
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 90, 1, 20 })
	a := app{chatWindow: v, out: v}
	var b activityBook
	for _, c := range []chat.ToolCall{{ID: "1", Name: "grep", Arguments: `{"pattern":"needle"}`}, {ID: "2", Name: "read", Arguments: `{"path":"a"}`}, {ID: "3", Name: "read", Arguments: `{"path":"a"}`}, {ID: "4", Name: "write", Arguments: `{"path":"a","content":"one"}`}, {ID: "5", Name: "write", Arguments: `{"path":"a","content":"two"}`}} {
		b.start(&a, c, false)
		o := chat.ToolOutput{Text: "hidden"}
		if c.Name == "write" {
			var err error
			o, err = runWriteTool(context.Background(), c.Arguments)
			if err != nil {
				t.Fatal(err)
			}
		}
		b.finish(&a, c, o, nil, 0)
	}
	b.end(&a)
	focused := v.FocusedTranscript(120)
	for _, want := range []string{"Tool activity · 5", "grep ×1", "read ×2", "write ×2"} {
		if !strings.Contains(focused, want) {
			t.Fatalf("missing %q: %q", want, focused)
		}
	}
	s := v.Transcript(90)
	for _, x := range []string{"needle", "新建", "+1 -0", "文件工具变更"} {
		if !strings.Contains(s, x) {
			t.Fatal(s)
		}
	}
	if strings.Contains(s, "hidden") {
		t.Fatal(s)
	}
	v.ToggleToolAtDocumentRow(1, 90)
	v.ToggleToolAtDocumentRow(2, 90)
	if !strings.Contains(v.Transcript(90), "hidden") {
		t.Fatal(v.Transcript(90))
	}
}
