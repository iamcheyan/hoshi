# xAI subscription OAuth plan

## Scope and protocol

Add a separate `xai-oauth` provider for the xAI Grok/X subscription, not an API-key configuration or local proxy. Pi 1.10.0 uses OAuth device authorization at `https://auth.x.ai/oauth2/device/code` and `https://auth.x.ai/oauth2/token`, then uses the access token against the xAI API. The public client ID is `b1a00492-073a-47ea-816f-4c329264a828`; scopes should be the minimum needed for device access and refresh. Mistermorph independently documents the same flow. The issuer and credential-bearing endpoints are fixed HTTPS origins; verification links are restricted to trusted xAI hosts. No third-party CLI credentials are imported.

## Intended behavior

- `hoshi auth xai login|status|logout` and `/login xai`; no browser password entry in Hoshi, no tokens in output.
- Private `<state>/auth/xai.json`, atomic mode-0600 write in a mode-0700 directory, isolated from Codex and API-key settings. Serialize refresh and logout, support rotation, cancellation, bounded polling and safe errors.
- Use the xAI-supported inference protocol and Hoshi's existing tool loop, streaming, session metadata and model picker. Refresh on expiration and at most once on a pre-stream HTTP 401; never replay an already streamed tool or answer.
- Tests use only local HTTP fixtures; real login and subscription access require explicit user arrangement. Do not imply that a subscription or model is guaranteed to work.

## Implementation and limitations

- `internal/chat/xai_auth.go` implements the device flow, local credential file, refresh and logout. `internal/chat/xai.go` sends streamed Responses requests with the existing Hoshi tool loop. The CLI exposes `hoshi auth xai login|status|logout` and `/login xai`; first-run setup and `/model` include xAI. Use `hoshi --provider xai-oauth --model <model>` for explicit selection.
- The access token is independent from the API-key provider and Codex. Cross-process file locks serialize refresh and file updates; logout cannot cancel a device login already in progress in another process. Status reports local credential presence, not subscription entitlement. Logout removes local credentials and does not revoke the remote grant.
- Model choice defaults to `grok-4.5`, a model in the locally maintained Pi catalog; actual account availability has not been verified. In-session switching back from an OAuth provider to some non-OAuth sessions requires selecting the original provider first.
- Responses mapping and SSE parsing are shared with Codex. Signed/encrypted reasoning replay is not implemented; advanced reasoning-dependent tool transcripts need real-service verification. xAI support is experimental and provider behavior can change.
- Local fixture tests cover login and pending polling, trusted verification links, permissions, refresh rotation and pre-stream 401 retry, tool continuation, CLI status/logout, configuration isolation and error redaction. `go test ./...` (844 tests in 12 packages), `go vet ./...`, `git diff --check`, race tests for chat/store and Windows amd64/macOS arm64 cross-builds passed. No real subscription login or inference has been performed. The Pi and Mistermorph sources are reference material, not imported dependencies.
