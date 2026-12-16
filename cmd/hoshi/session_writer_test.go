package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"

	"github.com/iamcheyan/hoshi/internal/pimsg"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestInteractiveWriterSnapshot(t *testing.T) {
	chdirProject(t)
	h := store.Store{Enabled: true, PiDir: t.TempDir()}
	open := func(path string) *app {
		a := &app{interactive: true, history: h, out: io.Discard, session: h.New("new", "model")}
		t.Cleanup(a.releaseSessionWriter)
		ok, err := (startupOptions{session: path}).selectSession(a, "model", false)
		if err != nil || !ok {
			t.Fatalf("select: %v, %v", ok, err)
		}
		return a
	}
	owner := open("")
	appendPrompt := func(text string) {
		if _, err := owner.session.Pi.AppendMessage(pimsg.Message{Role: pimsg.RoleUser, Content: []byte(text)}); err != nil {
			t.Fatal(err)
		}
	}
	appendPrompt(`"first"`)
	path := owner.session.Pi.Path()
	reader := open(path)
	if !reader.sessionSnapshot || reader.session.ExternalPi || len(reader.session.Turns) != 1 {
		t.Fatal("expected native read-only history after first flush")
	}
	reader.command("/name edited")
	if reader.session.Name == "edited" || !errors.Is(reader.deleteSelectedSession(reader.session), store.ErrSessionOpen) {
		t.Fatal("snapshot allowed edits")
	}
	appendPrompt(`"later"`)
	reader.refreshExternalPi()
	if len(reader.session.Turns) != 1 {
		t.Fatal("snapshot refreshed")
	}
	id := owner.session.ID
	reader.command("/new")
	reader.command("/resume " + id)
	if !reader.sessionSnapshot || reader.session.ID != id {
		t.Fatal("resume did not enter snapshot")
	}
	owner.command("/new")
	reader.command("/resume " + id)
	if reader.sessionSnapshot || reader.unlockWriter == nil || reader.session.ID != id {
		t.Fatal("switch did not release previous writer")
	}
	reader.releaseSessionWriter()
	if open(path).sessionSnapshot {
		t.Fatal("exit did not release writer")
	}
}

func TestInteractiveWriterProcess(t *testing.T) {
	const key = "HOSHI_TEST_WRITER_PATH"
	if path := os.Getenv(key); path != "" {
		h := store.Store{Enabled: true, PiDir: t.TempDir()}
		s, err := h.OpenPiTarget(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.TrySessionWriter(s); !errors.Is(err, store.ErrSessionOpen) {
			t.Fatalf("second process: %v", err)
		}
		return
	}
	h := store.Store{Enabled: true, PiDir: t.TempDir()}
	s := h.New("new", "model")
	unlock, err := h.TrySessionWriter(s)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	turn, err := h.TrySessionTurn(s)
	if err != nil {
		t.Fatal(err)
	}
	turn()
	cmd := exec.Command(os.Args[0], "-test.run=^TestInteractiveWriterProcess$")
	cmd.Env = append(os.Environ(), key+"="+s.Pi.Path())
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
}
