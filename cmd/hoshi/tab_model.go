package main

import (
	"fmt"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

// tabApp selects a backend from the tab's recorded provider and model. The
// source session supplies metadata only; its history is never attached to the
// child app, so it cannot be sent to a different provider.
func tabApp(base *app, t tabstate.Tab, source store.Session) (*app, error) {
	if base == nil {
		return nil, fmt.Errorf("tab base app is unavailable")
	}
	provider, model := t.Settings.Provider, t.Settings.Model
	if source.Pi != nil {
		state := source.Pi.ContextState()
		if state.Model != nil {
			if provider == "" {
				provider = state.Model.Provider
			}
			if model == "" {
				model = state.Model.ModelID
			}
		}
	}
	if model == "" {
		model = source.Model
	}
	if model == "" {
		model = base.session.Model
	}
	baseProvider := piProviderForSettings(base.cfg)
	if provider == "" {
		provider = baseProvider
	}

	child := app{cfg: base.cfg, session: store.Session{Model: model}}
	// Preserve the resolved backend without inheriting the base session.
	if base.backend != nil && model == base.session.Model && provider == baseProvider {
		child.backend = base.backend
		return &child, nil
	}

	// An explicit CLI endpoint is represented by the already-resolved base
	// OpenAI configuration. Honor it for OpenAI tabs, as normal startup does.
	if provider == "openai" && baseProvider == "openai" && base.cfg.Provider == "openai" {
		child.backend = chat.NewOpenAIWithReadTimeout(child.cfg.Endpoint, child.cfg.Stream, child.cfg.ResponseTimeout)
		return &child, nil
	}
	switch provider {
	case chat.CodexProvider, chat.XAIProvider, chat.NPUProvider, "bedrock", "amazon-bedrock":
		// These providers have dedicated backends below.
	default:
		// Resolve named Pi models before store.Load validates built-in providers.
		models, loadErr := chat.LoadPiModels()
		if loadErr != nil {
			return nil, loadErr
		}
		for _, m := range models {
			if m.Provider != provider || m.ID != model {
				continue
			}
			backend, backendErr := chat.NewPiModelBackend(m, base.cfg.Stream, base.cfg.ResponseTimeout)
			if backendErr != nil {
				return nil, backendErr
			}
			resolved, endpointErr := base.cfg.WithOpenAIEndpoint(m.Endpoint)
			if endpointErr != nil {
				return nil, endpointErr
			}
			resolved.PiProvider, resolved.Model = m.Provider, m.ID
			child.cfg, child.backend = resolved, backend
			return &child, nil
		}
	}

	// Pi provider IDs may describe an OpenAI-compatible endpoint rather than
	// a backend that store.Load accepts directly.
	loadOpts := store.Options{Provider: provider, Model: model}
	switch provider {
	case chat.CodexProvider, chat.XAIProvider, chat.NPUProvider, "bedrock", "openai":
	case "amazon-bedrock":
		loadOpts.Provider = "bedrock"
	default:
		if endpoint, ok := chat.PiProviderEndpoint(provider); ok {
			loadOpts.Provider = "openai"
			loadOpts.Endpoint = endpoint
		}
	}
	cfg, err := store.Load(loadOpts)
	if err != nil {
		return nil, err
	}
	if loadOpts.Endpoint != "" {
		cfg.PiProvider = provider
	}
	child.cfg = cfg
	switch cfg.Provider {
	case chat.CodexProvider:
		child.backend = chat.NewStoredCodex(cfg.StateDir, cfg.ResponseTimeout)
	case chat.XAIProvider:
		child.backend = chat.NewStoredXAI(cfg.StateDir, cfg.ResponseTimeout)
	case chat.NPUProvider:
		child.backend = chat.NewNPU(cfg.NPUModelDir, cfg.NPUPython, cfg.Stream)
	case "bedrock":
		child.backend = chat.NewBedrock(cfg.Region, cfg.Profile)
	default:
		if cfg.Provider != "openai" || cfg.Endpoint == "" {
			return nil, fmt.Errorf("tab provider %q is unavailable", provider)
		}
		child.backend = chat.NewOpenAIWithReadTimeout(cfg.Endpoint, cfg.Stream, cfg.ResponseTimeout)
	}
	return &child, nil
}
