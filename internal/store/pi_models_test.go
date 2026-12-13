package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPiImageResizeProfileMergesDefinitionAndOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "hoshi"), 0700); err != nil {
		t.Fatal(err)
	}
	data := `{
  /* A comment must not hide profile values. */
  "providers": {
    "custom": {
      "models": [{"id":"vision-v1","inputLimits":{"images":{"resize":{"maxWidth":1200,"maxHeight":900,"jpegQuality":82}}}}],
      "modelOverrides": {"vision-v1":{"inputLimits":{"images":{"resize":{"maxBytes":900000,"jpegQuality":75}}}}},
    },
  },
}`
	if err := os.WriteFile(filepath.Join(dir, "hoshi", "models.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	profile, ok := LoadPiImageResizeProfile("custom", "vision-v1")
	if !ok || profile.MaxWidth == nil || *profile.MaxWidth != 1200 || profile.MaxHeight == nil || *profile.MaxHeight != 900 || profile.MaxBytes == nil || *profile.MaxBytes != 900000 || profile.JPEGQuality == nil || *profile.JPEGQuality != 75 {
		t.Fatalf("profile=%+v ok=%v", profile, ok)
	}
}

func TestLoadPiImageResizeProfileDoesNotMatchDifferentModelOrProvider(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "hoshi"), 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"providers":{"custom":{"models":[{"id":"vision-v1","inputLimits":{"images":{"resize":{"maxWidth":1200}}}}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "hoshi", "models.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range [][2]string{{"custom", "other"}, {"other", "vision-v1"}} {
		if _, ok := LoadPiImageResizeProfile(key[0], key[1]); ok {
			t.Fatalf("unexpected profile match for %v", key)
		}
	}
}
