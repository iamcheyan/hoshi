package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func testMCPConfigDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("APPDATA", root)
	setTestHome(t, root)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		t.Fatal("configuration directory is outside the test root")
	}
	return dir
}

func TestMCPManageExposurePreservesConfig(t *testing.T) {
	dir := testMCPConfigDir(t)
	path := filepath.Join(dir, "hoshi", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	original := `{"other":{"keep":true},"mcpServers":{"example":{"command":"test","unknown":"preserved","toolExposure":{"x":"hidden"}}}}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := runMCP([]string{"exposure", "example", "hidden"}, &out, &stderr); code != 0 {
		t.Fatalf("%d: %s", code, stderr.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	var servers map[string]map[string]json.RawMessage
	if err := json.Unmarshal(root["mcpServers"], &servers); err != nil {
		t.Fatal(err)
	}
	entry := servers["example"]
	if string(entry["exposure"]) != `"hidden"` || string(entry["unknown"]) != `"preserved"` || len(entry["toolExposure"]) == 0 || len(root["other"]) == 0 {
		t.Fatalf("fields lost: %s", data)
	}
	before := string(data)
	if code := runMCP([]string{"exposure", "example", "codemode"}, &out, &stderr); code != 2 {
		t.Fatalf("unsupported exposure: %d", code)
	}
	data, err = os.ReadFile(path)
	if err != nil || string(data) != before {
		t.Fatal("invalid exposure modified config")
	}
}
