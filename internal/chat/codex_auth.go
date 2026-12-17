package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iamcheyan/hoshi/internal/fsutil"
)

const codexClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
const codexIssuer = "https://auth.openai.com"

var codexAuthMu sync.Mutex
var codexAuthGeneration uint64

type CodexToken struct {
	IDToken      string    `json:"id_token,omitempty"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	AccountID    string    `json:"account_id,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
}
type codexTokenResponse struct {
	IDToken      string       `json:"id_token"`
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
	ExpiresIn    codexSeconds `json:"expires_in"`
}
type CodexDeviceCode struct {
	DeviceAuthID  string       `json:"device_auth_id"`
	UserCode      string       `json:"user_code"`
	AlternateCode string       `json:"usercode"`
	Interval      codexSeconds `json:"interval"`
	ExpiresIn     codexSeconds `json:"expires_in"`
}
type codexPoll struct {
	AuthorizationCode string `json:"authorization_code"`
	CodeVerifier      string `json:"code_verifier"`
}
type codexSeconds int

func (s *codexSeconds) UnmarshalJSON(data []byte) error {
	n, err := strconv.Atoi(strings.Trim(string(data), `"`))
	*s = codexSeconds(n)
	return err
}
func codexTokenPath(state string) string { return filepath.Join(state, "auth", "codex.json") }
func ReadCodexToken(state string) (CodexToken, error) {
	var t CodexToken
	b, e := os.ReadFile(codexTokenPath(state))
	if errors.Is(e, os.ErrNotExist) {
		return t, nil
	}
	if e != nil {
		return t, e
	}
	e = json.Unmarshal(b, &t)
	return t, e
}
func writeCodexToken(state string, t CodexToken) error {
	return writeOAuthToken(codexTokenPath(state), t)
}
func writeOAuthToken(path string, t CodexToken) error {
	d := filepath.Dir(path)
	if e := fsutil.MkdirPrivate(d); e != nil {
		return e
	}
	if e := os.Chmod(d, 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(t, "", "  ")
	if e != nil {
		return e
	}
	f, e := fsutil.PrivateTemp(d, ".codex-")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	return fsutil.Replace(name, path)
}
func lockCodexState(state string) (func(), error) {
	dir := filepath.Dir(codexTokenPath(state))
	if err := fsutil.MkdirPrivate(dir); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".codex.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = codexLockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() { codexUnlockFile(f); f.Close() }, nil
}
func CodexTokenStatus(state string) (bool, time.Time, error) {
	t, e := ReadCodexToken(state)
	return t.AccessToken != "" || t.RefreshToken != "", t.ExpiresAt, e
}

// CodexAccountLabel returns a display-only claim from the locally stored ID token.
// It is not signature-verified and must never be used for authorization.
func CodexAccountLabel(state string) (bool, string, error) {
	t, err := ReadCodexToken(state)
	if err != nil {
		return false, "", err
	}
	logged := t.AccessToken != "" || t.RefreshToken != ""
	if !logged {
		return false, "", nil
	}
	parts := strings.Split(t.IDToken, ".")
	if len(parts) != 3 || len(parts[1]) > 16384 {
		return true, "", nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return true, "", nil
	}
	var claims struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return true, "", nil
	}
	label := strings.TrimSpace(claims.Email)
	if label == "" {
		label = strings.TrimSpace(claims.Name)
	}
	if len(label) > 256 {
		return true, "", nil
	}
	return true, label, nil
}
func DeleteCodexToken(state string) error {
	codexAuthMu.Lock()
	defer codexAuthMu.Unlock()
	codexAuthGeneration++
	unlock, err := lockCodexState(state)
	if err != nil {
		return err
	}
	defer unlock()
	e := os.Remove(codexTokenPath(state))
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	return e
}
func codexHTTPClient(c *http.Client) *http.Client {
	if c == nil {
		c = http.DefaultClient
	}
	copy := *c
	copy.Timeout = 30 * time.Second
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copy
}
func codexPost(ctx context.Context, c *http.Client, issuer, path string, body any) (*http.Response, error) {
	b, e := json.Marshal(body)
	if e != nil {
		return nil, e
	}
	r, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(issuer, "/")+path, bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "application/json")
	return codexHTTPClient(c).Do(r)
}
func CodexLogin(ctx context.Context, state string, client *http.Client, display func(string, string)) error {
	return codexLoginAt(ctx, state, client, codexIssuer, display)
}
func codexLoginAt(ctx context.Context, state string, client *http.Client, issuer string, display func(string, string)) error {
	codexAuthMu.Lock()
	generation := codexAuthGeneration
	codexAuthMu.Unlock()
	resp, e := codexPost(ctx, client, issuer, "/api/accounts/deviceauth/usercode", map[string]string{"client_id": codexClientID})
	if e != nil {
		return errors.New("Codex device authorization request failed")
	}
	var dc CodexDeviceCode
	e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&dc)
	resp.Body.Close()
	if dc.UserCode == "" {
		dc.UserCode = dc.AlternateCode
	}
	if resp.StatusCode/100 != 2 || e != nil || dc.DeviceAuthID == "" || dc.UserCode == "" {
		return fmt.Errorf("Codex device authorization failed (HTTP %d)", resp.StatusCode)
	}
	interval := int(dc.Interval)
	if interval < 1 {
		interval = 5
	}
	ttl := int(dc.ExpiresIn)
	if ttl < 1 || ttl > 900 {
		ttl = 900
	}
	if interval >= ttl {
		return errors.New("Codex device code expires before first poll")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(ttl)*time.Second)
	defer cancel()
	if display != nil {
		display(strings.TrimRight(issuer, "/")+"/codex/device", dc.UserCode)
	}
	var poll codexPoll
	for {
		timer := time.NewTimer(time.Duration(interval) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.New("Codex device code expired or login cancelled")
		case <-timer.C:
		}
		r, e := codexPost(ctx, client, issuer, "/api/accounts/deviceauth/token", map[string]string{"device_auth_id": dc.DeviceAuthID, "user_code": dc.UserCode})
		if e != nil {
			return errors.New("Codex authorization polling failed")
		}
		if r.StatusCode == 403 || r.StatusCode == 404 || r.StatusCode == 202 || r.StatusCode == 429 {
			if r.StatusCode == 429 {
				interval += 5
			}
			r.Body.Close()
			continue
		}
		if r.StatusCode/100 != 2 {
			r.Body.Close()
			return fmt.Errorf("Codex authorization failed (HTTP %d)", r.StatusCode)
		}
		e = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&poll)
		r.Body.Close()
		if e != nil || poll.AuthorizationCode == "" || poll.CodeVerifier == "" {
			return errors.New("Codex authorization response was invalid")
		}
		break
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {poll.AuthorizationCode}, "redirect_uri": {"https://auth.openai.com/deviceauth/callback"}, "client_id": {codexClientID}, "code_verifier": {poll.CodeVerifier}}
	req, _ := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(issuer, "/")+"/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r, e := codexHTTPClient(client).Do(req)
	if e != nil {
		return errors.New("Codex token exchange failed")
	}
	defer r.Body.Close()
	var tr codexTokenResponse
	if r.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&tr) != nil || tr.AccessToken == "" || tr.RefreshToken == "" {
		return errors.New("Codex token exchange failed")
	}
	t := tr.token()
	codexAuthMu.Lock()
	defer codexAuthMu.Unlock()
	if generation != codexAuthGeneration {
		return errors.New("Codex login cancelled by logout")
	}
	unlock, err := lockCodexState(state)
	if err != nil {
		return err
	}
	defer unlock()
	return writeCodexToken(state, t)
}
func ResolveCodexToken(ctx context.Context, state string, client *http.Client) (CodexToken, error) {
	return resolveCodexToken(ctx, state, client, "")
}
func resolveCodexToken(ctx context.Context, state string, client *http.Client, rejected string) (CodexToken, error) {
	codexAuthMu.Lock()
	defer codexAuthMu.Unlock()
	unlock, err := lockCodexState(state)
	if err != nil {
		return CodexToken{}, err
	}
	defer unlock()
	t, e := ReadCodexToken(state)
	if e != nil {
		return t, e
	}
	if t.AccessToken != "" && t.AccessToken != rejected && (t.ExpiresAt.IsZero() || time.Until(t.ExpiresAt) > 60*time.Second) {
		return t, nil
	}
	if t.RefreshToken == "" {
		return t, errors.New("Codex not logged in; run hoshi auth codex login")
	}
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {codexClientID}, "refresh_token": {t.RefreshToken}}
	req, e := http.NewRequestWithContext(ctx, "POST", codexIssuer+"/oauth/token", strings.NewReader(form.Encode()))
	if e != nil {
		return t, e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r, e := codexHTTPClient(client).Do(req)
	if e != nil {
		return t, errors.New("Codex token refresh failed")
	}
	defer r.Body.Close()
	var tr codexTokenResponse
	if r.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&tr) != nil || tr.AccessToken == "" {
		return t, errors.New("Codex token refresh failed; run hoshi auth codex login")
	}
	next := tr.token()
	if next.RefreshToken == "" {
		next.RefreshToken = t.RefreshToken
	}
	if next.AccountID == "" {
		next.AccountID = t.AccountID
	}
	if e = writeCodexToken(state, next); e != nil {
		return t, e
	}
	return next, nil
}
func (r codexTokenResponse) token() CodexToken {
	t := CodexToken{}
	t.IDToken = r.IDToken
	t.AccessToken, t.RefreshToken = r.AccessToken, r.RefreshToken
	for _, jwt := range []string{r.AccessToken, r.IDToken} {
		p := strings.Split(jwt, ".")
		if len(p) != 3 {
			continue
		}
		b, e := base64.RawURLEncoding.DecodeString(p[1])
		if e != nil {
			continue
		}
		var c struct {
			Exp  int64 `json:"exp"`
			Auth struct {
				Account string `json:"chatgpt_account_id"`
			} `json:"https://api.openai.com/auth"`
		}
		if json.Unmarshal(b, &c) == nil {
			if t.AccountID == "" {
				t.AccountID = c.Auth.Account
			}
			if jwt == r.AccessToken && c.Exp > 0 {
				t.ExpiresAt = time.Unix(c.Exp, 0)
			}
		}
	}
	if r.ExpiresIn > 0 && r.ExpiresIn <= 365*86400 {
		t.ExpiresAt = time.Now().Add(time.Duration(r.ExpiresIn) * time.Second)
	}
	if t.ExpiresAt.IsZero() {
		t.ExpiresAt = time.Now().Add(5 * time.Minute)
	}
	return t
}
