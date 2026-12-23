package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

// This private entry point receives effective settings over an anonymous pipe.
// Settings and credentials never appear in process arguments or temporary files.
const webServiceCommand = "__hoshi_web_service"

type webServiceLaunch struct {
	Settings store.Settings
	History  store.Store
	Model    string
	Language string
}

func runInternalWebService(args []string, out, stderr io.Writer) int {
	if len(args) != 1 {
		return 2
	}
	var launch webServiceLaunch
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 8<<20)).Decode(&launch); err != nil {
		fmt.Fprintln(stderr, "internal web service requires launch settings")
		return 2
	}
	cfg := launch.Settings
	if !cfg.History || !launch.History.Enabled || launch.Model == "" || args[0] != cfg.WebAddr {
		return 2
	}
	cfg, backend, err := webServiceBackendForModel(cfg, launch.Model)
	if err != nil {
		fmt.Fprintln(stderr, clean(err.Error()))
		return 1
	}
	server, listener, err := startWebService(cfg, launch.History, backend, launch.Model, launch.Language, cfg.WebAddr)
	if err != nil {
		fmt.Fprintln(stderr, clean(err.Error()))
		return 1
	}
	defer listener.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if _, err := io.WriteString(out, "1"); err != nil {
		return 1
	}
	if err := runWebServiceUntil(ctx, server, listener); err != nil {
		return 1
	}
	return 0
}

func webServiceBackendForModel(cfg store.Settings, model string) (store.Settings, chat.Backend, error) {
	if cfg.Provider == "openai" {
		if models, err := chat.LoadPiModels(); err == nil {
			for _, m := range models {
				if m.Provider == cfg.PiProvider && m.ID == model {
					resolved, resolveErr := cfg.WithOpenAIEndpoint(m.Endpoint)
					if resolveErr != nil {
						return cfg, nil, resolveErr
					}
					resolved.PiProvider = m.Provider
					backend, backendErr := chat.NewPiModelBackend(m, resolved.Stream, resolved.ResponseTimeout)
					if backendErr != nil {
						return cfg, nil, backendErr
					}
					return resolved, backend, nil
				}
			}
		}
	}
	return cfg, webServiceBackend(cfg), nil
}

func webServiceBackend(cfg store.Settings) chat.Backend {
	switch cfg.Provider {
	case chat.XAIProvider:
		return chat.NewStoredXAI(cfg.StateDir, cfg.ResponseTimeout)
	case chat.CodexProvider:
		return chat.NewStoredCodex(cfg.StateDir, cfg.ResponseTimeout)
	case chat.NPUProvider:
		return chat.NewNPU(cfg.NPUModelDir, cfg.NPUPython, cfg.Stream)
	case "bedrock":
		return chat.NewBedrock(cfg.Region, cfg.Profile)
	default:
		return chat.NewOpenAIWithReadTimeout(cfg.Endpoint, cfg.Stream, cfg.ResponseTimeout)
	}
}

func (a *app) webServiceStatus() string {
	if state, err := readWebServiceState(a.cfg); err == nil && isWebServiceProcess(state) {
		return "Web service: running · " + webServiceDetails(state.Address)
	}
	return "Web service: stopped · " + webServiceDetails(a.cfg.WebAddr)
}
