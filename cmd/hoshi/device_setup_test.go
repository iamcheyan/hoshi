package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestCLIDeviceLoginNonInteractive(t *testing.T) {
	var out bytes.Buffer
	login := func(_ context.Context, state string, _ *http.Client, display func(string, string)) error {
		if state != "state" {
			t.Errorf("state = %q", state)
		}
		display("https://example.test", "code")
		return nil
	}
	if err := cliDeviceLogin(context.Background(), nil, &out, "state", "Codex", login); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "Open https://example.test and enter code: code") || strings.Contains(got, "\x1b") {
		t.Fatalf("unexpected non-interactive output %q", got)
	}
}

func TestRunDeviceLoginPopup(t *testing.T) {
	for _, provider := range []string{"Codex", "xAI"} {
		t.Run(provider, func(t *testing.T) {
			released := make(chan struct{})
			login := func(ctx context.Context, state string, _ *http.Client, display func(string, string)) error {
				if state != "state" {
					t.Errorf("state = %q", state)
				}
				display("https://example.test", "code")
				<-released
				return nil
			}
			err, cancelled := runDeviceLogin(context.Background(), "state", login, func(ctx context.Context, url, code string, done <-chan error) (error, bool) {
				if url != "https://example.test" || code != "code" {
					t.Errorf("unexpected prompt: %q %q", url, code)
				}
				close(released)
				return <-done, false
			})
			if err != nil || cancelled {
				t.Fatalf("login: %v, cancelled=%v", err, cancelled)
			}
		})
	}
}

func TestRunDeviceLoginCancellationAndErrors(t *testing.T) {
	login := func(ctx context.Context, _ string, _ *http.Client, display func(string, string)) error {
		display("url", "code")
		<-ctx.Done()
		return ctx.Err()
	}
	for _, tc := range []struct {
		name      string
		popupErr  error
		cancelled bool
	}{
		{"cancel", context.Canceled, true}, {"popup error", errors.New("terminal failed"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err, cancelled := runDeviceLogin(context.Background(), "", login, func(context.Context, string, string, <-chan error) (error, bool) { return tc.popupErr, true })
			if !errors.Is(err, tc.popupErr) || cancelled != tc.cancelled {
				t.Fatalf("got %v, cancelled=%v", err, cancelled)
			}
		})
	}
	want := errors.New("login failed")
	err, cancelled := runDeviceLogin(context.Background(), "", func(context.Context, string, *http.Client, func(string, string)) error { return want }, func(context.Context, string, string, <-chan error) (error, bool) {
		t.Error("unexpected popup")
		return nil, false
	})
	if !errors.Is(err, want) || cancelled {
		t.Fatalf("got %v, cancelled=%v", err, cancelled)
	}
}
