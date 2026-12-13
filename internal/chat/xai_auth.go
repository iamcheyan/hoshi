package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const XAIProvider = "xai-oauth"
const XAIEndpoint = "https://api.x.ai/v1/responses"
const DefaultXAIModel = "grok-4.5"
const xaiClientID = "b1a00492-073a-47ea-816f-4c329264a828"
const xaiIssuer = "https://auth.x.ai"

var xaiMu sync.Mutex
var xaiGeneration uint64

func xaiTokenPath(state string) string { return filepath.Join(state, "auth", "xai.json") }
func readXAIToken(state string) (CodexToken, error) {
	var t CodexToken
	b, e := os.ReadFile(xaiTokenPath(state))
	if errors.Is(e, os.ErrNotExist) {
		return t, nil
	}
	if e != nil {
		return t, e
	}
	e = json.Unmarshal(b, &t)
	return t, e
}
func XAITokenStatus(state string) (bool, time.Time, error) {
	t, e := readXAIToken(state)
	return t.AccessToken != "" || t.RefreshToken != "", t.ExpiresAt, e
}
func DeleteXAIToken(state string) error {
	xaiMu.Lock()
	defer xaiMu.Unlock()
	xaiGeneration++
	unlock, e := lockCodexState(state)
	if e != nil {
		return e
	}
	defer unlock()
	e = os.Remove(xaiTokenPath(state))
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	return e
}

type xaiDeviceResponse struct {
	DeviceCode      string       `json:"device_code"`
	UserCode        string       `json:"user_code"`
	VerificationURI string       `json:"verification_uri"`
	ExpiresIn       codexSeconds `json:"expires_in"`
	Interval        codexSeconds `json:"interval"`
}
type xaiResponse struct {
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
	ExpiresIn    codexSeconds `json:"expires_in"`
	Error        string       `json:"error"`
}

func xaiPost(ctx context.Context, c *http.Client, endpoint string, values url.Values, out any) (int, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if e != nil {
		return 0, e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, e := codexHTTPClient(c).Do(req)
	if e != nil {
		return 0, errors.New("xAI OAuth request failed or timed out")
	}
	defer resp.Body.Close()
	e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
	if e != nil {
		return resp.StatusCode, errors.New("invalid xAI OAuth response")
	}
	return resp.StatusCode, nil
}
func XAILogin(ctx context.Context, state string, client *http.Client, display func(string, string)) error {
	return xaiLogin(ctx, state, client, display)
}
func xaiLogin(ctx context.Context, state string, client *http.Client, display func(string, string)) error {
	xaiMu.Lock()
	gen := xaiGeneration
	xaiMu.Unlock()
	var d xaiDeviceResponse
	status, e := xaiPost(ctx, client, xaiIssuer+"/oauth2/device/code", url.Values{"client_id": {xaiClientID}, "scope": {"openid profile offline_access grok-cli:access api:access"}}, &d)
	if e != nil || status/100 != 2 || d.DeviceCode == "" || d.UserCode == "" {
		return errors.New("xAI device authorization request failed")
	}
	u, e := url.Parse(d.VerificationURI)
	if e != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Hostname() != "auth.x.ai" && u.Hostname() != "accounts.x.ai") || (u.Port() != "" && u.Port() != "443") {
		return errors.New("untrusted xAI verification URL")
	}
	ttl := int(d.ExpiresIn)
	if ttl <= 0 || ttl > 900 {
		return errors.New("invalid xAI device expiry")
	}
	interval := int(d.Interval)
	if interval <= 0 {
		interval = 5
	}
	if interval >= ttl {
		return errors.New("xAI device code expires before first poll")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(ttl)*time.Second)
	defer cancel()
	if display != nil {
		display(u.String(), d.UserCode)
	}
	for {
		timer := time.NewTimer(time.Duration(interval) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.New("xAI login cancelled or expired")
		case <-timer.C:
		}
		var r xaiResponse
		status, e = xaiPost(ctx, client, xaiIssuer+"/oauth2/token", url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {xaiClientID}, "device_code": {d.DeviceCode}}, &r)
		if e != nil {
			return e
		}
		if status/100 != 2 {
			switch r.Error {
			case "authorization_pending":
				continue
			case "slow_down":
				interval += 5
				continue
			case "access_denied", "authorization_denied":
				return errors.New("xAI authorization denied")
			case "expired_token":
				return errors.New("xAI device code expired")
			default:
				return fmt.Errorf("xAI authorization failed (HTTP %d)", status)
			}
		}
		t, e := xaiResponseToken(r, "")
		if e != nil {
			return e
		}
		xaiMu.Lock()
		defer xaiMu.Unlock()
		if gen != xaiGeneration {
			return errors.New("xAI login cancelled by logout")
		}
		unlock, e := lockCodexState(state)
		if e != nil {
			return e
		}
		defer unlock()
		return writeOAuthToken(xaiTokenPath(state), t)
	}
}
func xaiResponseToken(r xaiResponse, previous string) (CodexToken, error) {
	if r.RefreshToken == "" {
		r.RefreshToken = previous
	}
	if r.AccessToken == "" || r.RefreshToken == "" || r.ExpiresIn <= 0 || r.ExpiresIn > 365*86400 {
		return CodexToken{}, errors.New("invalid xAI token response")
	}
	t := CodexToken{ExpiresAt: time.Now().Add(time.Duration(r.ExpiresIn) * time.Second)}
	t.AccessToken, t.RefreshToken = r.AccessToken, r.RefreshToken
	return t, nil
}
func resolveXAIToken(ctx context.Context, state string, client *http.Client, rejected string) (CodexToken, error) {
	xaiMu.Lock()
	defer xaiMu.Unlock()
	unlock, e := lockCodexState(state)
	if e != nil {
		return CodexToken{}, e
	}
	defer unlock()
	t, e := readXAIToken(state)
	if e != nil {
		return t, e
	}
	if t.AccessToken != "" && t.AccessToken != rejected && !t.ExpiresAt.IsZero() && time.Until(t.ExpiresAt) > time.Minute {
		return t, nil
	}
	if t.RefreshToken == "" {
		return t, errors.New("xAI not logged in; run hoshi auth xai login")
	}
	var r xaiResponse
	status, e := xaiPost(ctx, client, xaiIssuer+"/oauth2/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {xaiClientID}, "refresh_token": {t.RefreshToken}}, &r)
	if e != nil || status/100 != 2 {
		return CodexToken{}, errors.New("xAI token refresh failed; run hoshi auth xai login")
	}
	next, e := xaiResponseToken(r, t.RefreshToken)
	if e != nil {
		return CodexToken{}, e
	}
	if e = writeOAuthToken(xaiTokenPath(state), next); e != nil {
		return CodexToken{}, e
	}
	return next, nil
}
