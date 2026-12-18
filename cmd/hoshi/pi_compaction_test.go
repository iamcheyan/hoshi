package main

import (
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestPiConversationPreservesExplicitCompactionSettings(t *testing.T) {
	reserve, recent := 1200, 2400
	settings := store.PiRunSettings{}
	settings.Compaction.ReserveTokens = &reserve
	settings.Compaction.KeepRecentTokens = &recent
	a := app{cfg: store.Settings{PiRun: settings}}
	got := a.piConversation()
	if got.Settings.Compaction.ReserveTokens != &reserve || got.Settings.Compaction.KeepRecentTokens != &recent {
		t.Fatalf("Pi compaction settings were changed: %+v", got.Settings.Compaction)
	}
}
