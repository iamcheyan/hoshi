package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/store"
)

func runAuth(args []string, out, stderr io.Writer) int {
	if len(args) < 2 || (args[0] != "codex" && args[0] != "xai") {
		fmt.Fprintln(stderr, "Usage: hoshi auth codex|xai login|status|logout")
		return 2
	}
	state, err := store.StateDirectory()
	if err != nil {
		fmt.Fprintln(stderr, clean(err.Error()))
		return 1
	}
	if args[0] == "xai" {
		return runXAIAuth(args[1:], state, out, stderr)
	}
	switch args[1] {
	case "login":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "Usage: hoshi auth codex login")
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		err = chat.CodexLogin(ctx, state, nil, func(url, code string) { fmt.Fprintf(out, "Open %s and enter code: %s\n", url, clean(code)) })
		if err != nil {
			fmt.Fprintln(stderr, clean(err.Error()))
			return 1
		}
		fmt.Fprintln(out, "Codex sign-in complete.")
		return 0
	case "status":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "Usage: hoshi auth codex status")
			return 2
		}
		logged, expiry, err := chat.CodexTokenStatus(state)
		if err != nil {
			fmt.Fprintln(stderr, clean(err.Error()))
			return 1
		}
		if !logged {
			fmt.Fprintln(out, "Codex: not signed in")
			return 0
		}
		fmt.Fprintln(out, "Codex: signed in")
		if !expiry.IsZero() {
			fmt.Fprintf(out, "Access token expires: %s\n", expiry.Local().Format(time.RFC3339))
		}
		return 0
	case "logout":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "Usage: hoshi auth codex logout")
			return 2
		}
		if err := chat.DeleteCodexToken(state); err != nil {
			fmt.Fprintln(stderr, clean(err.Error()))
			return 1
		}
		fmt.Fprintln(out, "Codex credentials removed.")
		return 0
	default:
		fmt.Fprintln(stderr, "Usage: hoshi auth codex login|status|logout")
		return 2
	}
}

func (a *app) codexLoginLabel() string {
	logged, name, err := chat.CodexAccountLabel(a.cfg.StateDir)
	label := "OpenAI Codex · ChatGPT"
	if err != nil {
		return label + " · " + a.tr("状态不可用", "status unavailable", "状態を取得できません")
	}
	if logged {
		label += " · " + a.tr("已登录", "signed in", "ログイン済み")
		if name = clean(name); name != "" {
			label += " · " + name
		}
	}
	return label
}

func (a *app) codexAccountMenu() {
	choice, err := a.editor.SelectSetting(a.codexLoginLabel(), []string{a.tr("完成", "Done", "完了"), a.tr("重新登录", "Sign in again", "再ログイン")})
	if err == nil && choice == 1 {
		a.loginCodex([]string{"codex"})
	}
}
func (a *app) loginCodex(args []string) {
	if len(args) == 1 && args[0] == "xai" {
		a.loginXAI()
		return
	}
	if len(args) > 1 || len(args) == 1 && args[0] != "codex" {
		a.line("Usage: /login [codex|xai]")
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	type devicePrompt struct{ url, code string }
	prompt := make(chan devicePrompt, 1)
	done := make(chan error, 1)
	go func() {
		done <- chat.CodexLogin(ctx, a.cfg.StateDir, nil, func(url, code string) { prompt <- devicePrompt{url, code} })
	}()
	var err error
	select {
	case err = <-done:
	case p := <-prompt:
		if a.editor == nil {
			cancel()
			<-done
			a.problem(fmt.Errorf("interactive terminal required"))
			return
		}
		var cancelled bool
		err, cancelled = a.editor.DeviceLoginPopup(ctx,
			a.tr("Codex 设备登录", "Codex device sign-in", "Codex デバイスログイン"),
			a.tr("浏览器打开：", "Open: ", "ブラウザで開く: ")+p.url,
			a.tr("一次性验证码：", "One-time code: ", "ワンタイムコード: ")+clean(p.code),
			a.tr("等待浏览器授权，请勿分享验证码。", "Waiting for authorization. Do not share the code.", "認証待ちです。コードを共有しないでください。"),
			a.tr("Y 复制链接 · Esc / Ctrl+C 取消", "Y copy link · Esc / Ctrl+C cancel", "Y リンクをコピー · Esc / Ctrl+C キャンセル"), p.url,
			a.tr("已向终端发送复制请求", "Copy request sent to terminal", "端末にコピーを要求しました"),
			a.tr("复制请求发送失败", "Could not send copy request", "コピー要求に失敗しました"), done)
		if cancelled {
			cancel()
			<-done
			a.line(a.tr("已取消 Codex 登录。", "Codex sign-in cancelled.", "Codex ログインをキャンセルしました。"))
			return
		}
	}
	if err != nil {
		a.problem(err)
		return
	}
	a.codexAccountMenu()
	a.line(a.tr("Codex 登录成功。请在 /model 中选择 Codex。", "Codex sign-in complete. Choose Codex in /model.", "Codex にログインしました。/model で Codex を選択してください。"))
}

func (a *app) useCodex(model string) error {
	if err := a.prefs.UpdateRuntimePreferences(func(p *store.RuntimePreferences) error {
		p.Provider = chat.CodexProvider
		p.CodexModel = model
		return nil
	}); err != nil {
		return err
	}
	a.cfg.Provider, a.cfg.Endpoint, a.cfg.Model = chat.CodexProvider, chat.CodexEndpoint, model
	a.cfg.PiProvider = ""
	a.backend = chat.NewStoredCodex(a.cfg.StateDir, a.cfg.ResponseTimeout)
	a.history = a.defaultHistory()
	a.resumeDefault = nil
	a.session = a.history.New(a.tr("未命名", "Untitled", "無題"), model)
	a.session.Cwd = a.cwd()
	if a.session.Pi != nil {
		if _, err := a.session.Pi.AppendModelChange(chat.CodexProvider, model); err != nil {
			return err
		}
	}
	return nil
}
