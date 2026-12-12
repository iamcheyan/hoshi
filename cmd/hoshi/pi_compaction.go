package main

import (
	"context"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

func (a *app) piConversation() store.PiConversation {
	window := a.modelContextWindow()
	settings := a.cfg.PiRun
	localModel := a.isLocalModel()
	if localModel {
		reserve, recent := ecoCompactionBudget(window)
		if !a.ecoActive() && window > 0 {
			reserve, recent = min(16384, window/4), min(20000, window/2)
		}
		if settings.Compaction.ReserveTokens == nil {
			settings.Compaction.ReserveTokens = &reserve
		}
		if settings.Compaction.KeepRecentTokens == nil {
			settings.Compaction.KeepRecentTokens = &recent
		}
	}
	return store.PiConversation{Session: a.session.Pi, Backend: a.backend, Window: window, Settings: settings, EstimateRequest: localModel}
}

func ecoCompactionBudget(window int) (reserve, recent int) {
	if window <= 0 {
		return 2048, 4096
	}
	reserve = min(16384, max(512, window/8))
	recent = min(20000, max(512, window/4))
	return reserve, recent
}

func (a *app) compactPiIfNeeded(ctx context.Context, p store.PiConversation, req chat.Request) error {
	changed, err := p.CompactIfNeeded(ctx, req)
	if changed && a.printErrors == nil {
		a.line(a.tr("已压缩上下文。", "Context compacted.", "文脈を圧縮しました。"))
	}
	return err
}

func (a *app) compactPiContext(ctx context.Context) (bool, error) {
	if err := a.preparePiSession(); err != nil {
		return false, err
	}
	provider := piProviderForSettings(a.cfg)
	req := chat.Request{Model: a.session.Model, Provider: provider, API: piProviderAPI(provider), Thinking: a.cfg.Thinking}
	return a.piConversation().Compact(ctx, req)
}
