//go:build linux

package terminal

import (
	"golang.org/x/sys/unix"
	"strings"
	"testing"
	"time"
)

func waitForModelPopup(t *testing.T, out *lockedOutput) {
	t.Helper()
	for stop := time.Now().Add(time.Second); !strings.Contains(out.String(), "Models"); {
		if time.Now().After(stop) {
			t.Fatal("missing model popup")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestModelFavoriteKeepsFilterAndSelection(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	var out lockedOutput
	e := New(slave, &out)
	called := make(chan int, 1)
	done := make(chan int, 1)
	go func() {
		selected, _ := e.SelectMenu("Models", []Choice{{Label: "other", Favoritable: true}, {Label: "target", Favoritable: true}}, MenuOptions{Large: true, ToggleFavorite: func(index int, favorite bool) error {
			if favorite {
				called <- index
			}
			return nil
		}})
		done <- selected
	}()
	waitForModelPopup(t, &out)
	if _, err := unix.Write(master, []byte("target\x06\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case index := <-called:
		if index != 1 {
			t.Fatalf("favorite index %d", index)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("favorite not toggled")
	}
	select {
	case index := <-done:
		if index != 1 {
			t.Fatalf("selection %d", index)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("selection not returned")
	}
}

func TestModelTabsFilterAndRestoreSearch(t *testing.T) {
	master, slave := openScrollPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	var out lockedOutput
	e := New(slave, &out)
	done := make(chan int, 1)
	go func() {
		i, _ := e.SelectMenu("Models", []Choice{{Label: "target unfavorited", Favoritable: true}, {Label: "target favorite", Favoritable: true, Favorite: true}, {Label: "other", Favoritable: true, Favorite: true}}, MenuOptions{Large: true, FavoriteTabs: [2]string{"All", "Favorites"}, ToggleFavorite: func(int, bool) error { return nil }})
		done <- i
	}()
	waitForModelPopup(t, &out)
	if _, err := unix.Write(master, []byte("target\x1b[C\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got != 1 {
			t.Fatalf("selected %d", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("selection timed out")
	}
}
