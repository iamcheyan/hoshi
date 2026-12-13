package terminal

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestLeaderPopupNarrowWidth(t *testing.T) {
	for _, width := range []int{18, 24, 40, 80} {
		var out bytes.Buffer
		s := screen{out: &out, fd: -1, popupRight: true, popupTitle: " SPC · Commands ", suggestions: leaderItems([]Completion{{Value: "/model", Label: "/model 模型"}, {Value: "/quit", Label: "/quit 退出"}}, "")}
		if err := s.drawPopup(nil, width, 20); err != nil {
			t.Fatal(err)
		}
		for _, row := range s.popupRows {
			if w := visibleWidth(ansi.Strip(row)); w > s.popupWidth {
				t.Fatalf("width %d popup %d row width %d: %q", width, s.popupWidth, w, row)
			}
		}
	}
}

func TestLeaderShowsLocalizedDescription(t *testing.T) {
	items := []Completion{{Value: "/model ", Label: "/model       モデルを選択"}, {Value: "/history ", Label: "/history     会話を検索"}}
	for _, group := range []string{"", "d"} {
		for _, item := range leaderMenu(items, group, "ja") {
			if strings.Contains(item.Label, "model") || strings.Contains(item.Label, "history") || strings.Contains(item.Label, "History") {
				t.Fatalf("unexpected English label: %q", item.Label)
			}
		}
	}
}
func TestLeaderKeysUniqueAndAllCommandsAccessible(t *testing.T) {
	var all []Completion
	for _, g := range leaderGroups {
		for _, n := range g.commands {
			all = append(all, Completion{Value: "/" + n, Label: "/" + n + " description"})
		}
	}
	for _, s := range leaderShortcuts {
		all = append(all, Completion{Value: "/" + s.name, Label: "/" + s.name + " description"})
	}
	seen := map[string]bool{}
	for _, c := range leaderMenu(all, "", "en") {
		if strings.HasPrefix(c.Value, "/") {
			seen[c.Value] = true
		}
	}
	for _, g := range leaderGroups {
		keys := map[byte]bool{}
		for _, c := range leaderItems(all, g.key) {
			if len(c.Label) < 3 || keys[c.Label[0]] {
				t.Fatalf("duplicate key in %s: %s", g.key, c.Label)
			}
			keys[c.Label[0]] = true
			seen[c.Value] = true
			if leaderKey(leaderItems(all, g.key), c.Label[:1]) < 0 {
				t.Fatal(c)
			}
		}
	}
	for _, c := range all {
		if !seen[c.Value] {
			t.Error(fmt.Sprintf("missing %s", c.Value))
		}
	}
}
