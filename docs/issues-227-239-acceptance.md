# Issues 227–239 integration acceptance

Tracker: `iamcheyan/chezmoi`. All issue bodies and comments were retrieved on 2026-12-15; the Hoshi issues below had no comments. #228 (tpadmin) and #237 (host migration) are unrelated. Issue state alone was not used as evidence of implementation.

| Issue | Requirement and integration result | Evidence |
|---|---|---|
| #227 | Neovim-style theme roles, user prompt colors, retained and expandable selections, size/code review. Earlier theme patch is already in main (duplicate PR #10 closed after equal patch-id verification). This integration fixes linewise selection rendering, clears obsolete selection endpoints when tool projections change, and adds theme roles for search. | `internal/theme`, `internal/terminal/transcript_test.go`, Pi reader PTY tests; size analysis in existing maintenance documentation. |
| #229 | Commands and Space menus work during generation. Model selection is deferred until the next prompt; the active request retains its model. | `busy_commands_test.go`, busy editor/menu tests, chat-window PTY. |
| #230 | Homepage explains harness levels, Vim, ECO, local/cloud models, Pi sessions and experimental XERJ, with linked details and three languages. Later #232 redesign supersedes the original styling request. | `site/index.html`, `features.html`, `docs.html`, `vim.html`; browser checks. |
| #231 | Go-native Skills, MCP and isolated read-only subagent capability. Default Pi has no OS sandbox and no built-in subagent; its optional extension examples are identified separately. No OS sandbox claim is made for full shell or Git worktrees. | `subagent_test.go`, Skills/MCP tests, `pi-harness-compatibility.md`, `harness.md`. |
| #232 | Terminal-led website, Vim/ECO/local-first story, interaction and three languages with light/dark themes. Mechanism illustrations do not claim fabricated speed or token-saving measurements. | Static resource/translation checks and browser coverage. |
| #233 | Remove public `--web`; `/web` and leader menu start/stop/status an embedded background service. All-workspace summaries load before session bodies, with workspace shown. | Web launch/identity tests, workspace-index tests, real binary readiness/HTTP/shutdown check. |
| #234 | Correct popup bounds, Pi read-only sessions, indexed cross-workspace discovery, attachments and growing composer. CLI slash suggestions and startup/menu overlays use the terminal UI. | Web browser/session/index tests; CLI completion PTY and existing onboarding/menu tests. |
| #235 | Three-theme local simulator, multi-turn/tool examples, streaming fixture replies, Markdown, fullscreen and leader/model/history shortcuts. Complete language labels and custom controls. | Simulator and website browser tests, stylesheet/translation checks. |
| #236 | Persistent top tabs with independent runtime/worktree/history; snapshot dirty/staged/untracked files without changing parent; LLM handoff; continue/explore; fork diff; hide/reopen without stopping background work; restart without replaying prompts. Ctrl+Enter forks history, Ctrl+T is a terminal-compatible fallback. | `test-tabs.py` (20 end-to-end scenarios), tabstate/workspace/tabs tests and race checks. Same-group descendant cleanup passed repeated regression tests. |
| #238 | Bounded growing composer with scroll indication, keyboard selection/copy/delete, Shift navigation, and clickable expand/restore button. | Composer/editor regression tests and chat-window PTY. |
| #239 | Startup title removed; tabs recovered from the uncommitted tabs worktree and integrated into the current code rather than trusting an old branch label. | `headerContent` assertions, tab integration and this audit. |

## Validation and boundaries

The integration uses local deterministic model fixtures for automated tests. No live tuzi/luna call is required to validate tool authority, cancellation, history isolation or persistence, and no paid-provider result is claimed.

Linux PTY is exercised locally. macOS and Windows are cross-compiled; their interactive runtimes are not claimed to have been manually tested. Worktrees isolate working directories, not OS permissions. External Pi originals remain read-only; a fork creates Hoshi-owned writable history.

Final release verification must record the main commit, tag, successful release workflow and assets after all parallel edits settle. This file describes acceptance coverage; it is not itself proof that publication has completed.
