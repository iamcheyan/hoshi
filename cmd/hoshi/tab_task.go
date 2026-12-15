package main

import (
	"os"
	"strings"
	"unicode"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

// A fork task is prose, so preserve quotes, backslashes and internal whitespace.
func splitCommandWords(msg string) ([]string, error) {
	text := strings.TrimSpace(msg)
	if i := strings.IndexFunc(text, unicode.IsSpace); i > 0 && tabCommandAction(text[:i]) == "fork" {
		return []string{text[:i], strings.TrimSpace(text[i:])}, nil
	}
	return splitWords(msg)
}

func (a *app) tabActionTask(action string, source *store.Session, task string) error {
	ev := tabEvent{Action: action, Task: task}
	if source != nil {
		ev.Path = source.ListPath
		if source.Pi != nil {
			ev.Path = source.Pi.Path()
			ev.Leaf = source.Pi.LeafID()
		}
	}
	return sendTabEvent(ev)
}

func takeTabLeaf() string {
	leaf := os.Getenv("HOSHI_TAB_LEAF")
	_ = os.Unsetenv("HOSHI_TAB_LEAF")
	if os.Getenv("HOSHI_TAB_CHILD") != "1" {
		return ""
	}
	return strings.TrimSpace(leaf)
}

// Consume before startup can launch subprocesses. Bypass CLI input expansion.
func takeTabTask() []terminal.Part {
	task := os.Getenv("HOSHI_TAB_TASK")
	_ = os.Unsetenv("HOSHI_TAB_TASK")
	if os.Getenv("HOSHI_TAB_CHILD") != "1" || strings.TrimSpace(task) == "" {
		return nil
	}
	return []terminal.Part{{Text: task}}
}
