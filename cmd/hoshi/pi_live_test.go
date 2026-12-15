package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamcheyan/hoshi/internal/terminal"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestExternalPiRejectsPromptAndCanFork(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "external.jsonl")
	source := []byte("{\"type\":\"session\",\"version\":3,\"id\":\"external\"}\n{\"type\":\"message\",\"id\":\"u\",\"message\":{\"role\":\"user\",\"content\":\"first\"}}\n")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := store.OpenPiPath(path)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{session: s, history: store.Store{Enabled: true, PiDir: filepath.Join(root, "owned")}, out: io.Discard, printErrors: io.Discard}
	a.dispatch([]terminal.Part{{Text: "do not send"}})
	if !a.requestFailed {
		t.Fatal("external prompt accepted")
	}
	if err := a.preparePiSession(); err == nil {
		t.Fatal("external preparation accepted")
	}
	fork, err := a.history.ForkPiBranch(a.session, a.session.Pi.LeafID())
	if err != nil {
		t.Fatal(err)
	}
	if fork.ExternalPi || fork.Pi == nil || fork.Pi.Path() == path {
		t.Fatal("fork is not independent")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(source) {
		t.Fatal("source changed")
	}
}
func TestExternalPiRefreshReadsAppendedMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	initial := "{\"type\":\"session\",\"version\":3,\"id\":\"external\"}\n{\"type\":\"message\",\"id\":\"u\",\"message\":{\"role\":\"user\",\"content\":\"first\"}}\n"
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := store.OpenPiPath(path)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{session: s}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("{\"type\":\"message\",\"id\":\"a\",\"parentId\":\"u\",\"message\":{\"role\":\"assistant\",\"content\":\"later\"}}\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	a.refreshExternalPi()
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("refresh modified source")
	}
	if len(a.session.Turns) != 1 || a.session.Turns[0].Assistant != "later" {
		t.Fatalf("refresh: %+v", a.session.Turns)
	}
}
