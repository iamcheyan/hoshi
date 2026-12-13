package terminal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestWelcomeFrameFitsAndOnlyVisibleSessionsSelectable(t *testing.T) {
	page := WelcomePage{
		Actions: []string{"新しい会話[n]", "会話を検索[s]", "更新を確認[u]", "コマンド[Space]"},
		Recent:  "最近の会話",
	}
	for i := range 10 {
		page.Sessions = append(page.Sessions, fmt.Sprintf("会話%d %s", i, strings.Repeat("会話", 25)))
	}
	for _, size := range [][2]int{{128, 34}, {80, 24}, {20, 12}, {8, 5}, {40, 16}} {
		w, h := size[0], size[1]
		rows, visible, _, _ := welcomeRows(page, w, h, false, -1)
		if len(rows) > h {
			t.Fatalf("%dx%d: too many rows: %d", w, h, len(rows))
		}
		var keys []byte
		for _, row := range rows {
			row = ansi.Strip(row)
			if ansi.StringWidth(row) > w-1 {
				t.Fatalf("%dx%d: wide row %q", w, h, row)
			}
			if strings.HasPrefix(strings.TrimSpace(row), "󰍜 ") {
				keys = append(keys, row[len(row)-1])
			}
		}
		if string(keys) != welcomeSessionKeys[:visible] {
			t.Fatalf("%dx%d: visible keys %q do not match selectable sessions", w, h, keys)
		}
	}
}
