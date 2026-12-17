package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBedrockQualifiedCLI(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	for _, k := range []string{"HOME", "PI_CODING_AGENT_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME"} {
		t.Setenv(k, root)
	}
	for _, k := range []string{"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI"} {
		t.Setenv(k, "")
	}
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(root, "aws-config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(root, "aws-credentials"))
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); http.NotFound(w, r) }))
	defer server.Close()
	config := filepath.Join(root, "config.toml")
	if err := os.WriteFile(config, []byte(fmt.Sprintf("[chat]\nprovider=\"openai\"\n[openai]\nendpoint=%q\nmodel_id=\"default-model\"\n[ui]\nlanguage=\"en\"\n", server.URL+"/v1/chat/completions")), 0600); err != nil {
		t.Fatal(err)
	}
	const id = "jp.anthropic.claude-haiku-5-5"
	var out, diag bytes.Buffer
	rc := run([]string{"--config", config, "-model", "amazon-bedrock/" + id, "--no-session", "--print", "hello"}, nil, &out, &diag)
	if rc == 0 || hits.Load() != 0 || !strings.Contains(out.String()+diag.String(), "AWS region is missing") {
		t.Errorf("exit=%d OpenAI hits=%d output=%q error=%q", rc, hits.Load(), out.String(), diag.String())
	}
	for _, tc := range []struct{ model, want string }{{"amazon-bedrock/" + id, id}, {"bedrock/" + id, id}, {"vendor/model", "vendor/model"}, {"amazon-bedrock/arn:aws:bedrock:us-east-1:123456789012:inference-profile/example", "arn:aws:bedrock:us-east-1:123456789012:inference-profile/example"}} {
		out.Reset()
		diag.Reset()
		if run([]string{"--config", config, "--model", tc.model, "--current-model"}, nil, &out, &diag) != 0 || strings.TrimSpace(out.String()) != tc.want {
			t.Errorf("%s: got %q err %q", tc.model, out.String(), diag.String())
		}
	}
}
