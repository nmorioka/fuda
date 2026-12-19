# fuda（札）

AIエージェントと人間が協調して作業するための、単一バイナリ（macOS / Windows / Linux）で動作するローカル常駐カンバン＆サンドボックスストレージツールです。

## 主な機能

- **カンバン管理 (`todo` / `progress` / `review` / `done`)**
  - タスクの作成・編集・ドラッグ＆ドロップ移動・削除・コメント投稿。
  - すべての変更を操作主体（人間 / AIエージェント）ごとにSQLiteの監査ログへ自動記録。
- **複数ボード＆ボード別サンドボックスストレージ (`os.Root`)**
  - プロジェクト単位で複数のカンバンボードを作成・切り替え可能。
  - 各ボードごとに独立したストレージフォルダ（`data/default/storage/<board_id>/`）を Go 1.24+ 標準の `os.Root` でOSレベル隔離し、パストラバーサルやボード横断のシンボリックリンク脱出を防止。
  - ワークスペース全体の総容量クォータチェック、および画像・PDFのタスク添付（D&D・スクショ貼付・ストリーミングプレビュー）に対応。
- **スコープ＆ボード限定付きMCPサーバー (`github.com/mark3labs/mcp-go`)**
  - Streamable HTTP (`/mcp`) および SSE (`/mcp/sse`) トランスポート対応。
  - Bearerトークンごとにスコープ（`kanban:read`, `kanban:write`, `storage:read`, `storage:write`）および許可ボード（`boards` / `--boards`）を制限可能。単一ボード限定トークンは `board_id` 省略時に自動でそのボードを対象にします。
  - 公開ツール: `kanban_list_boards`, `kanban_create_board`, `kanban_list_tasks`, `kanban_get_task`, `kanban_create_task`, `kanban_update_task`, `kanban_move_task`, `kanban_add_comment`, `storage_list_files`, `storage_read_file`, `storage_write_file`, `storage_delete_file`。
- **リアルタイムWeb UI (React + Tailwind CSS + `go:embed`)**
  - SSE (`/api/events`) によりAIエージェントの操作をブラウザへリアルタイム反映＆トースト通知。
  - フロントエンドビルド成果物をGoバイナリへ埋め込み、単一バイナリで配信。

## クイックスタート

### ビルドと起動

```bash
# フロントエンドのビルド + 単一バイナリ作成（CGO不要）
make build

# 起動（トークン未指定時は起動時に開発用トークンを自動生成して表示）
./fuda

# トークンとスコープを明示して起動
./fuda --token my-secret-token --agent-name claude-agent --scopes kanban:read,kanban:write,storage:read,storage:write --quota-mb 200

# 設定ファイルで複数トークンを管理する場合
cp config.example.json config.json
./fuda --config config.json
```

起動後、ブラウザで `http://127.0.0.1:8080` を開くとWeb UIが利用できます。

### MCPクライアント接続例

```json
{
  "mcpServers": {
    "fuda": {
      "type": "http",
      "url": "http://127.0.0.1:8080/mcp",
      "headers": {
        "Authorization": "Bearer <YOUR_API_TOKEN>"
      }
    }
  }
}
```

## クロスコンパイル（CGO不要）

```bash
make dist
```

`dist/` 配下に macOS (arm64/amd64), Linux (amd64/arm64), Windows (amd64) 向けの単一バイナリが生成されます。

## 将来のマルチテナント・クラウド移行への設計考慮

- データ配置を `data/<tenant_id>/workspace.db` と `data/<tenant_id>/storage/`（現在は `default` 固定）に分離。
- 認証ミドルウェアで `tenant_id` と許可スコープを `context.Context` へ注入し、MCPツール引数に `tenant_id` を露出しない設計。
- 永続化・ストレージ・イベント配信をインターフェース化（`domain.KanbanRepository`, `domain.AuditRepository`, `domain.StorageBackend`, `domain.EventBus`）し、将来の PostgreSQL / GCS・S3 / Pub/Sub 差し替えに対応。
