# Pi-compatible configuration

Hoshi reads Pi's JSON settings format. The shared user file is `~/.pi/agent/settings.json`; project settings belong in `.pi/settings.json`. Project settings override user settings, and command-line flags override both. Hoshi also accepts a JSON file passed to `--config`. The default Hoshi JSON location `~/.config/hoshi/settings.json` is loaded as an additional user layer.

Copy [settings.example.json](../settings.example.json) to either Pi settings location to start. The file keeps Pi's top-level JSON structure, so the same file can be opened by either program. Hoshi applies supported shared fields and accepts unknown Pi fields without rewriting or rejecting the file. Pi-only settings that Hoshi has not implemented remain inert in Hoshi. Hoshi-specific settings live under `hoshi` so Pi can ignore them. Hoshi never writes runtime choices back into `settings.json`.

## Shared Pi fields Hoshi consumes

| Pi field | Hoshi behavior |
| --- | --- |
| `hoshi.defaultProvider`, `hoshi.defaultModel` in `~/.config/hoshi/models.json` | Select a provider and model from Hoshi's Pi-compatible model registry. Model definitions, defaults, endpoints, context sizes, and provider credentials belong in `models.json`; reference environment variables for credentials. |
| `defaultThinkingLevel`, `modelThinkingLevels` | Map Pi thinking levels to Hoshi's supported on/off/auto modes. Provider-specific thinking controls can differ. |
| `steeringMode`, `followUpMode`, legacy `queueMode` | Set busy-time message queue behavior. |
| `defaultTools` | When explicitly set, selects Pi-named tools. `bash` maps to Hoshi's shell implementation. `+name` and `-name` entries merge with the inherited selection. With no explicit field, Hoshi keeps its own default read-only tools. A Pi tool list never changes Hoshi's harness mode. Writes and shell are available only when the user separately selects Hoshi's `full` harness. Shell commands then run like Pi's built-in bash tool; writes outside the workspace still require Hoshi's approval. |
| `sessionDir` | Select the Pi-compatible session directory. |
| `compaction`, `retry` | Configure compaction thresholds and provider retry behavior. |
| `theme`, `tuiMode` | Map supported theme and fullscreen choices. |
| `ui.relative_number` | Display Neovim-style relative line numbers in the modal transcript reader; toggle at runtime with `:set relativenumber`. |

`settings.json` contains runtime and Pi-compatible interaction settings; model defaults and definitions live in Hoshi's `models.json`. Pi’s `images.autoResize` and `images.blockImages` fields apply to read-tool images and provider-bound requests. Hoshi retains images in the session when the selected model is text-only, then substitutes Pi’s model-specific placeholder when building the request. The read tool uses a 2000-pixel edge and 4.5 MiB base64 payload budget by default, and loads the selected provider/model `inputLimits.images.resize` overrides from Hoshi’s Pi-compatible `~/.config/hoshi/models.json`. Hoshi keeps its own hard byte and dimension caps. Supported images that already fit are passed through unchanged; images that require resizing are re-encoded, with EXIF orientation applied before output.

Pi configuration fields that Hoshi does not implement, including extensions, package loading, Pi Skills, provider-specific retry tuning, terminal-specific rendering, analytics, and branch-summary prompts, remain valid in the file but have no effect in Hoshi. Custom Pi extension tools are kept in `defaultTools` but cannot run unless Hoshi implements them. Project trust is not inferred from a copied settings file. Hoshi's `hoshi.chat.readOutside` setting can further restrict absolute paths.

## Hoshi-specific fields

Put Hoshi settings under the top-level `hoshi` object. Their nested names use the same camelCase convention as Pi. For example:

```json
{
  "hoshi": {
    "chat": {
      "systemPrompt": "Follow the repository conventions.",
      "readOutside": false,
      "harness": "full"
    },
    "openai": {
      "endpoint": "http://localhost:11434/v1/chat/completions",
      "responseTimeout": "10m"
    },
    "ui": {
      "language": "en",
      "theme": "blue"
    }
  }
}
```

Supported Hoshi sections are `aws`, `openai`, `chat`, `history`, `images`, `index`, `search`, `models`, `ui`, `web`, and `npu`. Their field names match the legacy TOML schema after converting snake_case to camelCase. Hoshi-only options must stay under `hoshi`, which lets Pi ignore them while preserving the shared file. Never put API keys, AWS secrets, or passwords in this file.

The old `~/.config/hoshi/config.toml` supplies Hoshi defaults when present. Shared JSON fields and the `hoshi` object can override their corresponding TOML fields. Copying an ordinary Pi file retains Hoshi’s separate path policy. New settings should use Pi's JSON structure. See [the Pi settings reference](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/settings.md) for the full upstream schema.

## Local-model ECO mode

In the terminal, use /settings → ECO or /eco on, /eco off and /eco status. ECO defaults to off. With history enabled, the terminal saves your choice across restarts. The JSON setting is hoshi.chat.eco. ECO applies to Intel NPU and OpenAI-compatible endpoints on localhost, loopback or private IP addresses, and .local hosts.

Text reads return up to 120 lines with a continuation offset. Directory listings default to 60 entries, file searches to 80 results, and grep to 20 matches. These tools and shell share a text budget across each batch with a 256-byte minimum per call plus notices. For an 8K window the batch budget is 4 KiB. Shell preserves longer logs on disk. Project instructions have a combined 3 KiB prompt budget.

For known windows, ECO scales the default compaction thresholds. An 8K model reserves 1,024 tokens and keeps about 2,048 recent tokens. Explicit Pi thresholds take precedence. Automatic threshold checks need a configured window.
## Local terminal request defaults

Local models use an output ceiling of one eighth of the known window, up to 2,048 tokens, or 2,048 for unknown windows. Explicit output limits, including zero, take precedence. These defaults apply with ECO off.

For a known window, local sessions estimate input before sending, including the new prompt, tools and system instructions. The estimate supplements provider usage where available. Ordinary mode defaults to reserving one quarter of the window and keeping about half during compaction, capped at the corresponding Pi defaults. Explicit Pi settings still take precedence over these defaults. The output limit also counts toward the required reserve. Summarization is deferred until another model request needs space.

Local workspace requests omit the changing directory listing from the system prompt. Tool schemas use a stable order and short descriptions. Prefix reuse depends on the inference server and its chat template. A standalone greeting in an empty session can skip tool schemas. Follow-ups retain the configured tools.
