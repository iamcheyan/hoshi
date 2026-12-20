package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/theme"
)

func themeFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "PI_CODING_AGENT_DIR"} {
		t.Setenv(key, root)
	}
	t.Setenv("NVIM_APPNAME", "nvim")
	dir := filepath.Join(root, "nvim", "lazy", "fixture", "colors")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "blue.lua")
	if err := os.WriteFile(path, []byte("error('fixture')"), 0600); err != nil {
		t.Fatal(err)
	}
	old := theme.Current()
	t.Cleanup(func() {
		theme.SetTheme(old)
		theme.LoadDir(t.TempDir())
		t.Setenv("XDG_DATA_HOME", t.TempDir())
		theme.DiscoverNeovim()
	})
	return path
}

func TestThemeCLIList(t *testing.T) {
	themeFixture(t)
	t.Setenv("PATH", t.TempDir())
	var out strings.Builder
	if run([]string{"theme", "list", "--source", "nvim"}, os.Stdin, &out, &out) != 0 || out.String() != "nvim:blue\tnvim\n" {
		t.Fatal(out.String())
	}
	out.Reset()
	if runTheme([]string{"list"}, &out, &out) != 0 || !strings.Contains(out.String(), "blue\tbuiltin\n") || !strings.Contains(out.String(), "nvim:blue\tnvim\n") {
		t.Fatal(out.String())
	}
	if runTheme([]string{"list", "--source", "other"}, &out, &out) != 2 {
		t.Fatal("bad source accepted")
	}
}
