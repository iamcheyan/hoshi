# MCP 支持

Go 原生结构化工具发现和批次编排的格式、权限与限制见 [MCP structured orchestration](mcp-orchestration.md)。原有 direct / deferred 配置继续生效。

Hoshi 在 `full` harness 且后端支持工具调用时读取 Pi 用户配置 `~/.pi/agent/mcp.json`（可用 `PI_CODING_AGENT_DIR` 指定目录），再读取 Hoshi 用户配置 `~/.config/hoshi/mcp.json`（实际位置由系统用户配置目录决定）。Hoshi 中同名服务器完整替换 Pi 的条目；因此已有 Pi 配置中的服务器也可能启动。MCP 服务器是可信代码：stdio 以当前用户权限执行，HTTP 服务器可能访问网络或修改数据；MCP 操作不经过工作区写入确认。默认不读取项目配置；启动 Hoshi 时由用户显式设置 `HOSHI_TRUST_PROJECT_MCP=1` 才读取会话工作目录中的 `.pi/mcp.json`。这个开关信任当前运行期间打开的项目，项目文件本身无法授予信任；仅在信任项目时使用。

```json
{
  "mcpServers": {
    "local": { "command": "example-mcp-server", "args": [], "env": { "API_KEY": "${EXAMPLE_API_KEY}" }, "timeout": 60 },
    "remote": { "url": "https://example.com/mcp", "headers": { "Authorization": "Bearer ${EXAMPLE_TOKEN}" } }
  }
}
```

使用 `hoshi mcp login NAME` 显式登录 HTTP MCP：在浏览器打开命令显示的授权地址，并在本机回调后完成授权（支持动态客户端注册）。OAuth 要求 HTTPS，回环地址可使用 HTTP；不能与配置中的 `Authorization` header 同时使用。令牌及刷新信息保存在系统用户配置目录下 `hoshi/mcp-oauth/`（文件权限 0600），按服务器 URL 隔离；后续连接自动使用及刷新令牌，不会自动发起交互式登录。删除该目录中对应文件可清除本地凭据。当前需要服务端支持动态客户端注册。

刷新前会在同一目录持久化 `.refreshing` 标记；刷新中断或保存失败时，其他进程拒绝使用旧令牌。原进程可在存储恢复后重试保存；否则再次运行 `hoshi mcp login NAME` 完成重新授权并清除标记。不要手工删除标记后重用旧令牌：服务端可能已经轮换令牌。远端轮换与本地保存不是原子事务，断电和文件系统故障仍可能要求重新授权；Windows 上目录元数据同步不提供与 Unix 相同的持久性保证。

使用 `hoshi mcp add NAME -- COMMAND [ARGS...]` 或 `hoshi mcp add NAME --url URL` 添加，`hoshi mcp remove NAME` 删除，`hoshi mcp enable NAME` / `disable NAME` 修改启用状态，`hoshi mcp exposure NAME direct|deferred|hidden` 修改暴露方式。`hoshi mcp list` 连接并检查合并后的配置，失败时退出码为 1；聊天中 `/mcp` 或 `/mcp list` 显示相同检查结果，`/mcp enable NAME`、`/mcp disable NAME` 和 `/mcp exposure NAME direct|deferred|hidden` 可修改状态。管理命令只修改 Hoshi 用户配置中已有的服务器，不能直接管理仅存在于 Pi 或项目配置中的条目；保留其他 JSON 字段，配置变更在下一轮生效。

可信项目中，同名服务器（`-` 和 `_` 视为相同）优先于用户服务器。项目条目包含 `command`、`url` 或 `type` 时完整替换用户条目；三者均不含时只能覆盖已有用户服务器的 `enabled`、`exposure`、`toolExposure`，保留用户传输、环境和 headers。孤立覆盖和其他字段会报错跳过。项目 `auth` 不受支持。

stdio 支持 `command`、`args`、`cwd`、`env`，HTTP 支持 streamable HTTP 的 `url`、`headers`；可选 `type` 为 `stdio`、`http` 或 `streamable-http`。两者支持 `enabled`、`timeout`（秒，默认 60）、`description` 和 `exposure`（`direct`、`deferred` 或 `hidden`，默认 `direct`）。`toolExposure` 可按原始工具名覆盖：精确名称优先于包含 `*` 的模式，多个模式按 JSON 中的顺序取第一个匹配。隐藏工具不会声明或允许调用；服务器为 hidden 时可用逐工具 direct 选择性暴露工具，其资源仍隐藏。不支持的 exposure 会报错并跳过该服务器。`env` 和 `headers` 支持环境变量展开；`!command` 不会执行。stdio 路径支持 `~/`，相对 `cwd` 相对于会话工作目录。HTTP 不跟随重定向。不要在配置中直接保存密钥。

deferred 工具先由 `tool_search` 根据名称或描述搜索，匹配后在下一次模型请求中声明并可调用；已加载工具在 Pi 会话分支中恢复。每次最多加载 10 个匹配项。资源工具仍直接声明。

每轮并发连接各服务器并发现工具，单个服务器仍按其 timeout 限制连接和发现时间。向模型提供 `mcp__服务器名__工具名`；归一化后名称冲突时，冲突工具使用基于原始服务器名和工具名的稳定哈希后缀，并路由到对应的原始工具。有资源的服务器还提供 `list_mcp_resources`、`list_mcp_resource_templates` 和 `read_mcp_resource`。指定服务器的列表调用返回一页并支持 cursor；不指定服务器时遍历所有页。资源内容目前以 JSON 返回，包含 base64 编码的二进制内容；MCP App 的 `ui://` 和指定 MIME 类型资源会被过滤。调用错误及 MCP 的 `isError` 均标记为失败。对声明支持工具列表变更的服务器，调用前重新检查完整工具列表；工具已撤回或列表刷新失败时不执行调用。连接可被 Ctrl+C 中断；轮次结束或发现失败后关闭会话，在 Unix 上清理 stdio 进程组，其他平台由 SDK 清理直接子进程。

与 Pi 仍有差异：项目可信状态是进程环境变量而非按项目持久授权；无项目级管理命令和交互式 `/mcp` 管理菜单、provider token、codemode、后台连接和动态工具列表、自动重连、进度重置超时、资源重试、2026-07-28 无状态协议、资源图片转换及二进制临时文件、资源链接转换、工具结果截断、日志与 stderr 详情。默认 exposure 为 direct（Pi 为 codemode）；不支持的 exposure 报错，不自动降级。CLI add 只支持基础 command 或 URL，未提供 Pi 的全部选项。资源列表项包含 `server` 与嵌套的 `resource` 或 `resourceTemplate`，与 Pi 的平铺格式不同。客户端不会把服务端只读提示当作权限保证。
