package store

import (
	"path/filepath"
	"testing"
)

func TestWebPiSessionsDefaultAndExplicitSettings(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, tc := range []struct {
		name, config string
		want         bool
	}{
		{"missing setting", "[web]\nenabled = true\n", true},
		{"explicit false", "[web]\npi_sessions = false\n", false},
		{"explicit true", "[web]\npi_sessions = true\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestFile(t, path, tc.config)
			cfg, err := Load(Options{ConfigPath: path})
			if err != nil || cfg.WebPiSessions != tc.want {
				t.Fatalf("WebPiSessions = %v, want %v; error = %v", cfg.WebPiSessions, tc.want, err)
			}
		})
	}

	// A saved UI choice takes precedence over TOML, including explicit false.
	prefs := Store{Root: mustStateDirectory(t), Enabled: true}
	for _, enabled := range []bool{false, true} {
		if err := prefs.UpdateRuntimePreferences(func(p *RuntimePreferences) error {
			p.WebPiSessions = &enabled
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(Options{ConfigPath: path})
		if err != nil || cfg.WebPiSessions != enabled {
			t.Fatalf("saved WebPiSessions = %v, want %v; error = %v", cfg.WebPiSessions, enabled, err)
		}
	}
}

func mustStateDirectory(t *testing.T) string {
	t.Helper()
	dir, err := StateDirectory()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
