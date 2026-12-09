# API 仕様：完了通知の送り先（通知先）

[API 仕様](endpoints.md) の続き。§5.10 `notify_add`・`notify_list`・`notify_remove` と、`dispatch_task` の `notify_id`（Issue #195。FR-STATE-17）。改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール（続き）

### 5.10 通知先（`notify_add`・`notify_list`・`notify_remove`）

完了通知（webhook。FR-STATE）を、依頼した子（ボット）へ直接返すための送り先のマスター。SQLite（`~/.local/share/swarm-console/swarm-console.db`。権限 0600）に持つ。登録・一覧・削除は MCP のツール（`/ops` だけ。`ops` スコープ）とサーバーの CLI（`swarm-console notify add <名前> --url <URL>`・`notify list`・`notify remove <ID>`。`--config` で設定を指す）の両方でできる。サーバーと CLI は同じファイルを開き、サーバーを止めずに、次の送信から効く。

| ツール | 引数 | 返すもの |
|--------|------|----------|
| `notify_add` | `name`（1〜64 字。前後の空白・制御文字なし。重複不可）・`url`（`https://…`。`http` はループバック（127.0.0.0/8・::1）と `localhost` だけ。ユーザー名・パスワードは不可。`[webhook] url` と同じ検査） | `{"ok":true,"id":"nd_…","name":…,"origin":"https://host[:port]","created_at":…}` |
| `notify_list` | なし | `{"destinations":[{"id","name","origin","created_at"}]}`（登録順） |
| `notify_remove` | `id`（`nd_` ＋ 16 桁の小文字 hex） | `{"ok":true,"removed":true,"id":…}` |

- **URL は返さない**。応答・CLI の出力・ログ・台帳には、URL のパス・クエリ（トークンが入りうる）を出さない。`origin`（`scheme://host[:port]`）だけ見える。
- エラー：名前・URL の誤りと名前の重複は `invalid_args`（`details.field` は `name`・`url`。重複は `details.reason: "duplicate"`）、`id` の形の誤りは `invalid_args`（`field: id`）、無い `id` は `not_found`（`field: id`）。
- 送り先には URL だけを持つ。署名（`X-Swarm-Console-Signature`）・`Authorization` は付けない（`[webhook]` の鍵・トークンを別の受け手へ渡さない）。再送の設定（`max_attempts`・`retry_interval`・`timeout`）は `[webhook]` のものを使う。
- 消した送り先を指す、まだ送っていない通知は、デフォルトの送り先へは回さず、送らずに諦める（ログに `reason: "destination_not_found"`。URL は出さない）。

### 5.11 `dispatch_task` の `notify_id`

`dispatch_task` は任意の `notify_id`（`notify_add` の `id`）を取る。依頼は ID だけを指し、URL はマスターにだけある。

- **`notify_id` なし**（省略・`null`・`""`）：今までどおり、デフォルトの送り先（`[webhook]`・`[webhook.sessions."<名>"]`）に届く。
- **`notify_id` あり**：その依頼の `queue.started`・`queue.failed`・自動クローズの判定の `pane.idle_report`（§5.9）・自動クローズの対象にならない依頼（`autoclose: false`）の `pane.idle_report` は、その送り先**だけ**に届く。デフォルトの送り先には送らない。`[webhook]` が無くても届く。
- マスターに無い `notify_id` は `not_found`（`field: notify_id`）、形の誤りは `invalid_args`（`field: notify_id`）。何も送らず、キューにも入れない。
- **依頼につながらない通知**（手で流した `dispatch` の作業の `pane.idle_report`・`pane.asking`）は、`notify_id` があるペインでも、デフォルトの送り先に届く。
- **ペインを使い回しても、前の依頼の通知先は残らない**。指示文を送ったペインのメモ（サーバーだけが書く `notify_to`。`note_set` では書けない）に、その依頼の `notify_id` を入れる（なければ消す）。`dispatch`（手で流す）が指示文を送ったときも消す。受理を確かめられなかった（`accepted: false`）送信でも、送ったなら入れ替わる。
- `queue_list`・`queue_get`・本文（payload）には `notify_id` を載せない。順番待ちの依頼は `queue.json` に ID を保存し、再起動後も同じ送り先に届く。
