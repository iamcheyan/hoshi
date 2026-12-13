# Terminal interaction conventions

Hoshi is a CLI first. Interactive choices should read like part of the terminal conversation, not like a collection of unrelated dialogs.

## Transcript alignment

Use a two-cell left gutter: place prompt, assistant, activity and status icons in the first column, leave the second column blank, and start their text in the third column. Unmarked text and continuation rows retain the gutter; nested details may indent further. Interactive headers remain clickable after wrapping. Use Nerd Font icons sparingly with accompanying text; never rely on glyphs or color alone.

## Chat focus

Interactive chat starts in NORMAL. Press Enter or `i` to enter INSERT; press Escape to return to NORMAL without losing the draft. A menu, picker, or search can handle Escape first. Scrolling to the bottom does not change modes. Ctrl+C first clears the composer draft; when it is empty, Ctrl+C interrupts generation, even if a menu or search has focus. It does not exit the application. See [modal interaction](modal-interaction.md) for the full behavior.

## Settings, models and sessions

Space in NORMAL opens the main command menu; press Space again (`Space Space`) to open the model picker. Slash commands can still be typed in INSERT. Settings, models, sessions and their submenus use the same temporary floating card above the composer. Type to filter; the selected item's details wrap within the card. The active theme styles the card and the current choice is marked. Each submenu pins a Back entry at the top. Select it or press Escape to return one level; backing out of a top-level command picker can reopen the Space menu. Menus are not part of conversation history or exports; a completed action reports its result in the terminal.

In the model picker, type a model or provider name in the search field. Press Ctrl+F on a highlighted model to toggle its favorite; ★ marks favorites. Favorites sort first without changing the filter. Favorites are shared across workspaces and persist when runtime preferences are enabled; otherwise they last for the current process.

Use the same interaction vocabulary everywhere:

- Up/Down (or Ctrl+P/Ctrl+N) moves through choices.
- Typing filters where the picker supports search; Backspace edits the query.
- Enter confirms; Escape cancels. Page Up/Down moves by a page when useful.
- Show the current task, current value/status, and available controls in the list itself.
- If the choice set is large, keep a stable-height viewport and scroll it rather than changing layout.

## Messages while the model is working

Press Enter to steer after the current assistant response and tool batch, or Alt+Enter to send a follow-up after the current task. Pending messages use Pi’s `Steering:` and `Follow-up:` rows; Alt+Up restores all queued messages to the editor. Delivered messages appear in the conversation. Ctrl+C first clears any composer draft; with an empty draft it interrupts generation and restores pending messages to the editor.

## Confirmations

Confirmations are ordinary transcript rows, not modal dialogs. State the action and its consequence before accepting input. `y` explicitly approves; `n`, Enter, Escape, Ctrl+C, or Ctrl+D cancels. For destructive or security-sensitive actions, default to cancel and do not make approval persist beyond the operation.

## Plugins

The plugin flow first shows each plugin's purpose and installed/enabled state. Selecting a plugin opens its specific actions (install and enable, enable, disable, remove, or return) as another inline list. Explain that plugins run with the current user's permissions where relevant. Ask for an inline confirmation before downloading/enabling or removing a plugin; installing a package must not silently activate it unless the user explicitly chose “install and enable.” Update and retain the visible status after the operation.

## Implementation and review

Use `Space v f` or `/clean` to toggle clean mode, which compacts tool activity in both the chat and reader. The choice is remembered per workspace; disabling it restores the existing tool expansion state. `/` searches the visible transcript, highlighting every occurrence while typing; `n`/`N` move between matches while search is active. Collapsed tool activity is separated by a blank line and marked `✓` when every call succeeded or `✗` when any call failed or was stopped; failures stay folded too. Without a search, `n`/`N` move between user questions and assistant answers; the selected message is highlighted and `y` copies it. Tool activity is collapsed locally by rule and never invokes the model.

Use the shared terminal selector and transcript integration rather than creating one-off panels. Keep non-interactive/pipe behavior textual. Tests should cover the PTY interaction, transcript retention, filtering and selection, a long list, narrow terminals, and both ordinary and full-screen modes. Slash-command menus and their pickers share the same floating card.
