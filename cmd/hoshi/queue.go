package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/iamcheyan/hoshi/internal/chat"
	"github.com/iamcheyan/hoshi/internal/terminal"
)

func (a *app) enqueueMessage(parts []terminal.Part, followUp bool) {
	// Tab actions belong to the host and must never enter the model queue.
	if (a.editor == nil || !a.editor.ModalEditing) && tabEnabled() && len(parts) == 1 && parts[0].Image == nil && parts[0].Paste == nil && parts[0].File == nil {
		text := strings.TrimSpace(parts[0].Text)
		if strings.HasPrefix(text, "/") && !strings.ContainsAny(text, "\r\n") {
			words, err := splitCommandWords(text)
			if err == nil && a.runTabCommand(words, nil) {
				return
			}
		}
	}
	var text strings.Builder
	message := queuedMessage{FollowUp: followUp}
	for _, part := range parts {
		switch {
		case part.Image != nil:
			message.Images = append(message.Images, *part.Image)
		case part.Paste != nil:
			text.WriteString(*part.Paste)
		case part.File != nil:
			fmt.Fprintf(&text, "\n<file path=%q>\n%s\n</file>\n", part.File.Name, part.File.Text)
		default:
			text.WriteString(part.Text)
		}
	}
	message.Text = strings.TrimSpace(text.String())
	if message.Text == "" && len(message.Images) == 0 {
		return
	}
	a.queueMu.Lock()
	a.queued = append(a.queued, message)
	a.queueMu.Unlock()
	a.refreshQueueDisplay()
}

func (a *app) refreshQueueDisplay() {
	if a.editor != nil {
		a.editor.PaintBottom()
	}
	if a.chatWindow != nil {
		a.chatWindow.Paint(true)
	}
}

func (a *app) restoreQueuedParts() []terminal.Part {
	a.queueMu.Lock()
	var parts []terminal.Part
	for _, message := range a.queued {
		if len(parts) > 0 {
			parts = append(parts, terminal.Part{Text: "\n\n"})
		}
		if message.Text != "" {
			parts = append(parts, terminal.Part{Text: message.Text})
		}
		for _, image := range message.Images {
			parts = append(parts, terminal.Part{Image: &image})
		}
	}
	a.queued = nil
	a.queueMu.Unlock()
	if len(parts) > 0 {
		a.refreshQueueDisplay()
	}
	return parts
}

func (a *app) queuedMessages() []queuedMessage {
	a.queueMu.Lock()
	defer a.queueMu.Unlock()
	return append([]queuedMessage(nil), a.queued...)
}

// takeQueuedPrompts mirrors Pi PendingMessageQueue.take, independently for each queue.
func (a *app) takeQueuedPrompts(followUp bool) []chat.Prompt {
	a.queueMu.Lock()
	mode := a.cfg.SteeringMode
	if followUp {
		mode = a.cfg.FollowUpMode
	}
	var prompts []chat.Prompt
	remaining := a.queued[:0]
	for _, message := range a.queued {
		if message.FollowUp == followUp && (mode == "all" || len(prompts) == 0) {
			prompts = append(prompts, chat.Prompt{Text: message.Text, Images: message.Images, QueuedFollowUp: message.FollowUp})
		} else {
			remaining = append(remaining, message)
		}
	}
	clear(a.queued[len(remaining):])
	a.queued = remaining
	a.queueMu.Unlock()
	if len(prompts) > 0 {
		a.refreshQueueDisplay()
	}
	return prompts
}

func (a *app) restoreUndeliveredPrompts(prompts []chat.Prompt) {
	messages := make([]queuedMessage, 0, len(prompts))
	for _, p := range prompts {
		messages = append(messages, queuedMessage{Text: p.Text, Images: p.Images, FollowUp: p.QueuedFollowUp})
	}
	a.queueMu.Lock()
	a.queued = append(messages, a.queued...)
	a.queueMu.Unlock()
	a.refreshQueueDisplay()
}

func (a *app) dropQueued(index int) {
	a.queueMu.Lock()
	if index >= 0 && index < len(a.queued) {
		a.queued = append(a.queued[:index], a.queued[index+1:]...)
	}
	a.queueMu.Unlock()
	a.refreshQueueDisplay()
}

// actOnQueuedRow avoids acting on a different message if the model consumed
// the displayed row between rendering the queue and the mouse click.
func (a *app) actOnQueuedRow(index int, expected queuedMessage, remove bool) bool {
	a.queueMu.Lock()
	if index < 0 || index >= len(a.queued) || a.queued[index].Text != expected.Text || a.queued[index].FollowUp != expected.FollowUp || len(a.queued[index].Images) != len(expected.Images) {
		a.queueMu.Unlock()
		return false
	}
	if remove {
		a.queued = append(a.queued[:index], a.queued[index+1:]...)
	} else {
		a.queued[index].FollowUp = !a.queued[index].FollowUp
	}
	a.queueMu.Unlock()
	a.refreshQueueDisplay()
	return true
}

func (a *app) queueCommand(args []string) {
	messages := a.queuedMessages()
	if len(args) == 0 {
		if len(messages) == 0 {
			a.line(a.tr("没有排队消息。", "No queued messages.", "キューにメッセージはありません。"))
			return
		}
		for i, message := range messages {
			mode := a.tr("插入", "steer", "割り込み")
			if message.FollowUp {
				mode = a.tr("后续", "follow-up", "フォローアップ")
			}
			a.line(formatQueueRow(i+1, mode, message.Text))
		}
		return
	}
	if args[0] == "clear" {
		a.queueMu.Lock()
		a.queued = nil
		a.queueMu.Unlock()
		a.refreshQueueDisplay()
		a.line(a.tr("已清空排队消息。", "Cleared queued messages.", "キューを消去しました。"))
		return
	}
	if args[0] == "restore" {
		if len(messages) == 0 {
			a.line(a.tr("没有排队消息。", "No queued messages.", "キューにメッセージはありません。"))
			return
		}
		a.draft = a.restoreQueuedParts()
		if a.editor != nil {
			a.editor.PaintBottom()
		}
		a.line(a.tr("已将队列恢复到输入框，可编辑后重新发送。", "Restored queued messages to the editor for editing.", "キューを入力欄に戻しました。編集して再送信できます。"))
		return
	}
	if len(args) == 2 && (args[0] == "drop" || args[0] == "steer" || args[0] == "later") {
		var index int
		if _, err := fmt.Sscan(args[1], &index); err != nil || index < 1 {
			a.problem(errors.New("queued message not found"))
			return
		}
		a.queueMu.Lock()
		if index > len(a.queued) {
			a.queueMu.Unlock()
			a.problem(errors.New("queued message not found"))
			return
		}
		if args[0] == "drop" {
			a.queued = append(a.queued[:index-1], a.queued[index:]...)
		} else {
			a.queued[index-1].FollowUp = args[0] == "later"
		}
		a.queueMu.Unlock()
		a.refreshQueueDisplay()
		if args[0] == "drop" {
			a.line(a.tr("已删除排队消息。", "Dropped queued message.", "キューのメッセージを削除しました。"))
		}
		return
	}
	a.problem(errors.New("usage: /queue [restore|drop N|steer N|later N|clear]"))
}

func formatQueueRow(index int, mode, text string) string {
	return fmt.Sprintf("%d. [%s] %s", index, mode, text)
}
