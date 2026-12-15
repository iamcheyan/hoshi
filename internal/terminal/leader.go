package terminal

import (
	"fmt"
	"strings"
)

// The menu refers to command names, not handlers: availability and descriptions
// come from the existing command registry via Suggest.
type leaderGroup struct {
	key, label, icon string
	commands         []string
}

var leaderGroups = []leaderGroup{
	{"p", "Tabs", "󰓩", []string{"tabfork", "tabnew", "tabs", "tabclose", "tabdiff"}},
	{"d", "History", "󰍜", []string{"history", "name", "rename", "delete", "export"}},
	{"b", "Branches", "󰘬", []string{"tree", "fork", "clone", "compact"}},
	{"f", "Tools", "󰒓", []string{"index", "plugins", "web", "xerj"}},
	{"v", "Display", "󰸉", []string{"clean", "theme", "clear", "style", "eco"}},
	{"c", "Conversation", "󰭹", []string{"image", "editor", "show", "changes", "tokens"}},
	{"u", "Help", "󰋖", []string{"help", "config", "update"}},
	{"q", "Quit", "󰈆", []string{"quit"}},
}

// Keys are scoped to a group. Assigning the first unused letter makes every
type leaderShortcut struct{ key, name, icon string }

var leaderShortcuts = []leaderShortcut{
	{" ", "model", "󰚩"}, {"h", "harness", "󰒓"}, {"l", "lang", "󰗊"},
	{"n", "new", "󰐕"}, {"r", "resume", "󰁯"}, {"s", "settings", "󰒓"},
	{"t", "thinking", "󰧑"}, {"k", "queue", "󰃭"}, {"i", "session", "󰋼"}, {"a", "login", "󰌆"}, {"w", "web", "󰖟"},
}

func leaderText(lang, en, zh, ja string) string {
	switch lang {
	case "zh":
		return zh
	case "ja":
		return ja
	default:
		return en
	}
}

// command labels contain the slash command followed by its localized description.
func leaderDescription(label string) string {
	label = strings.TrimSpace(label)
	if strings.HasPrefix(label, "/") {
		if i := strings.IndexAny(label, " \t"); i >= 0 {
			return strings.TrimSpace(label[i:])
		}
		return strings.TrimPrefix(label, "/")
	}
	return label
}
func leaderMenu(all []Completion, group, lang string) []Completion {
	if group != "" {
		return leaderItems(all, group)
	}
	byName := map[string]Completion{}
	for _, c := range all {
		fields := strings.Fields(c.Value)
		if len(fields) > 0 {
			byName[strings.TrimPrefix(fields[0], "/")] = c
		}
	}
	var out []Completion
	for _, s := range leaderShortcuts {
		if c, ok := byName[s.name]; ok {
			label := leaderDescription(c.Label)
			key := s.key
			if key == " " {
				key = "SPC"
			}
			out = append(out, Completion{Value: c.Value, Label: fmt.Sprintf("%s  %s  %s", key, s.icon, label)})
		}
	}
	groups := []struct{ key, icon, en, zh, ja string }{
		{"p", "󰓩", "Tabs", "标签页", "タブ"},
		{"d", "󰍜", "History & sessions", "历史与会话", "履歴と会話"},
		{"b", "󰘬", "Branches & context", "分支与上下文", "分岐とコンテキスト"},
		{"f", "󰒓", "Tools & services", "工具与服务", "ツールとサービス"},
		{"v", "󰸉", "Appearance & style", "外观与风格", "外観とスタイル"},
		{"c", "󰭹", "Conversation", "对话内容", "会話内容"},
		{"u", "󰋖", "Help & updates", "帮助与更新", "ヘルプと更新"},
		{"q", "󰈆", "Quit", "退出", "終了"},
	}
	for _, g := range groups {
		if len(leaderItems(all, g.key)) > 0 {
			out = append(out, Completion{Value: g.key, Label: fmt.Sprintf("%s  %s  + %s", g.key, g.icon, leaderText(lang, g.en, g.zh, g.ja))})
		}
	}
	return out
}

// displayed key actionable even when optional plugins alter the registry.
func leaderItems(all []Completion, group string) []Completion {
	if group == "" {
		out := make([]Completion, 0, len(leaderGroups))
		for _, g := range leaderGroups {
			if len(leaderItems(all, g.key)) > 0 {
				out = append(out, Completion{Value: g.key, Label: fmt.Sprintf("%s  %s  + %s", g.key, g.icon, g.label)})
			}
		}
		return out
	}
	var selected *leaderGroup
	for i := range leaderGroups {
		g := &leaderGroups[i]
		if g.key == group {
			selected = g
		}
	}
	if selected == nil {
		return nil
	}
	byName := map[string]Completion{}
	for _, c := range all {
		fields := strings.Fields(c.Value)
		if len(fields) == 0 {
			continue
		}
		name := strings.TrimPrefix(fields[0], "/")
		byName[name] = c
	}
	names := selected.commands
	used := map[rune]bool{}
	var out []Completion
	for _, name := range names {
		var key rune
		if group == "p" {
			key = map[string]rune{"tabfork": 'f', "tabnew": 'n', "tabs": 'l', "tabclose": 'c', "tabdiff": 'd'}[name]
		} else if name == "clean" {
			key = 'f' // Preserve the existing Space v f shortcut.
		} else if name == "quit" {
			key = 'q'
		} else {
			for _, r := range name {
				if r >= 'a' && r <= 'z' && !used[r] {
					key = r
					break
				}
			}
		}
		if key == 0 {
			for r := 'a'; r <= 'z'; r++ {
				if !used[r] {
					key = r
					break
				}
			}
		}
		if key == 0 {
			continue
		}
		used[key] = true
		c, ok := byName[name]
		if !ok {
			continue
		}
		label := leaderDescription(c.Label)
		out = append(out, Completion{Value: c.Value, Label: fmt.Sprintf("%c  %s", key, label)})
	}
	return out
}

func leaderKey(items []Completion, text string) int {
	if text == " " {
		text = "SPC"
	}
	for i, c := range items {
		if strings.HasPrefix(c.Label, text+"  ") {
			return i
		}
	}
	return -1
}
