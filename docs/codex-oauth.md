# Hoshi OpenAI Codex OAuth

## Goal

Let Hoshi authenticate to an OpenAI ChatGPT/Codex subscription with the same device-code sign-in pattern as Pi, then send native Codex Responses API requests. Hoshi owns the login, credentials, refresh lifecycle, and provider backend. The existing OpenAI API-key provider remains independent. xAI OAuth is a later project and is explicitly out of scope.

## User flow

- `hoshi auth codex login` starts device authorization, prints the official verification URL and one-time user code, polls until approval or expiry, exchanges the authorization code, and persists credentials.
- `hoshi auth codex status` reports whether credentials exist and their expiry; never prints token values.
- `hoshi auth codex logout` removes only Hoshi's Codex credentials.
- `hoshi --provider openai-codex --model <model>` or choosing Codex in the model picker uses the Codex backend. Interactive setup may offer login when no credential is stored.
- Non-interactive invocation without credentials exits with a concise login hint and never prompts for terminal input.

## OAuth and persistence

- Use OpenAI's device authorization endpoint and token exchange, following the upstream Pi/Mistermorph protocol and current response formats.
- Refresh expired access tokens before inference. If a request returns 401, refresh once and retry only when no streamed answer text has been emitted.
- Persist access token, refresh token, account ID and expiry under Hoshi's private state directory in a dedicated Codex credential file. Create the auth directory with mode 0700 and the file with mode 0600; write atomically. Cross-process locks serialize refresh, logout and the final login write; a concurrent login in another process can still complete after logout. Do not read or import `~/.codex` or Pi's `auth.json`.
- Never include tokens, authorization codes, or response bodies that might contain them in logs, errors, status output, session files, or config.
- The OAuth boundary accepts an injectable HTTP client for local tests; the clock is not injectable. Production endpoints remain fixed to official HTTPS origins.

## Codex inference

- Use `https://chatgpt.com/backend-api/codex/responses` with Bearer access token and ChatGPT account ID headers as required by the protocol.
- Adapt Hoshi's messages, images, tools, tool results, reasoning setting, output limit, cancellation, and streaming to Responses events. Keep Codex-specific instruction handling and `store:false` behavior.
- Map streamed text and tool calls into Hoshi's existing `chat.Result` and tool-loop behavior. Preserve assistant/tool-turn history semantics and usage metadata where the API supplies it.
- On 401, refresh and retry only before visible streamed content has been sent. On 403, surface a safe account/entitlement error. Bound response sizes and idle read duration like the existing provider.
- Keep API-key OpenAI Chat Completions behavior unchanged.

## Hoshi integration

- Add a dedicated provider value `openai-codex`; do not represent Codex as an OpenAI-compatible endpoint.
- Implement the existing `chat.Backend` interface so the established agent harness, tools, session persistence, and terminal rendering remain shared.
- Add login/status/logout command handling before model/network initialization. Add a Codex choice to model setup and model switching without changing the user's saved OpenAI endpoint or API key.
- Record provider identity and selected model in session metadata. Startup restores the recorded provider; interactive resume switches to Codex for Codex sessions, but switching from Codex to a non-Codex session requires selecting that provider first. Credentials remain outside session history and preferences.
- Include a model identifier only after it is present in the maintained Codex model catalog; allow an explicit model ID for forward compatibility.

## Security and compatibility

- All device and token endpoints must be HTTPS and exact-host validated; redirects are disabled for credential-bearing requests.
- Use context cancellation and a bounded device-code expiry. Never poll beyond expiry.
- Do not claim subscription eligibility, free quota, or provider approval. The provider may change or revoke third-party OAuth access.
- Preserve upstream Apache-2.0 notices for any source adapted from Mistermorph. Prefer a clean implementation from the documented protocol and tests where practical.

## Current limitations

- This is an experimental integration: real subscription login and inference have not been tested. Provider support and model availability may change.
- Multiple processes serialize refresh and file updates, but logout cannot cancel a device login already running in another process.
- Reasoning summaries are displayed but are not replayed as signed/encrypted reasoning items; resumed reasoning-dependent tool conversations require real-service verification.
- No account-plan display or independent Codex model catalog is implemented; the default may not be available to every account.

## Implementation snapshot

- The implementation is in `internal/chat/codex.go`, `codex_auth.go`, and `codex_lock_{unix,windows}.go`; command integration is in `cmd/hoshi/auth.go`, `main.go`, `models.go`, and `pi_runtime.go`.
- Device authorization, refresh rotation, stored credentials, Responses SSE, tools, 401 retry before streaming, CLI commands, first-run selection, model preferences, and partial session provider restoration are implemented. Read the source for the exact behavior; the bullets above describe design intent where broader.
- Latest recorded offline run: `go test ./...` (834 tests across 12 packages), `go vet ./...`, `git diff --check`, and `go test -race ./internal/chat ./internal/store` passed. Windows amd64 and macOS arm64 cross-compilation succeeded. The working tree is shared and contains unrelated uncommitted changes; results may change as it is edited.
- No real-account login, inference, entitlement or model availability test was performed. No installed binary was replaced, and no service was restarted.
- Tests cover the implemented fixture cases, not every scenario in the verification plan below. In particular, full CLI device login, cross-process login/logout cancellation and end-to-end real-provider behavior remain open.
- Related terminal NORMAL/INSERT and history-loading changes are described in `docs/modal-interaction.md` and `docs/terminal-interaction.md`; history batching and workspace-scoped filtering were tested offline. Full cross-platform interactive UI testing remains open.

## Verification plan

- Offline HTTP-fixture tests cover device-code request/poll, authorization-code exchange, malformed and denied replies, expiry, refresh-token rotation, concurrent refresh, logout races, restrictive permissions, and secret redaction.
- Responses fixtures cover request mapping, SSE text, reasoning, tool calls/results, usage, cancellation, malformed frames, size limits, 401-before-output refresh retry, no retry after output, and safe 403 handling.
- End-to-end tests exercise command login lifecycle with fake HTTP endpoints and a fake terminal, provider selection, session resume, existing OpenAI compatibility, and one-shot mode.
- Run `go test ./...`, `go vet ./...`, `git diff --check`, and a real interactive-device login only when explicitly arranged by the user; never print or capture real credentials.
