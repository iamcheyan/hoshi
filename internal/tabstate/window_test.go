package tabstate

import "testing"

func TestIndependentWindows(t *testing.T) {
	root := t.TempDir()
	a, b := NewWindow(root), NewWindow(root)
	tab := Tab{Name: "Main", Worktree: root}
	if err := a.Add(&tab); err != nil {
		t.Fatal(err)
	}
	if other, err := b.List(true); err != nil || len(other) != 0 {
		t.Fatal("second window inherited tabs", err)
	}
	state, err := a.Load()
	if err != nil {
		t.Fatal(err)
	}
	state.Tabs[0].Name = "changed"
	if tabs, err := a.List(true); err != nil || tabs[0].Name != "Main" {
		t.Fatal("window snapshot was not isolated", err)
	}
}
