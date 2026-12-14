# MCP structured orchestration

In full harness mode, when at least one visible MCP tool is connected, Hoshi exposes `mcp_discover` and `mcp_orchestrate` alongside the existing direct tools and `tool_search`. No JavaScript or codemode runtime is involved. Existing `direct`, `deferred`, `hidden`, and per-tool exposure settings are unchanged. Hidden and disabled tools are never available through orchestration. Discovery returns up to 50 matching definitions, sorted by name, and activates returned deferred tools just as `tool_search` does; use a narrower query if needed. Orchestration rejects a deferred tool until it has been activated. MCP servers and their tools retain their normal privileges; full mode is not a sandbox.

`mcp_discover` takes `{"query":"echo"}` (an empty query lists the first 50). `mcp_orchestrate` takes batches of steps, for example:

```json
{"batches":[
  [{"id":"first","tool":"mcp__example__echo","arguments":{"value":"hello"},"select":"/content/0/text"}],
  [{"id":"second","tool":"mcp__example__echo","arguments":{"value":{"$ref":"first#"}}}]
]}
```

Steps within a batch run concurrently; batches run in order. A step's optional `select` is a JSON Pointer into the complete MCP result. Without it the complete result is retained. A reference is an object containing only `$ref`, with a prior successful step ID, `#`, and a JSON Pointer into that step's selected value. `first#` refers to the whole selected value. References cannot point to the same batch, future steps, or failed steps. JSON Pointer escapes `~0` and `~1` apply; references are data, not executable expressions.

The response contains ordered `results` with each started step's `id`, `executed: true`, and `value` or `error`; a successful null is reported as `value: null`. A failed call or selection stops subsequent batches, while other calls in that batch may already have run. MCP business errors include bounded server details. Validation and reference errors before any calls return an orchestration error; after a batch has run, the response retains its results and includes `stop_reason`. Cancellation propagates to calls and is reported alongside started steps; an error on a cancelled call does not establish whether the server completed its side effects. Each call also uses its server's configured timeout and checks for withdrawn tools.

Limits: 16 batches, 8 steps per batch, 32 steps total, 256 KiB plan and resolved arguments per step, 1 MiB complete MCP result per step, a 1.5 MiB aggregate budget for encoded results, and 64 levels of argument nesting. When the aggregate budget is exceeded, oversized results are marked as omitted and later batches are stopped; started steps remain listed. Result limits are checked after the MCP SDK receives the response. Do not put credentials in tool arguments or results unless the configured server and conversation are trusted.
