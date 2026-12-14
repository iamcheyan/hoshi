package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/plugins"
)

type pluginTestTransport func(*http.Request) (*http.Response, error)

func (f pluginTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestPluginMenuTracksBackgroundInstall(t *testing.T) {
	const id = "xerj"
	asset := "hoshi-plugin-xerj-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	payload := []byte("{}")
	manifest := plugins.Manifest{SchemaVersion: 1, ID: id, Name: "XERJ", Version: "1.2.3", Kind: "executable", HostAPI: 1, Entry: "settings.json", Platforms: []string{runtime.GOOS + "/" + runtime.GOARCH},
		Files: []plugins.File{{Path: "settings.json", Size: int64(len(payload)), SHA256: fmt.Sprintf("%x", sha256.Sum256(payload))}}}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	for name, data := range map[string][]byte{plugins.ManifestName: raw, "settings.json": payload} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	assetURL := "https://github.com/iamcheyan/hoshi/releases/download/v1.2.3/" + asset
	release := fmt.Sprintf(`{"tag_name":"v1.2.3","assets":[{"name":%q,"digest":"sha256:%x","browser_download_url":%q,"size":%d}]}`,
		asset, sha256.Sum256(archive.Bytes()), assetURL, archive.Len())
	waiting, releaseDownload := make(chan struct{}), make(chan struct{})
	manager := plugins.NewManager(t.TempDir())
	manager.Client = &http.Client{Transport: pluginTestTransport(func(req *http.Request) (*http.Response, error) {
		var data []byte
		switch {
		case strings.HasSuffix(req.URL.Path, "/releases/latest"):
			data = []byte(release)
		case req.URL.String() == assetURL:
			close(waiting)
			select {
			case <-releaseDownload:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			data = archive.Bytes()
		default:
			return nil, fmt.Errorf("unexpected URL: %s", req.URL)
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
	})}
	var output bytes.Buffer
	a := app{out: &output, lang: "en", interactive: true}
	items, err := manager.List()
	if err != nil {
		t.Fatal(err)
	}
	choices, refresh := a.pluginChoices(manager, items)
	index := 0
	for i, item := range items {
		if item.ID == id {
			index = i
			break
		}
	}
	if a.downloads != nil || choices[index].Right != "Not installed" {
		t.Fatal("viewing the list must not start a download")
	}
	a.startPluginInstall(manager, items[index])
	defer a.downloads.Close()
	select {
	case <-waiting:
	case <-time.After(time.Second):
		t.Fatal("background install did not start")
	}
	if !refresh() || choices[index].Right == "Not installed" {
		t.Fatalf("menu did not show running job: %+v", choices[index])
	}
	job, _ := a.pluginJob(id)
	close(releaseDownload)
	select {
	case <-job.done:
	case <-time.After(time.Second):
		t.Fatal("background install did not finish")
	}
	a.pollBackground()
	if !refresh() || choices[index].Right != "Installed and enabled" {
		t.Fatalf("menu did not show installed plugin: %+v", choices[index])
	}
	if len(a.notifications) != 1 || !strings.Contains(a.notifications[0].Text, "Installed and enabled") {
		t.Fatalf("expected one completion notice, got %+v", a.notifications)
	}
	if _, err := manager.PackagePath(id); err != nil {
		t.Fatal(err)
	}
}
