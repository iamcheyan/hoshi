package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/tabs"
	"github.com/iamcheyan/hoshi/internal/tabstate"
)

// A draft tab must not mutate Git merely because it was opened. Exercise both
// host entry points against a disposable repository, not the developer's tree.
func TestDraftTabCreationDoesNotCreateGitResources(t *testing.T) {
	for _, entry := range []string{"event", "action"} {
		t.Run(entry, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			root := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			git("init", "-q")
			git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "initial")
			refs := git("for-each-ref", "--format=%(refname)")
			worktrees := git("worktree", "list", "--porcelain")
			cfg, err := store.Load(store.Options{Harness: store.HarnessReadOnly})
			if err != nil {
				t.Fatal(err)
			}
			state, err := tabstate.Open(root, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			parent := tabstate.Tab{Name: "Main", Worktree: root, Settings: tabstate.Settings{Model: "test-model", Harness: store.HarnessReadOnly}}
			if err := state.Add(&parent); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			c := &tabController{state: state, root: root, ctx: ctx, sourceApp: &app{cfg: cfg, session: store.Session{Model: "test-model"}}, exe: os.Args[0], args: []string{"-test.run=^TestTabHarnessChildProcess$", "--"}, sessions: map[string]*tabs.Session{}, initializing: map[string]context.CancelFunc{}, messages: map[string]string{}}
			t.Cleanup(func() {
				cancel()
				c.workers.Wait()
				for _, child := range c.sessions {
					_ = child.Close()
				}
			})
			if entry == "event" {
				c.event(tabEvent{Action: "new", ID: parent.ID})
			} else {
				c.Action("new", parent.ID)
			}
			c.workers.Wait()
			list, err := state.List(false)
			if err != nil || len(list) != 2 {
				t.Fatalf("expected parent and draft, got %d tabs: %v", len(list), err)
			}
			if got := git("for-each-ref", "--format=%(refname)"); got != refs {
				t.Errorf("opening a draft changed Git refs: before %q, after %q", refs, got)
			}
			if got := git("worktree", "list", "--porcelain"); got != worktrees {
				t.Errorf("opening a draft changed worktrees: before %q, after %q", worktrees, got)
			}
			for _, tab := range list {
				if tab.ID != parent.ID && (tab.Branch != "" || tab.Snapshot != "" || tab.Fork) {
					t.Errorf("draft has premature fork metadata: %+v", tab)
				}
			}
		})
	}
}
