package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/iamcheyan/hoshi/internal/plugins"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func (a *app) refreshPluginState(id string, enabled bool) error {
	if id == "xerj" {
		return a.saveXerjEnabled(enabled)
	}
	return nil
}

func (a *app) pluginJob(id string) (backgroundJob, bool) {
	if a.downloads == nil {
		return backgroundJob{}, false
	}
	return a.downloads.Status("plugin-" + id)
}

func (a *app) pluginMenuStatus(item plugins.Installed) string {
	if job, ok := a.pluginJob(item.ID); ok && !job.Finished {
		status := job.Progress.Label
		if total := job.Progress.Total; total > 0 {
			return fmt.Sprintf("%s %d%%", status, min(100, job.Progress.Done*100/total))
		}
		return status
	}
	if item.Enabled {
		return a.tr("已安装并启用", "Installed and enabled", "インストール済み・有効")
	}
	if item.Version != "" {
		return a.tr("已安装，已停用", "Installed, disabled", "インストール済み・無効")
	}
	return a.tr("未安装", "Not installed", "未導入")
}

func (a *app) startPluginInstall(manager *plugins.Manager, item plugins.Installed) {
	name := pluginDisplayName(item)
	downloading := a.tr("正在下载", "Downloading", "ダウンロード中")
	installing := a.tr("正在安装", "Installing", "インストール中")
	fetching := a.tr("正在获取版本", "Checking release", "リリース確認中")
	a.startBackground("plugin-"+item.ID, downloading+" · "+name, func(ctx context.Context, report func(string, int64, int64)) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		report(fetching, 0, 0)
		m := *manager
		m.Progress = func(phase string, done, total int64) {
			switch {
			case strings.HasPrefix(phase, "Verifying"):
				report(installing, 0, 0)
			case strings.HasSuffix(phase, ".zip"):
				report(downloading, done, total)
			default:
				report(fetching, 0, 0)
			}
		}
		if err := m.InstallFromURL(ctx, item.ID, "", "", ""); err != nil {
			return nil, err
		}
		return nil, m.SetEnabled(item.ID, true)
	}, func(_ any, jobErr error) string {
		if jobErr != nil {
			return name + " · " + a.tr("安装失败：", "Installation failed: ", "インストール失敗：") + jobErr.Error()
		}
		if err := a.refreshPluginState(item.ID, true); err != nil {
			_ = manager.SetEnabled(item.ID, false)
			a.notifyTask(name+" · "+err.Error(), err)
			return ""
		}
		return name + " · " + a.tr("已安装并启用", "Installed and enabled", "インストールして有効化しました")
	})
}

// pluginChoices refreshes rows in place, keeping keyboard selection and filters
// while an install finishes. The registry is reloaded once per finished job.
func (a *app) pluginChoices(manager *plugins.Manager, items []plugins.Installed) ([]terminal.Choice, func() bool) {
	choices := make([]terminal.Choice, len(items))
	for i, item := range items {
		choices[i] = terminal.Choice{Label: pluginDisplayName(item), Search: item.ID, Right: a.pluginMenuStatus(item)}
		for _, descriptor := range plugins.Catalog() {
			if descriptor.ID == item.ID {
				choices[i].Detail = descriptor.Description
				break
			}
		}
	}
	finished := make(map[string]chan struct{})
	return choices, func() bool {
		reload := false
		for _, item := range items {
			if job, ok := a.pluginJob(item.ID); ok && job.Finished && finished[item.ID] != job.done {
				finished[item.ID] = job.done
				reload = true
			}
		}
		if reload {
			if updated, err := manager.List(); err == nil {
				items = updated
			}
		}
		changed := false
		for i, item := range items {
			status := a.pluginMenuStatus(item)
			if choices[i].Right != status {
				choices[i].Right = status
				changed = true
			}
		}
		return changed
	}
}

func (a *app) pluginSettings() {
	if !a.interactive || a.editor == nil {
		_ = runPlugins([]string{"list"}, a.out, a.out)
		return
	}
	manager := pluginManager()
	selected := 0
	for {
		a.pollBackground()
		items, err := manager.List()
		if err != nil {
			a.problem(err)
			return
		}
		if len(items) == 0 {
			return
		}
		choices, refresh := a.pluginChoices(manager, items)
		options := a.menuOptions(false)
		options.Refresh = refresh
		idx, err := a.editor.SelectMenu(a.tr("插件", "Plugins", "プラグイン"), choices, options, selected)
		if err != nil || idx < 0 || idx >= len(items) {
			return
		}
		selected = idx
		a.pollBackground()
		items, err = manager.List()
		if err != nil {
			a.problem(err)
			return
		}
		item := items[idx]
		if job, ok := a.pluginJob(item.ID); ok && !job.Finished {
			continue
		}
		back := a.tr("返回插件列表", "Back to plugin list", "一覧に戻る")
		enable := a.tr("启用", "Enable", "有効化")
		disable := a.tr("停用", "Disable", "無効化")
		remove := a.tr("移除", "Remove", "削除")
		install := a.tr("安装并启用", "Install and enable", "インストールして有効化")
		var actions []string
		switch {
		case item.Version == "":
			actions = []string{install, back}
		case item.Enabled:
			actions = []string{disable, remove, back}
		default:
			actions = []string{enable, remove, back}
		}
		action, err := a.editor.SelectSetting(pluginDisplayName(item), actions)
		if err != nil || action < 0 || actions[action] == back {
			continue
		}
		switch actions[action] {
		case install:
			if a.confirm(a.tr("下载并启用此插件？插件以当前用户权限运行。", "Download and enable this plugin? Plugins run with your user permissions.", "このプラグインをダウンロードして有効化しますか？現在のユーザー権限で動作します。"), install) {
				a.startPluginInstall(manager, item)
			}
		case remove:
			if !a.confirm(a.tr("移除插件 ", "Remove plugin ", "プラグインを削除 ")+pluginDisplayName(item)+"?", remove) {
				continue
			}
			if err := manager.Remove(item.ID); err != nil {
				a.problem(err)
				continue
			}
			a.problem(a.refreshPluginState(item.ID, false))
		default:
			enabled := actions[action] == enable
			if err := manager.SetEnabled(item.ID, enabled); err != nil {
				a.problem(err)
				continue
			}
			if err := a.refreshPluginState(item.ID, enabled); err != nil {
				_ = manager.SetEnabled(item.ID, item.Enabled)
				_ = a.refreshPluginState(item.ID, item.Enabled)
				a.problem(err)
			}
		}
	}
}
