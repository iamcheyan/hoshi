# Hoshi color themes

A theme defines colors for the composer, status bar, menus, notifications, Markdown, diffs, and the selected row in reading mode.

## Choose a theme

```sh
hoshi --theme kanagawa
```

Run `/theme` to open the theme picker, or enter `/theme kanagawa` to switch directly. Hoshi saves this choice in runtime preferences when history is enabled. The `--theme` flag overrides the saved choice for the current run.

In `settings.json`, set `hoshi.ui.theme` to `"kanagawa"`. For TOML configuration, use the `theme` key under `[ui]`.

```toml
[ui]
theme = "kanagawa"
```

An unrecognized theme name selects `default`. This applies to the startup flag, configuration, saved preferences, and the `/theme` command.

## Available themes

- **default** uses Hoshi's original magenta prompt, cyan tool names, and gray secondary text. The status bar uses the terminal background.
- **blue** adapts Vim's built-in `blue` scheme with a deep blue background, cyan links, and yellow status text.
- **kanagawa** uses an ink-dark background, warm white text, blue and violet accents, and dark green and red diff backgrounds. It uses 24-bit terminal color. [Kanagawa.nvim Wave palette](https://github.com/rebelot/kanagawa.nvim/blob/master/lua/kanagawa/colors.lua)

## Color roles

| Role | UI element |
| --- | --- |
| `Foreground` / `Background` | Full-screen text and background |
| `CursorFG` / `CursorBG` | Stationary document cursor shown while the composer is focused |
| `VisualFG` / `VisualBG` | Visual-mode and mouse text selection |
| `OverlayFG` | Floating cards such as context details |
| `BadgeFG` / `BadgeBG` | Reading-mode label at the bottom edge |
| `Prompt` / `Accent` | Input prompt, titles, and emphasis |
| `UserMessage` | Sent user messages |
| `Info` / `Muted` | Selection hints, placeholders, timings, and secondary text |
| `Success` / `Error` / `Warning` | Tool success, errors, and context usage warnings |
| `Tool` / `ToolAccent` | Tool names and semantic search progress |
| `MarkdownMuted` / `MarkdownMarker` / `MarkdownHeading` / `MarkdownLink` / `MarkdownCode` / `MarkdownString` | Markdown blocks, lists, headings, links, and code |
| `DiffAdded` / `DiffRemoved` / `DiffContext` | File changes in `write` and `edit` previews |
| `MenuFG` / `MenuBG` / `MenuSelectedFG` / `MenuSelectedBG` | Menu text, background, and selected rows |
| `FocusBG` | Current row in reading mode |
| `ComposerBG` / `ComposerFocusBG` | Composer background and focused background |
| `ScrollbarTrackBG` / `ScrollbarThumbBG` | Reading viewport scrollbar track and thumb |
| `NoticeFG` / `NoticeBG` | Floating notifications |
| `FooterFG` / `FooterBG` | Pinned status bar |

To add a theme, define its roles in `internal/theme` and register its name. Colors are stored as SGR parameters such as `38;5;110`. The renderer adds escape sequences and resets.

## Reading-mode selection

Visual selection (`v`/`V`) and mouse drags copy on release, like `y`, and keep the highlighted range active so `h j k l` can extend it. Press `Esc` or `v` again to clear it. Selection colors come from `VisualFG`/`VisualBG`, and the reading cursor uses `CursorFG`/`CursorBG`.

## Terminal behavior

In full-screen mode, Hoshi uses the terminal's alternate screen with a fixed header, composer, and status bar. Changing the theme repaints the visible transcript and controls. In inline mode, earlier output keeps its original colors in terminal scrollback.

Use `--no-fullscreen` or set `ui.fullscreen = false` to use inline mode. `NO_COLOR=1` and non-terminal output disable color.
