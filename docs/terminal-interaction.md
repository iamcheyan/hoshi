# Terminal interaction conventions

Hoshi is a CLI first. Interactive choices should read like part of the terminal conversation, not like a collection of unrelated dialogs.

## Transcript alignment

Use a two-cell left gutter: place prompt, assistant, activity and status icons in the first column, leave the second column blank, and start their text in the third column. Unmarked text and continuation rows retain the gutter; nested details may indent further. Interactive headers remain clickable after wrapping. Use Nerd Font icons sparingly with accompanying text; never rely on glyphs or color alone.

## One exception: slash-command completion

Escape toggles between the composer and reading mode, including while a response is generating. When a menu, picker, or search is open, Escape dismisses it instead; it never interrupts generation. Ctrl+C interrupts generation. A standalone Escape is not a prefix for inserting a newline.

Typing `/` keeps the command completion list next to the composer as a floating popup. It is a live suggestion list, not a separate screen. Keep its geometry stable while moving through results: show a fixed-height viewport, scroll the contents when necessary, and do not swap between a short list and a different-sized list as the selected row changes. Enter or Tab accepts a suggestion; Escape dismisses it. The mouse wheel continues to scroll the transcript.

Tab completion that asks the user to choose among several arbitrary completions is not slash-command completion and stays in the transcript flow.

## Settings, models and sessions

Slash-command completion is the main menu. Settings, models, sessions and their submenus use the same temporary floating card above the composer. Type to filter; the selected item's details wrap within the card. The active theme styles the card and the current choice is marked. Each submenu pins a Back entry at the top. Select it or press Escape to return one level; leaving a top-level command menu returns to slash-command completion. Menus are not part of conversation history or exports; a completed action reports its result in the terminal.

Use the same interaction vocabulary everywhere:

- Up/Down (or Ctrl+P/Ctrl+N) moves through choices.
- Typing filters where the picker supports search; Backspace edits the query.
- Enter confirms; Escape cancels. Page Up/Down moves by a page when useful.
- Show the current task, current value/status, and available controls in the list itself.
- If the choice set is large, keep a stable-height viewport and scroll it rather than changing layout.

## Messages while the model is working

Press Enter to steer after the current assistant response and tool batch, or Alt+Enter to send a follow-up after the current task. Pending messages use Pi’s `Steering:` and `Follow-up:` rows; Alt+Up restores all queued messages to the editor. Delivered messages appear in the conversation. Ctrl+C interrupts generation and restores pending messages to the editor.

## Confirmations

Confirmations are ordinary transcript rows, not modal dialogs. State the action and its consequence before accepting input. `y` explicitly approves; `n`, Enter, Escape, Ctrl+C, or Ctrl+D cancels. For destructive or security-sensitive actions, default to cancel and do not make approval persist beyond the operation.

## Plugins

The plugin flow first shows each plugin's purpose and installed/enabled state. Selecting a plugin opens its specific actions (install and enable, enable, disable, remove, or return) as another inline list. Explain that plugins run with the current user's permissions where relevant. Ask for an inline confirmation before downloading/enabling or removing a plugin; installing a package must not silently activate it unless the user explicitly chose “install and enable.” Update and retain the visible status after the operation.

## Implementation and review

Use the shared terminal selector and transcript integration rather than creating one-off panels. Keep non-interactive/pipe behavior textual. Tests should cover the PTY interaction, transcript retention, filtering and selection, a long list, narrow terminals, and both ordinary and full-screen modes. Slash-command menus and their pickers share the same floating card.
