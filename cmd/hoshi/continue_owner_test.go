package main

import (
	"os"
	"testing"

	"github.com/iamcheyan/hoshi/internal/pimsg"
	pisession "github.com/iamcheyan/hoshi/internal/session"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestContinueSkipsExternalPiSessions(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := store.Store{PiDir: dir, Enabled: true}
	owned, err := h.NewPiSessionWithID("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owned.AppendMessage(pimsg.Message{Role: pimsg.RoleUser, Content: []byte(`"owned"`)}); err != nil {
		t.Fatal(err)
	}
	external, err := pisession.Create(cwd, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := external.AppendMessage(pimsg.Message{Role: pimsg.RoleUser, Content: []byte(`"external"`)}); err != nil {
		t.Fatal(err)
	}
	a := app{history: h, session: store.Session{ID: "initial"}}
	ok, err := (startupOptions{latest: true, sessionDir: dir}).selectSession(&a, "model", false)
	if err != nil || !ok || a.session.ID != owned.ID() || a.session.ExternalPi {
		t.Fatalf("selected %q, external=%v, ok=%v, err=%v", a.session.ID, a.session.ExternalPi, ok, err)
	}
}

func TestContinueWithoutHoshiSessionKeepsNewSession(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err = pisession.Create(cwd, dir); err != nil {
		t.Fatal(err)
	}
	a := app{history: store.Store{PiDir: dir, Enabled: true}, session: store.Session{ID: "initial"}}
	ok, err := (startupOptions{latest: true, sessionDir: dir}).selectSession(&a, "model", false)
	if err != nil || !ok || a.session.ID != "initial" {
		t.Fatalf("selected %q, ok=%v, err=%v", a.session.ID, ok, err)
	}
}
