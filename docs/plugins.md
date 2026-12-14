# Hoshi 插件

插件是独立的可选 ZIP，不嵌入主程序。网页聊天（`/web start`、`/web status`、`/web stop`）和 Vim 浏览模式已集成在 Hoshi 核心中，不再作为插件发布。每次正式 Release 发布六个平台的 Hoshi 主程序、以下插件包和覆盖全部文件的 `SHA256SUMS`。

| 插件 | Release 资产 | 内容 |
| --- | --- | --- |
| XERJ | `hoshi-plugin-xerj-{os}-{arch}.zip` | 对应平台的 XERJ 可执行文件、上游许可证和发行说明 |

`os` 为 `linux`、`darwin` 或 `windows`，`arch` 使用 Go 的 `amd64` 或 `arm64`，共六种组合。

## 安装和管理

在交互设置菜单的“插件”页中，用方向键移动、空格切换勾选，回车应用；已启用插件预先勾选。勾选未安装插件后确认，即开始下载并启用。也可使用以下命令：

```bash
hoshi plugins list
hoshi plugins install xerj
hoshi plugins enable xerj
```

安装不会自动启用。安装器读取 Hoshi GitHub Release 元数据中的 asset SHA-256，下载并核对 ZIP，再验证清单内每个文件的大小及哈希。校验和只能验证发布文件的一致性，并非独立签名；请仅信任已审核的发布来源。

离线安装或指定版本：

```bash
hoshi plugins install --file ./hoshi-plugin-xerj-linux-amd64.zip xerj
hoshi plugins install --tag v0.1.0 xerj
hoshi plugins disable xerj
hoshi plugins remove xerj
```

`--tag` 的值应替换为实际发布标签。Windows 和 macOS 的 XERJ 离线安装也应选取本机平台包。插件状态默认位于 `~/.local/state/hoshi/plugins`，设置了绝对路径 `XDG_STATE_HOME` 时位于该目录下的 `hoshi/plugins`。主程序更新不代表插件自动更新。

## 拆分边界

网页聊天不属于插件：页面资源内嵌在 `internal/webchat/page.html`，`/web start` 启动的 HTTP 服务、回环地址限制、会话存储、模型调用与安全检查都由主程序实现。用 `/web` 或设置菜单开启，无需安装任何插件。

普通 Ollama provider 仍可发现和使用本机已安装的模型，并可在模型菜单下载推荐模型。其他模型可使用 `ollama pull` 下载。

阅读模式（Vim 浏览）已集成在 Hoshi 核心中，通过配置项 `vim_mode = true` 启用。普通界面向上滚动或按 Esc 会进入阅读视图，滚到最底部或再次按 Esc 返回普通界面。生成期间向上滚动或按 Esc 可阅读上下文，Ctrl+C 中断生成。

XERJ 是 `executable` 插件，包含固定 `1.0.0-rc.105` 版上游程序。运行时直接使用已安装且显式启用的插件入口，安装后不会再自动下载 XERJ runtime。项目索引和检索接线仍由宿主负责；插件管理与项目索引数据清理是不同操作。

## ZIP 清单

每个 ZIP 根目录包含 `manifest.json`，资源文件不套额外顶层目录。清单格式为：

```json
{
  "schema_version": 1,
  "id": "xerj",
  "name": "XERJ",
  "version": "1.0.0-rc.105",
  "kind": "executable",
  "host_api": 1,
  "platforms": ["linux/amd64"],
  "entry": "bin/xerj",
  "files": [{"path": "bin/xerj", "size": 123, "sha256": "<64 hexadecimal characters>"}],
  "description": "Pinned XERJ lexical search executable",
  "license": "Apache-2.0"
}
```

示例中的大小和哈希仅表示字段结构，实际值由打包工具计算。`version` 是 SemVer：XERJ 使用其上游版本 `1.0.0-rc.105`。`kind` 为 `assets` 或 `executable`；XERJ 的 `entry` 为 `bin/xerj`（Windows 为 `bin/xerj.exe`），`platforms` 只列该包对应的平台。`files` 覆盖所有有效载荷，包括许可证，但不包含清单自身。路径是相对 ZIP 根目录的斜杠路径，不允许越界或符号链接。

XERJ 使用 `Apache-2.0`，ZIP 内 `licenses/` 保留上游许可证文件。

## 本地打包

在仓库根目录运行，仅依赖 Go 标准库：

```bash
go run scripts/package-plugins.go --version v0.1.0 --out dist/plugins
```

还可用 `--root` 指定源码目录。

完整打包在 CI 中下载六个平台的固定上游压缩包，使用 Go AST 读取 `cmd/hoshi/xerj_assets.go` 中现有的六个 SHA-256 pin，并确认版本仍为 `1.0.0-rc.105`。这些 pin 对应上游压缩包而非解压后的程序。只有压缩包校验通过后才提取程序和许可证；随后为最终插件文件重新计算大小与哈希。任何平台缺少程序、许可证或校验失败都会中止发布。无须在 CI 中运行跨平台 XERJ，也不会将下载产物写入源码树。

工作流分别检查六个主程序和六个插件包，再一起生成 `SHA256SUMS` 并上传到同一 Release。ZIP 文件顺序、权限和时间戳固定，在输入及版本相同的条件下可重复生成。
