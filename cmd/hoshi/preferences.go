package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
	"path/filepath"
	"slices"
)

func (a *app) modelFavoriteKey(c modelChoice) string {
	provider := a.cfg.Provider + "\x00" + a.cfg.Endpoint + "\x00" + a.cfg.Region + "\x00" + a.cfg.Profile
	if c.xai {
		provider = "subscription\x00" + chat.XAIProvider
	} else if c.codex {
		provider = "subscription\x00" + chat.CodexProvider
	} else if c.piModel != nil {
		provider = "pi\x00" + c.piModel.Provider
	} else if c.endpoint != "" {
		provider = "endpoint\x00" + c.endpoint
	}
	sum := sha256.Sum256([]byte(provider + "\x00" + c.id))
	return hex.EncodeToString(sum[:])
}

func (a *app) setFavoriteModel(key string, favorite bool) error {
	if key == "" {
		return errors.New("invalid favorite model")
	}
	if err := a.prefs.UpdateRuntimePreferences(func(p *store.RuntimePreferences) error {
		p.FavoriteModels = slices.DeleteFunc(p.FavoriteModels, func(existing string) bool { return existing == key })
		if favorite {
			p.FavoriteModels = append(p.FavoriteModels, key)
		}
		return nil
	}); err != nil {
		return err
	}
	if a.favoriteModels == nil {
		a.favoriteModels = make(map[string]bool)
	}
	if favorite {
		a.favoriteModels[key] = true
	} else {
		delete(a.favoriteModels, key)
	}
	return nil
}

// cleanModeStore keeps project-specific choices out of the shared preferences.
func (a *app) cleanModeStore() (store.Store, error) {
	cwd := a.cwd()
	if cwd == "" {
		return store.Store{}, errors.New("cannot determine workspace directory")
	}
	sum := sha256.Sum256([]byte(cwd))
	return store.Store{Root: filepath.Join(a.prefs.Root, "workspace-preferences", hex.EncodeToString(sum[:])), Enabled: a.prefs.Enabled}, nil
}

func (a *app) loadCleanMode() (bool, error) {
	st, err := a.cleanModeStore()
	if err != nil {
		return false, err
	}
	p, err := st.RuntimePreferences()
	return p.CleanMode != nil && *p.CleanMode, err
}

func (a *app) saveCleanMode(enabled bool) error {
	st, err := a.cleanModeStore()
	if err != nil {
		return err
	}
	return st.UpdateRuntimePreferences(func(p *store.RuntimePreferences) error { p.CleanMode = &enabled; return nil })
}

// rememberStartup saves only explicit, validated choices, not config defaults
// or transient actions (--help, --current-model, --check-clipboard, update).
func (a *app) rememberStartup(opt store.Options) {
	if opt.Provider != "" || opt.Endpoint != "" || opt.Region != "" || opt.Profile != "" ||
		opt.Thinking != "" || opt.ResponseTimeout != "" || opt.MaxInput != 0 || opt.MaxOutputSet || opt.MaxOutput != 0 ||
		opt.NoSaveImages || opt.SaveImages != nil || opt.Stream != nil || opt.NoTools || opt.Tools != nil ||
		opt.Style != "" {
		a.problem(a.prefs.UpdateRuntimePreferences(func(p *store.RuntimePreferences) error {
			if opt.Provider != "" {
				p.Provider = a.cfg.Provider
			}
			if opt.Endpoint != "" {
				p.Endpoint = a.cfg.Endpoint
			}
			if opt.Region != "" {
				p.Region = a.cfg.Region
			}
			if opt.Profile != "" {
				p.Profile = a.cfg.Profile
			}
			if opt.Thinking != "" {
				p.Thinking = string(a.cfg.Thinking)
			}
			if opt.ResponseTimeout != "" {
				p.ResponseTimeout = a.cfg.ResponseTimeout.String()
			}
			if opt.MaxInput != 0 {
				p.MaxInput = a.cfg.MaxInput
			}
			if opt.MaxOutputSet || opt.MaxOutput != 0 {
				limit := a.cfg.MaxOutput
				p.MaxOutput = &limit
			}
			if opt.NoSaveImages || opt.SaveImages != nil {
				value := a.cfg.SaveImages
				p.SaveImages = &value
			}
			if opt.Stream != nil {
				value := a.cfg.Stream
				p.Stream = &value
			}
			if opt.NoTools || opt.Tools != nil {
				value := a.cfg.Tools
				p.Tools = &value
			}
			if opt.Style != "" {
				p.Style = a.cfg.Style
			}
			return nil
		}))
	}
	if opt.Language != "" {
		a.problem(a.prefs.SaveLanguage(a.lang))
	}
	if opt.Model != "" {
		a.problem(a.history.SaveModel(a.session.Model))
		if a.cfg.Provider == chat.XAIProvider {
			a.problem(a.prefs.UpdateRuntimePreferences(func(p *store.RuntimePreferences) error { p.XAIModel = a.session.Model; return nil }))
		} else if a.cfg.Provider == chat.CodexProvider {
			a.problem(a.prefs.UpdateRuntimePreferences(func(p *store.RuntimePreferences) error { p.CodexModel = a.session.Model; return nil }))
		} else {
			a.problem(a.prefs.SaveModel(a.session.Model))
		}
	}
}
