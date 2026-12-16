package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/tabs"
)

func TestPrivatePromptSubmissionIsReadOnly(t *testing.T) {
	c := &tabController{}
	done, err := c.SubmitPrompt("main", &tabs.Session{}, "secondary input")
	if done != nil || err == nil || !strings.Contains(err.Error(), "Read-only") {
		t.Fatalf("submission was accepted: %v", err)
	}
	inbox, results := (&app{}).startPrivatePrompts(context.Background())
	if inbox != nil || results != nil {
		t.Fatal("private polling remains enabled")
	}
	if len(c.privateTabs) != 0 {
		t.Fatal("submission created a queue")
	}
}

func TestTabPrivateBaseIgnoresRelativeXDGStateHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "relative-state")
	if got, want := tabPrivateBase(), filepath.Join(home, ".local", "state", "hoshi", "tabs"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
