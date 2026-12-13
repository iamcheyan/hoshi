package main

import (
	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"testing"
)

func TestModelFavoritesPersistAndSeparateProviders(t *testing.T) {
	st := store.Store{Root: t.TempDir(), Enabled: true}
	a := app{prefs: st}
	c := modelChoice{id: "same", piModel: &chat.PiModel{Provider: "provider-a"}}
	key := a.modelFavoriteKey(c)
	c.piModel = &chat.PiModel{Provider: "provider-b"}
	if key == a.modelFavoriteKey(c) {
		t.Fatal("provider keys collide")
	}
	if err := a.setFavoriteModel(key, true); err != nil {
		t.Fatal(err)
	}
	prefs, err := st.RuntimePreferences()
	if err != nil || len(prefs.FavoriteModels) != 1 || prefs.FavoriteModels[0] != key {
		t.Fatalf("favorites: %+v %v", prefs.FavoriteModels, err)
	}
	b := app{prefs: st}
	if err := b.setFavoriteModel(key, false); err != nil {
		t.Fatal(err)
	}
	prefs, err = st.RuntimePreferences()
	if err != nil || len(prefs.FavoriteModels) != 0 {
		t.Fatalf("favorites after removal: %+v %v", prefs.FavoriteModels, err)
	}
}
