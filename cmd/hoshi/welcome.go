package main

import (
	"github.com/iamcheyan/hoshi/internal/store"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func (a *app) startupWelcome(model string, overrideModel bool) (bool, error) {
	title := a.tr("搜索会话", "Search sessions", "会話を検索")
	for {
		sessions, err := a.resumeSessionsMode("", false, true)
		if err != nil {
			return false, err
		}
		page := terminal.WelcomePage{
			Actions: []string{
				a.tr("新建会话[n]", "New session[n]", "新しい会話[n]"),
				title + "[s]",
				a.tr("检查更新[u]", "Check updates[u]", "更新を確認[u]"),
				a.tr("命令菜单[Space]", "Commands[Space]", "コマンド[Space]"),
			},
			Recent:    a.tr("最近会话", "Recent sessions", "最近の会話"),
			Empty:     a.tr("暂无会话", "No recent sessions", "最近の会話はありません"),
			Workspace: a.cwd(),
		}
		for _, session := range sessions {
			page.Sessions = append(page.Sessions, clean(session.Name))
		}
		action, index, err := a.editor.Welcome(page)
		if err != nil {
			return false, err
		}
		var selected store.Session
		switch action {
		case 'q':
			return false, nil
		case 'n':
			return true, nil
		case 'u':
			a.runUpdate()
			continue
		case 'c':
			if a.editor.ReaderCommand == "/quit" || a.editor.ReaderCommand == "/exit" {
				a.editor.ReaderCommand = ""
				return false, nil
			}
			return true, nil
		case 's':
			var ok bool
			selected, ok = a.pickSession(title, sessions)
			if !ok {
				continue
			}
		case 'r':
			selected = sessions[index]
			if selected.ListPath != "" {
				selected, err = store.OpenPiPath(selected.ListPath)
				if err != nil {
					return false, err
				}
			} else if selected.Pi != nil && !selected.ExternalPi {
				selected, err = store.OpenPiPath(selected.Pi.Path())
				if err != nil {
					return false, err
				}
			}
		default:
			continue
		}
		if overrideModel || selected.Model == "" {
			selected.Model = model
		}
		a.restoreSession(selected)
		return true, nil
	}
}
