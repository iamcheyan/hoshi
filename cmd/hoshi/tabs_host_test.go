package main

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/tabs"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

func TestTabOneShotAndStatus(t *testing.T) {
	root := t.TempDir()
	st, err := tabstate.Open(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tab := tabstate.Tab{Worktree: root, Settings: tabstate.Settings{Harness: store.HarnessReadOnly}}
	if err = st.Add(&tab); err != nil {
		t.Fatal(err)
	}
	c := &tabController{state: st, tasks: map[string]string{tab.ID: "one"}}
	if c.takeTask(tab.ID) != "one" || c.takeTask(tab.ID) != "" {
		t.Fatal("task replayed or lost")
	}
	c.event(tabEvent{Action: "status", ID: tab.ID, Status: "idle", Settings: tabstate.Settings{Model: "other"}})
	got, _ := c.lookup(tab.ID)
	if got.Settings.Model != "other" || got.Settings.Harness != store.HarnessReadOnly {
		t.Fatal(got.Settings)
	}
	c.event(tabEvent{Action: "status", ID: tab.ID, Settings: tabstate.Settings{Harness: store.HarnessChat}})
	got, _ = c.lookup(tab.ID)
	if got.Settings.Model != "other" || got.Settings.Harness != store.HarnessChat {
		t.Fatal(got.Settings)
	}
}

// Run the normal configuration resolver inside a real tab child process.
func TestTabHarnessChildProcess(t *testing.T) {
	result := os.Getenv("HOSHI_TEST_TAB_HARNESS_RESULT")
	if result == "" {
		t.Skip("tab child helper")
	}
	i := slices.Index(os.Args, "--")
	if i < 0 {
		t.Fatal("missing child CLI arguments")
	}
	flags := flag.NewFlagSet("tab-child", flag.ContinueOnError)
	var opt store.Options
	flags.StringVar(&opt.Harness, "harness", "", "")
	flags.String("session", "", "")
	flags.String("theme", "", "")
	flags.String("model", "", "")
	if err := flags.Parse(os.Args[i+1:]); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load(opt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(result, []byte(cfg.Harness), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTabForkPinsParentHarnessDespiteOtherTabPreferences(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	result := filepath.Join(t.TempDir(), "child-harness")
	t.Setenv("HOSHI_TEST_TAB_HARNESS_RESULT", result)
	root := t.TempDir()
	t.Chdir(root)
	for _, args := range [][]string{
		{"init"}, {"-c", "user.name=Tab Test", "-c", "user.email=tab@example.com", "commit", "--allow-empty", "-m", "initial"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	cfg, err := store.Load(store.Options{Harness: store.HarnessReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	base := &app{cfg: cfg, session: store.Session{Model: "test-model"}}
	st, err := tabstate.Open(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := tabstate.Tab{Name: "A", Worktree: root, Settings: tabstate.Settings{Model: base.session.Model}}
	if err := st.Add(&parent); err != nil {
		t.Fatal(err)
	}
	other := tabstate.Tab{Name: "B", Worktree: root, Settings: parent.Settings}
	if err := st.Add(&other); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	c := &tabController{
		state: st, root: root, ctx: ctx, sourceApp: base, exe: os.Args[0],
		args:     []string{"-test.run=^TestTabHarnessChildProcess$", "--", "--harness=full"},
		sessions: map[string]*tabs.Session{}, initializing: map[string]context.CancelFunc{}, messages: map[string]string{},
	}
	t.Cleanup(func() {
		cancel()
		c.workers.Wait()
		for _, child := range c.sessions {
			_ = child.Close()
		}
	})
	// A reports its effective readonly mode. B then changes shared preferences
	// to full before A forks; the host's original CLI also contains full.
	c.event(tabEvent{Action: "status", ID: parent.ID, Settings: tabstate.Settings{Model: base.session.Model, Harness: store.HarnessReadOnly}})
	c.event(tabEvent{Action: "status", ID: other.ID, Settings: tabstate.Settings{Model: base.session.Model, Harness: store.HarnessFull}})
	prefs := store.Store{Root: cfg.StateDir, Enabled: true}
	if err := prefs.UpdateRuntimePreferences(func(p *store.RuntimePreferences) error {
		p.Harness = store.HarnessFull
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	global, err := store.Load(store.Options{})
	if err != nil || global.Harness != store.HarnessFull {
		t.Fatalf("global preference was not full: %q, %v", global.Harness, err)
	}
	c.event(tabEvent{Action: "fork", ID: parent.ID})
	c.workers.Wait()
	childTab, err := c.lookup(c.active)
	if err != nil {
		t.Fatal(err)
	}
	if childTab.ParentTab != parent.ID || childTab.Settings.Harness != store.HarnessReadOnly {
		t.Fatalf("fork did not inherit A's harness: %+v", childTab)
	}
	child := c.sessions[childTab.ID]
	if child == nil {
		t.Fatalf("fork child did not launch: %s", childTab.LastError)
	}
	select {
	case err := <-child.Done:
		if err != nil {
			t.Fatalf("child failed: %v: %s", err, child.Render())
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	got, err := os.ReadFile(result)
	if err != nil || string(got) != store.HarnessReadOnly {
		t.Fatalf("child harness = %q, err = %v; want readonly", got, err)
	}
}
