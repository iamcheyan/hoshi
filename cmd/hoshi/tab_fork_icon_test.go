package main

import (
	"testing"

	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestTabViewsPreserveForkState(t *testing.T) {
	state, err := tabstate.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tab := range []tabstate.Tab{{Name: "ordinary"}, {Name: "fork", Fork: true}} {
		if err := state.Add(&tab); err != nil {
			t.Fatal(err)
		}
	}
	c := tabController{state: state}
	views, _ := c.Views()
	if len(views) != 2 || views[0].Fork || !views[1].Fork {
		t.Fatalf("fork state lost in views: %+v", views)
	}
}
