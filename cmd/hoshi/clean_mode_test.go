package main

import (
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanModeWorkspacePersistence(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	t.Cleanup(func() { _ = os.Chdir(old) })
	one := filepath.Join(root, "one")
	two := filepath.Join(root, "two")
	for _, p := range []string{one, two} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	a := app{prefs: store.Store{Root: filepath.Join(root, "state"), Enabled: true}}
	if err := os.Chdir(one); err != nil {
		t.Fatal(err)
	}
	if err := a.saveCleanMode(true); err != nil {
		t.Fatal(err)
	}
	restarted := app{prefs: a.prefs}
	if got, err := restarted.loadCleanMode(); err != nil || !got {
		t.Fatalf("reloaded: %v %v", got, err)
	}
	if err := os.Chdir(two); err != nil {
		t.Fatal(err)
	}
	if got, err := restarted.loadCleanMode(); err != nil || got {
		t.Fatalf("other workspace: %v %v", got, err)
	}
	if err := restarted.saveCleanMode(false); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(one); err != nil {
		t.Fatal(err)
	}
	if got, err := restarted.loadCleanMode(); err != nil || !got {
		t.Fatalf("workspace changed: %v %v", got, err)
	}
	if err := restarted.saveCleanMode(false); err != nil {
		t.Fatal(err)
	}
	if got, err := a.loadCleanMode(); err != nil || got {
		t.Fatalf("disabled: %v %v", got, err)
	}
}

func TestCleanCommandTogglesAndRestoresProjection(t *testing.T) {
	v := terminal.NewChatWindow(io.Discard, func() (int, int, int) { return 80, 1, 20 })
	v.PutActivity(nil, terminal.Activity{Title: "tool details", Calls: []terminal.ActivityCall{{Name: "read"}}})
	a := app{chatWindow: v, out: v, lang: "en", prefs: store.Store{Root: t.TempDir(), Enabled: true}}
	for _, enabled := range []bool{true, false, true, false} {
		a.command("/clean")
		if v.FocusedTools() != enabled {
			t.Fatalf("enabled = %v, want %v", v.FocusedTools(), enabled)
		}
		if persisted, err := a.loadCleanMode(); err != nil || persisted != enabled {
			t.Fatalf("persisted %v, %v", persisted, err)
		}
		visible := strings.Contains(v.Transcript(80), "tool details")
		if visible == enabled {
			t.Fatalf("projection after toggle %v: %q", enabled, v.Transcript(80))
		}
	}
	if text := v.Transcript(80); !strings.Contains(text, "Clean mode: on") || !strings.Contains(text, "Clean mode: off") {
		t.Fatal(text)
	}
}
