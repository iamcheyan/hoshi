package main

import (
	"errors"
	"testing"

	"github.com/iamcheyan/hoshi/internal/tabs"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestTabCleanExitKeepsOtherTab(t *testing.T) {
	for _, activeExit := range []bool{true, false} {
		t.Run(map[bool]string{true: "active", false: "background"}[activeExit], func(t *testing.T) {
			root := t.TempDir()
			st, err := tabstate.Open(root, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			a, b := tabstate.Tab{Name: "A"}, tabstate.Tab{Name: "B"}
			if err := st.Add(&a); err != nil {
				t.Fatal(err)
			}
			if err := st.Add(&b); err != nil {
				t.Fatal(err)
			}
			active := b.ID
			if activeExit {
				active = a.ID
			}
			if err := st.Select(active); err != nil {
				t.Fatal(err)
			}
			exited, running := make(chan error, 1), make(chan error, 1)
			exited <- nil
			survivor := &tabs.Session{Done: running}
			c := &tabController{state: st, active: active, sessions: map[string]*tabs.Session{a.ID: {Done: exited}, b.ID: survivor}, messages: map[string]string{}}
			if c.Tick() {
				t.Fatal("host quit while another tab is open")
			}
			list, err := st.List(false)
			if err != nil {
				t.Fatal(err)
			}
			if len(list) != 1 || list[0].ID != b.ID || c.active != b.ID || c.sessions[b.ID] != survivor {
				t.Fatalf("other tab lost: list=%+v active=%s", list, c.active)
			}
			if _, ok := c.sessions[a.ID]; ok {
				t.Fatal("exited tab still running")
			}
			select {
			case <-running:
				t.Fatal("other tab was stopped")
			default:
			}
		})
	}
}

func TestTabFailedExitRemainsVisible(t *testing.T) {
	root := t.TempDir()
	st, err := tabstate.Open(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tab := tabstate.Tab{Name: "A"}
	if err := st.Add(&tab); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	done <- errors.New("failed")
	c := &tabController{state: st, active: tab.ID, sessions: map[string]*tabs.Session{tab.ID: {Done: done}}, messages: map[string]string{}}
	if c.Tick() {
		t.Fatal("host quit on failed child")
	}
	list, err := st.List(false)
	if err != nil || len(list) != 1 || list[0].Status != tabstate.StatusInterrupted {
		t.Fatalf("failed tab not visible: %+v %v", list, err)
	}
}
