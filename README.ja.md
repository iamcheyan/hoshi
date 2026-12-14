<div align="center">

<h1>hoshi</h1>

<strong>クロスプラットフォーム ターミナル AI チャットツール</strong>

Linux · macOS · Windows

[![Release](https://img.shields.io/github/v/release/iamcheyan/hoshi)](https://github.com/iamcheyan/hoshi/releases)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/License-MIT-blue)](LICENSE)

[インストール](#インストール) · [クイックスタート](#クイックスタート) · [機能](#機能) · [コマンド](#コマンド) · [ドキュメント](#ドキュメント)

</div>

起動すると即座に入力欄に入り、Markdown をストリーミングレンダリングし、ステータスバーに使用量とコストをリアルタイム表示。
AWS Bedrock · OpenAI 互換 API（ローカル Ollama 含む）· Anthropic ネイティブプロトコル · Intel NPU ローカル推論に対応。

## インストール

```bash
# GitHub Releases からダウンロード（プラットフォームに応じて変更）
asset=hoshi-linux-amd64
awk -v f="$asset" '$2 == f { print }' SHA256SUMS | sha256sum --check - &&
  install -D -m 755 "$asset" "$HOME/.local/bin/hoshi"
hoshi --version
```

```bash
# ソースからビルド
git clone -b main https://github.com/iamcheyan/hoshi.git
cd hoshi && go test ./... && go build -o ./dist/hoshi ./cmd/hoshi
```

## クイックスタート

```bash
# AWS Bedrock（デフォルトバックエンド）
aws sso login --profile work-sso
hoshi --profile work-sso --region us-east-1 --model amazon.nova-lite-v1:0

# OpenAI 互換 / Ollama
hoshi --provider openai --model qwen2.5:1.5b

# 単発質問
hoshi -p "このログを説明して" < input.log

# ファイル添付
hoshi --name "読書ノート" @notes.md "第3章を要約して"
```

初回起動時にモデルが未設定の場合、対話式選択メニューが表示されます。
チャット内で `/model` と入力すればいつでも切り替え可能。

## 機能

| | |
|---|---|
| **ツールモード** | `chat`（チャットのみ）· `readonly`（デフォルト: ls / find / grep / read）· `full`（+ write / edit / shell） |
| **コスト追跡** | トークン単位課金、キャッシュヒット率、コンテキスト占有率、累計金額 |
| **ストリーミング Markdown** | 生成しながら整形、履歴は元のフォーマットを保持 |
| **閲覧モード** | NORMAL で Vim スタイルの会話閲覧（`h/j/k/l`、`g/G`） |
| **タスクキュー** | 生成中も入力を継続でき、キュー内のメッセージはツール境界で自動挿入（割り込み / 後続のタイミング） |
| **プラグインシステム** | JSON manifest、`xerj` を提供 |
| **セッション永続化** | Pi v3 JSONL、ブランチ・fork・`/history` 検索と復元 |
| **Web チャット** | `Space w` または `/web start` でローカルのバックグラウンドサービスを起動。`/web status` でアドレスを確認し、`/web stop` で停止。全ワークスペースの会話を一覧に表示し、開くと所属ディレクトリを確認できます。ツールは使用しません。 |
| **プロバイダー自動検出** | 環境変数の API Key を自動認識、モデルリストを並行取得 |
| **Web 検索** | Tavily · Brave · SearXNG |
| **ECO モード** | `/eco` でローカル小モデルに適応型コンテキスト圧縮 |
| **自動アップデート** | `hoshi update` または `/update`、SHA-256 検証 |

### キー操作

| キー | 動作 |
|------|------|
| `Esc` | INSERT から NORMAL に戻る、またはポップアップを閉じる；生成を中断しない |
| `Ctrl+C` | 生成を中断；空の入力欄で2回押すと終了 |
| `Enter` | 送信；生成中はキューに追加 |
| `/` · `@ファイル` | コマンド補全 · ローカルファイル添付（テキスト / PNG / JPEG、≤ 16 MiB） |

## コマンド

| コマンド | 説明 |
|----------|------|
| `/model` | モデルの選択・ダウンロード（Ollama 自動検出対応） |
| `/think on\|off\|auto` | 推論モード（デフォルト off） |
| `/style brief\|normal\|detailed` | 回答スタイル（`chat-only` は `--style` 経由のみ） |
| `/harness chat\|readonly\|full` | ツール権限 |
| `/queue` | キューメッセージの管理（`steer` / `later` / `drop` / `clear`） |
| `/session` · `/history` | セッション情報 · 会話の検索と復元 |
| `/new` · `/fork` · `/tree` | 新規セッション · ブランチ · ブランチ切替 |
| `/compact` | コンテキスト要約圧縮 |
| `/tokens` · `/changes` | トークン使用量 · 今ターンファイル変更 |
| `/index` | ワークスペース検索（XERJ） |
| `/eco on\|off\|status` | ローカルモデル ECO モード |
| `/export` · `/update` · `/lang` · `/theme` | エクスポート · アップデート · 言語 · テーマ |

## プロバイダー

| 種別 | バックエンド |
|------|-------------|
| **デフォルト** | AWS Bedrock（SSO / Profile / IAM） |
| **OpenAI 互換** | Anthropic · OpenAI · Gemini · DeepSeek · OpenRouter · Groq · Mistral · xAI · Moonshot · Together · Fireworks · Cerebras · NVIDIA · SiliconFlow · DashScope · Z.AI · Ollama |
| **ローカル推論** | Intel NPU（OpenVINO GenAI） |

環境変数で自動認識（例: `ANTHROPIC_API_KEY`、`OPENAI_API_KEY`）。
詳細は **[設定ドキュメント](docs/configuration.md)** を参照。

## 設定

| パス | フォーマット | 用途 |
|------|-------------|------|
| `~/.config/hoshi/config.toml` | TOML | ユーザー設定 |
| `~/.pi/agent/settings.json` | JSON | Pi 互換設定 |
| `.pi/settings.json` | JSON | プロジェクト設定 |
| `~/.local/state/hoshi/runtime-preferences.json` | JSON | ランタイム設定（自動保存） |

サンプル: [config.example.toml](config.example.toml) · [settings.example.json](settings.example.json)

## リリース

`main` へのプッシュ → テスト → 6 プラットフォームバイナリ + プラグインパッケージのビルド → Release 自動作成。
手動 `workflow_dispatch` で bump タイプの選択も可能。

## ドキュメント

| ドキュメント | 内容 |
|-------------|------|
| [設定リファレンス](docs/configuration.md) | 全設定項目の説明 |
| [ツールモード](docs/harness.md) | セキュリティ境界と権限 |
| [プラグインシステム](docs/plugins.md) | インストール・パッケージ・管理 |
| [ターミナル交互](docs/terminal-interaction.md) | 交互仕様とタスクキュー |
| [ツール活動表示](docs/tool-activity-design.md) | 出力と展開ルール |
| [セッション互換性](docs/session-compatibility.md) | Pi JSONL 互換 |
| [カラーテーマ](docs/theme.md) | テーマ一覧 |

---

<div align="center">

[English](README.en.md) · [日本語](README.ja.md) · [中文](README.md)

</div>