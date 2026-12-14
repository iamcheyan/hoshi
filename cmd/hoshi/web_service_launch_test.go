package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamcheyan/hoshi/internal/store"
)

func TestPublicWebFlagsAreRemoved(t *testing.T) {
	var out, errOut bytes.Buffer
	if got := run([]string{"--web"}, nil, &out, &errOut); got != 2 {
		t.Fatalf("run(--web) = %d, want 2", got)
	}
	if bytes.Contains(errOut.Bytes(), []byte("start the local browser chat service")) {
		t.Fatal("public web flag is still registered")
	}
}

func TestWebServiceStatusRequiresOwnedProcess(t *testing.T) {
	stateDir := t.TempDir()
	cfg := store.Settings{StateDir: stateDir, WebAddr: "127.0.0.1:8765"}
	if err := os.WriteFile(filepath.Join(stateDir, "web-service.json"), []byte(`{"pid":1,"address":"127.0.0.1:8765"}
`), 0600); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: cfg}
	if got := a.webServiceStatus(); got != "Web service: stopped · http://127.0.0.1:8765/" {
		t.Fatalf("stale service status = %q", got)
	}
}
