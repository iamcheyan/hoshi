package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestXAIAuthStatusAndLogoutWithoutCredentials(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var out, errout bytes.Buffer
	if code := runAuth([]string{"xai", "status"}, &out, &errout); code != 0 || !strings.Contains(out.String(), "not signed in") {
		t.Fatalf("status=%d output=%q error=%q", code, out.String(), errout.String())
	}
	out.Reset()
	if code := runAuth([]string{"xai", "logout"}, &out, &errout); code != 0 {
		t.Fatalf("logout=%d error=%q", code, errout.String())
	}
	if code := runAuth([]string{"xai", "bogus"}, &out, &errout); code != 2 {
		t.Fatalf("invalid=%d", code)
	}
}
