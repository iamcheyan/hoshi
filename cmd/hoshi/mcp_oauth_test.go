package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofrs/flock"
	"golang.org/x/oauth2"
)

func TestMCPOAuthPersistenceRefresh(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var refreshes int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			r.ParseForm()
			if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "refresh" {
				t.Error("bad refresh request")
			}
			refreshes++
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token":"new","refresh_token":"rotated","token_type":"Bearer","expires_in":3600}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer new" {
			t.Error("missing refreshed token")
		}
		fmt.Fprint(w, "ok")
	}))
	defer server.Close()
	endpoint := server.URL + "/mcp"
	path, _ := mcpOAuthPath(endpoint)
	if err := saveMCPOAuth(path, mcpOAuthSession{Config: oauth2.Config{ClientID: "client", Endpoint: oauth2.Endpoint{TokenURL: server.URL + "/token", AuthStyle: oauth2.AuthStyleInParams}}, Token: &oauth2.Token{AccessToken: "old", RefreshToken: "refresh", Expiry: time.Now().Add(-time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	client, err := mcpOAuthClient(endpoint, http.DefaultTransport)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Get(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved mcpOAuthSession
	if json.Unmarshal(b, &saved) != nil || saved.Token.RefreshToken != "rotated" || refreshes != 1 {
		t.Fatal("refresh was not persisted")
	}
	info, _ := os.Stat(path)
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v", info.Mode())
	}
	other, _ := mcpOAuthPath(server.URL + "/other")
	if other == path {
		t.Fatal("endpoint sessions collide")
	}
}

func TestMCPOAuthLogin(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("HOSHI_TRUST_PROJECT_MCP", "0")
	var base string
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+"access" {
			w.Header().Set("WWW-Authenticate", "Bearer "+fmt.Sprintf(`resource_metadata="%s/.well-known/oauth-protected-resource/mcp"`, base))
			http.Error(w, "unauthorized", 401)
			return
		}
		var request struct {
			ID json.RawMessage `json:"id"`
		}
		json.NewDecoder(r.Body).Decode(&request)
		if len(request.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"test","version":"1"}}}`, request.ID)
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, base+"/mcp", base)
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"response_types_supported":["code"],"code_challenge_methods_supported":["S256"]}`, base, base+"/authorize", base+"/token", base+"/register")
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		var v map[string]any
		json.NewDecoder(r.Body).Decode(&v)
		v["client_id"] = "client"
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(v)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("code_verifier") == "" {
			t.Error("missing PKCE")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","token_type":"Bearer","expires_in":3600}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	base = server.URL
	path := filepath.Join(t.TempDir(), "mcp.json")
	os.WriteFile(path, []byte(fmt.Sprintf(`{"mcpServers":{"test":{"url":%q}}}`, base+"/mcp")), 0600)
	reader, writer := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- mcpLogin(path, "test", writer, io.Discard); writer.Close() }()
	buf := make([]byte, 8192)
	n, err := reader.Read(buf)
	if err != nil {
		t.Fatalf("login did not provide URL: %v", err)
	}
	raw := strings.TrimSpace(strings.TrimPrefix(string(buf[:n]), "Open this URL to authorize MCP: "))
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	callback, err := url.Parse(u.Query().Get("redirect_uri"))
	if err != nil || callback.Host == "" {
		t.Fatalf("bad redirect: %s", raw)
	}
	q := callback.Query()
	q.Set("code", "injected")
	q.Set("state", "wrong")
	callback.RawQuery = q.Encode()
	bad, err := http.Get(callback.String())
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid state status: %d", bad.StatusCode)
	}
	q.Set("code", "code")
	q.Set("state", u.Query().Get("state"))
	callback.RawQuery = q.Encode()
	resp, err := http.Get(callback.String())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	go io.Copy(io.Discard, reader)
	if code := <-done; code != 0 {
		t.Fatal("login failed")
	}
	p, _ := mcpOAuthPath(base + "/mcp")
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}

func TestMCPOAuthConcurrentRefresh(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"new","refresh_token":"rotated","expires_in":3600}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "session.json")
	original := mcpOAuthSession{Config: oauth2.Config{ClientID: "id", Endpoint: oauth2.Endpoint{TokenURL: server.URL, AuthStyle: oauth2.AuthStyleInParams}}, Token: &oauth2.Token{AccessToken: "old", RefreshToken: "old-refresh", Expiry: time.Now().Add(-time.Hour)}}
	if err := saveMCPOAuth(path, original); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := mcpOAuthSource{path: path, config: original.Config, token: original.Token}
			tok, err := s.Token()
			if err != nil || tok.AccessToken != "new" {
				t.Errorf("token: %v %v", tok, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("refresh requests: %d", calls.Load())
	}
}

func TestMCPOAuthSaveFailureKeepsRotatedToken(t *testing.T) {
	var calls atomic.Int32
	path := filepath.Join(t.TempDir(), "session.json")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		os.Remove(path)
		os.Mkdir(path, 0700)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"new","refresh_token":"rotated","expires_in":3600}`)
	}))
	defer server.Close()
	original := mcpOAuthSession{Config: oauth2.Config{ClientID: "id", Endpoint: oauth2.Endpoint{TokenURL: server.URL, AuthStyle: oauth2.AuthStyleInParams}}, Token: &oauth2.Token{AccessToken: "old", RefreshToken: "old-refresh", Expiry: time.Now().Add(-time.Hour)}}
	if err := saveMCPOAuth(path, original); err != nil {
		t.Fatal(err)
	}
	source := mcpOAuthSource{path: path, config: original.Config, token: original.Token}
	if _, err := source.Token(); err == nil {
		t.Fatal("expected save failure")
	}
	if source.token.RefreshToken != "rotated" {
		t.Fatal("rotated token lost")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// Another process must stop even when the old session still exists.
	if err := saveMCPOAuth(path, original); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPOAuthBlockedProcess$")
	cmd.Env = append(os.Environ(), "HOSHI_OAUTH_BLOCKED_TEST="+path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("blocked process: %v %s", err, output)
	}
	if calls.Load() != 1 {
		t.Fatal("another process refreshed stale token")
	}
	tok, err := source.Token()
	if err != nil || tok.RefreshToken != "rotated" || calls.Load() != 1 {
		t.Fatalf("retry: %v %v calls %d", tok, err, calls.Load())
	}
}

func TestMCPOAuthUnsentRefreshCanRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	session := mcpOAuthSession{Config: oauth2.Config{ClientID: "id"}, Token: &oauth2.Token{AccessToken: "old", Expiry: time.Now().Add(-time.Hour)}}
	if err := saveMCPOAuth(path, session); err != nil {
		t.Fatal(err)
	}
	source := mcpOAuthSource{path: path}
	for i := 0; i < 2; i++ {
		if _, err := source.Token(); err == nil || strings.Contains(err.Error(), "interrupted") {
			t.Fatalf("attempt %d: %v", i, err)
		}
		if _, err := os.Stat(path + ".refreshing"); !os.IsNotExist(err) {
			t.Fatalf("marker remains: %v", err)
		}
	}
}

func TestMCPOAuthDirtyTokenSavedBeforeAnotherRefresh(t *testing.T) {
	var calls atomic.Int32
	var syncs atomic.Int32
	path := filepath.Join(t.TempDir(), "session.json")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 2 {
			if syncs.Load() < 5 {
				t.Error("previous rotation was not durably completed before another refresh")
			}
			data, err := os.ReadFile(path)
			var saved mcpOAuthSession
			if err != nil || json.Unmarshal(data, &saved) != nil || saved.Token.RefreshToken != "rotated" {
				t.Error("rotated token was not saved before the next refresh")
			}
			if _, err := os.Stat(path + ".refreshing"); err != nil {
				t.Error("new refresh must have a durable marker")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"new","refresh_token":"rotated","expires_in":1}`)
	}))
	defer server.Close()
	session := mcpOAuthSession{Config: oauth2.Config{ClientID: "id", Endpoint: oauth2.Endpoint{TokenURL: server.URL, AuthStyle: oauth2.AuthStyleInParams}}, Token: &oauth2.Token{AccessToken: "old", RefreshToken: "old", Expiry: time.Now().Add(-time.Hour)}}
	if err := saveMCPOAuth(path, session); err != nil {
		t.Fatal(err)
	}
	source := mcpOAuthSource{path: path, syncDir: func(dir string) error {
		if syncs.Add(1) == 2 {
			return fmt.Errorf("injected persistence sync failure")
		}
		return syncMCPOAuthDir(dir)
	}}
	if _, err := source.Token(); err == nil {
		t.Fatal("expected sync failure")
	}
	tok, err := source.Token()
	if err != nil || tok.RefreshToken != "rotated" || calls.Load() != 2 {
		t.Fatalf("retry: %v %v calls=%d", tok, err, calls.Load())
	}
}

func TestMCPOAuthMarkerRemovalSyncRetry(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"new","refresh_token":"rotated","expires_in":3600}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "session.json")
	session := mcpOAuthSession{Config: oauth2.Config{ClientID: "id", Endpoint: oauth2.Endpoint{TokenURL: server.URL, AuthStyle: oauth2.AuthStyleInParams}}, Token: &oauth2.Token{AccessToken: "old", RefreshToken: "old", Expiry: time.Now().Add(-time.Hour)}}
	if err := saveMCPOAuth(path, session); err != nil {
		t.Fatal(err)
	}
	syncs := 0
	source := mcpOAuthSource{path: path, syncDir: func(dir string) error {
		syncs++
		if syncs == 3 {
			return fmt.Errorf("injected directory sync failure")
		}
		return syncMCPOAuthDir(dir)
	}}
	if _, err := source.Token(); err == nil {
		t.Fatal("expected sync failure")
	}
	if _, err := os.Stat(path + ".refreshing"); !os.IsNotExist(err) {
		t.Fatalf("marker remains: %v", err)
	}
	tok, err := source.Token()
	if err != nil || tok.RefreshToken != "rotated" || calls.Load() != 1 {
		t.Fatalf("retry: %v %v calls=%d", tok, err, calls.Load())
	}
}

func TestMCPOAuthHTTPRestrictions(t *testing.T) {
	client := mcpOAuthHTTPClient("https://example.com/mcp")
	for _, target := range []string{"http://127.0.0.1/", "https://127.0.0.1/", "https://192." + "168.1.1/", "https://169.254.169.254/"} {
		if resp, err := client.Get(target); err == nil {
			resp.Body.Close()
			t.Errorf("allowed %s", target)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
	}))
	defer server.Close()
	local := mcpOAuthHTTPClient(server.URL)
	resp, err := local.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("redirect followed: %d", resp.StatusCode)
	}
}

func TestMCPOAuthRefreshProcesses(t *testing.T) {
	if path := os.Getenv("HOSHI_OAUTH_PROCESS_TEST"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var session mcpOAuthSession
		if err = json.Unmarshal(data, &session); err != nil {
			t.Fatal(err)
		}
		source := mcpOAuthSource{path: path, config: session.Config, token: session.Token}
		if _, err = source.Token(); err != nil {
			t.Fatal(err)
		}
		return
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(100 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"new","refresh_token":"rotated","expires_in":3600}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "session.json")
	session := mcpOAuthSession{Config: oauth2.Config{ClientID: "id", Endpoint: oauth2.Endpoint{TokenURL: server.URL, AuthStyle: oauth2.AuthStyleInParams}}, Token: &oauth2.Token{AccessToken: "old", RefreshToken: "old-refresh", Expiry: time.Now().Add(-time.Hour)}}
	if err := saveMCPOAuth(path, session); err != nil {
		t.Fatal(err)
	}
	var commands []*exec.Cmd
	for i := 0; i < 4; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMCPOAuthRefreshProcesses$")
		cmd.Env = append(os.Environ(), "HOSHI_OAUTH_PROCESS_TEST="+path)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		commands = append(commands, cmd)
	}
	for _, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("refresh requests: %d", calls.Load())
	}
}

func TestMCPOAuthBlockedProcess(t *testing.T) {
	path := os.Getenv("HOSHI_OAUTH_BLOCKED_TEST")
	if path == "" {
		return
	}
	source := mcpOAuthSource{path: path}
	if _, err := source.Token(); err == nil || !strings.Contains(err.Error(), "interrupted") {
		t.Fatalf("expected fail-closed: %v", err)
	}
}

func TestMCPOAuthSpecialAddresses(t *testing.T) {
	for _, ip := range []string{"100.64.0.1", "100.127.255.255", "0.1.2.3", "192.0.0.1", "192.0.2.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "240.0.0.1", "::ffff:100.64.0.1", "2001:db8::1", "2002:0808:0808::1", "64:ff9b::808:808"} {
		if mcpOAuthPublicIP(net.ParseIP(ip)) {
			t.Errorf("allowed %s", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !mcpOAuthPublicIP(net.ParseIP(ip)) {
			t.Errorf("blocked %s", ip)
		}
	}
}

func TestMCPOAuthLoginWaitsForRefreshLockAndRecovers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	old := mcpOAuthSession{Config: oauth2.Config{ClientID: "old"}, Token: &oauth2.Token{AccessToken: "old"}}
	fresh := mcpOAuthSession{Config: oauth2.Config{ClientID: "new"}, Token: &oauth2.Token{AccessToken: "new"}}
	if err := saveMCPOAuth(path, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".refreshing", []byte("interrupted"), 0600); err != nil {
		t.Fatal(err)
	}
	lock := flock.New(path + ".lock")
	if err := lock.Lock(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- saveMCPOAuthLogin(path, fresh) }()
	select {
	case err := <-done:
		lock.Unlock()
		t.Fatalf("login bypassed lock: %v", err)
	case <-time.After(75 * time.Millisecond):
	}
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".refreshing"); !os.IsNotExist(err) {
		t.Fatalf("marker not removed: %v", err)
	}
	source := mcpOAuthSource{path: path}
	token, err := source.Token()
	if err != nil || token.AccessToken != "new" {
		t.Fatalf("recovery: %v %v", token, err)
	}
}
