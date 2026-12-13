package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

func TestOllamaTagsShowLocalSizesAndDeduplicate(t *testing.T) {
	html := []byte(`<a href="/library/qwen3:0.6b"><span>abcd</span> • 523MB • 40K context</a>
		<a href="/library/qwen3:0.6b">qwen3:0.6b</a>
		<a href="/library/qwen3:cloud">Remote only</a>
		<a href="/library/other:latest">x • 2GB • y</a>`)
	tags := parseOllamaTags(html, "qwen3")
	if len(tags) != 1 || tags[0] != (ollamaTag{ID: "qwen3:0.6b", Size: "523MB"}) {
		t.Fatalf("tags=%+v", tags)
	}
}

func TestLiveOllamaTags(t *testing.T) {
	if os.Getenv("HOSHI_LIVE_OLLAMA_SEARCH") == "" {
		t.Skip("set HOSHI_LIVE_OLLAMA_SEARCH=1 to query ollama.com")
	}
	tags, err := ollamaLibraryTags(context.Background(), "qwen3")
	if err != nil || len(tags) == 0 {
		t.Fatalf("tags=%+v err=%v", tags, err)
	}
	t.Logf("Found %d tags with sizes; first: %+v", len(tags), tags[0])
}

type ollamaTestPuller func(context.Context, string, func(chat.ModelPullProgress)) error

func (f ollamaTestPuller) PullModel(ctx context.Context, model string, progress func(chat.ModelPullProgress)) error {
	return f(ctx, model, progress)
}

func TestOllamaBackgroundPullDoesNotOverrideChangedSession(t *testing.T) {
	for _, mode := range []string{"download only", "switch", "changed session"} {
		t.Run(mode, func(t *testing.T) {
			history := store.Store{Root: t.TempDir(), Enabled: true}
			a := app{history: history, interactive: true, lang: "en", session: history.New("Original", "original")}
			wait := make(chan struct{})
			puller := ollamaTestPuller(func(ctx context.Context, model string, emit func(chat.ModelPullProgress)) error {
				if model != "qwen3:0.6b" {
					t.Errorf("wrong download model: %s", model)
				}
				emit(chat.ModelPullProgress{Status: "pulling", Total: 100, Completed: 40})
				select {
				case <-wait:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			id, ok := a.startOllamaDownload(puller, "", "qwen3:0.6b", "qwen3:0.6b", mode != "download only")
			if !ok {
				t.Fatal("download not started")
			}
			defer a.downloads.Close()
			if _, ok := a.startOllamaDownload(puller, "", "qwen3:0.6b", "qwen3:0.6b", true); ok {
				t.Fatal("duplicate download started")
			}
			a.notifications = nil
			if mode == "changed session" {
				a.session = history.New("Other", "other")
			}
			before := a.session.Model
			job, _ := a.downloads.Status(id)
			close(wait)
			select {
			case <-job.done:
			case <-time.After(time.Second):
				t.Fatal("pull did not finish")
			}
			a.pollBackground()
			want, hint := before, "Model ready"
			if mode == "switch" {
				want, hint = "qwen3:0.6b", "Current model"
			}
			if a.session.Model != want || len(a.notifications) != 1 || !strings.Contains(a.notifications[0].Text, hint) {
				t.Fatalf("model=%s notifications=%+v", a.session.Model, a.notifications)
			}
		})
	}
}
