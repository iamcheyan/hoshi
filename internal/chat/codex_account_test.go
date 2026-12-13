package chat

import (
	"encoding/base64"
	"testing"
)

func TestCodexAccountLabel(t *testing.T) {
	state := t.TempDir()
	logged, name, err := CodexAccountLabel(state)
	if err != nil || logged || name != "" {
		t.Fatal("empty state")
	}
	jwt := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"email":"person@example.com","name":"Person"}`)) + ".signature"
	if err := writeCodexToken(state, CodexToken{AccessToken: "fixture", IDToken: jwt}); err != nil {
		t.Fatal(err)
	}
	logged, name, err = CodexAccountLabel(state)
	if err != nil || !logged || name != "person@example.com" {
		t.Fatalf("unexpected label %q logged %v error %v", name, logged, err)
	}
	if err := writeCodexToken(state, CodexToken{RefreshToken: "fixture", IDToken: "invalid"}); err != nil {
		t.Fatal(err)
	}
	logged, name, err = CodexAccountLabel(state)
	if err != nil || !logged || name != "" {
		t.Fatal("invalid claim fallback")
	}
}
