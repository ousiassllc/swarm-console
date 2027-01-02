# API 仕様：完了通知の送り先（通知先）

[API 仕様](endpoints.md) の続き。§5.10 `notify_add`・`notify_list`・`notify_remove`・`notify_set_secret` と、`dispatch_task` の `notify_id`（Issue #195・#197・#198・#262。FR-STATE-17〜20）。改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール（続き）

### 5.10 通知先（`notify_add`・`notify_list`・`notify_remove`・`notify_set_secret`）

完了通知（webhook。FR-STATE）を、依頼した子（ボット）へ直接返すための送り先のマスター。SQLite（`~/.local/share/swarm-console/swarm-console.db`。権限 0600）に持つ。登録・一覧・削除・署名の鍵とトークンの登録・更新は MCP のツール（`/ops` だけ。`ops` スコープ。`/report` の `tools/list` には出ず、呼べない）とサーバーの CLI（`swarm-console notify add <名前> --url <URL> [--secret-file <ファイル>]`・`notify list`・`notify remove <ID>`・`notify secret <ID> --secret-file <ファイル>|--clear`。`--config` で設定を指す）の両方でできる（トークンの登録・更新は MCP のツールだけ）。サーバーと CLI は同じファイルを開き、サーバーを止めずに、次の送信から効く。

| ツール | 引数 | 返すもの |
|--------|------|----------|
| `notify_add` | `name`（1〜64 字。前後の空白・制御文字なし。重複不可）・`url`（`https://…`。`http` はループバック（127.0.0.0/8・::1）と `localhost` だけ。ユーザー名・パスワードは不可。`[webhook] url` と同じ検査）・`secret`（任意。署名の鍵。改行・制御文字なし。`[webhook] secret` と同じ検査。省略・空は署名なし）・`token`（任意。`Authorization` ヘッダーのトークン。改行・制御文字なし。`[webhook] token` と同じ検査。省略・空はヘッダーなし） | `{"ok":true,"id":"nd_…","name":…,"origin":"https://host[:port]","has_secret":…,"has_token":…,"created_at":…}` |
| `notify_list` | なし | `{"destinations":[{"id","name","origin","has_secret","has_token","created_at"}]}`（登録順） |
| `notify_set_secret` | `id`・`secret`（署名の鍵。任意）・`token`（トークン。任意）。`secret`・`token` は 1 つ以上が必須。渡した方だけを書き換え（省略・`null` は変えない）、空文字で消す | `{"ok":true,"id":…,"has_secret":…,"has_token":…}` |
| `notify_remove` | `id`（`nd_` ＋ 16 桁の小文字 hex） | `{"ok":true,"removed":true,"id":…}` |

- **URL は返さない**。応答・CLI の出力・ログ・台帳には、URL のパス・クエリ（トークンが入りうる）を出さない。`origin`（`scheme://host[:port]`）だけ見える。
- エラー：名前・URL・secret・token の誤りと名前の重複は `invalid_args`（`details.field` は `name`・`url`・`secret`・`token`。`notify_set_secret` に `secret` も `token` も無ければ `field: secret`。重複は `details.reason: "duplicate"`。値は含めない）、`id` の形の誤りは `invalid_args`（`field: id`）、無い `id` は `not_found`（`field: id`）。
- **署名の鍵（secret。Issue #197）**：送り先ごとに持てる。鍵がある送り先への通知には、`[webhook] secret` と同じ形で `X-Swarm-Console-Signature: sha256=<本文の HMAC-SHA256（hex）>` を付ける（受け手は本文と鍵から同じ値を作って突き合わせる）。鍵が無い送り先は、`[webhook]` で secret が未設定のときと同じく署名なしで送る（`[webhook]` の鍵は使わない）。登録・更新・消去は次の送信から効く（サーバーを止めない）。
- **トークン（token。Issue #262）**：送り先ごとに持てる。トークンがある送り先への通知には、`[webhook] token` と同じ形で `Authorization: Bearer <token>` を付ける。トークンが無い送り先には `Authorization` を付けない（`[webhook]` のトークンを別の受け手へ渡さない）。署名の鍵とは独立で、片方だけでも両方でも持てる。登録・更新・消去は MCP のツール（`notify_add`・`notify_set_secret`）だけで、次の送信から効く（CLI の `notify secret` はトークンを変えない）。
- **鍵とトークンは書き込み専用**。`notify_add`・`notify_list`・`notify_set_secret` の応答・CLI の出力・ログ・台帳・エラー文に値は出ず、設定済みかどうか（`has_secret`・`has_token`。CLI の一覧は署名の有無の「署名あり」「署名なし」だけ）が見える。CLI では鍵の値を引数に書かず（ps・履歴に残るため）、1 行のファイルで渡す（`--secret-file`。末尾の改行は落とす。空のファイルは断る。消すときは `notify secret <ID> --clear`）。再送の設定（`max_attempts`・`retry_interval`・`timeout`）は `[webhook]` のものを使う。
- 消した送り先を指す、まだ送っていない通知は、デフォルトの送り先へは回さず、送らずに諦める（ログに `reason: "destination_not_found"`。URL は出さない）。

### 5.11 `dispatch_task` の `notify_id`

`dispatch_task` は任意の `notify_id`（`notify_add` の `id`）を取る。依頼は ID だけを指し、URL はマスターにだけある。

- **届け先の優先順**（Issue #198）：依頼で指定した `notify_id` → 呼び出しのトークンに決めた通知先 → デフォルト（`[webhook]`）。受付のときに決まり、順番待ちの依頼もその ID を持つ（あとでトークンの通知先を変えても変わらない）。
- **トークンの通知先**：サーバーの CLI で決める（`token add <名前> --scope … --notify-id <ID>`・`token set-notify <名前> <ID>`・`token set-notify <名前> --clear`。`tokens.toml` の `notify_id`。[ER §3](../architecture/er-runtime.md#3-tokenstoml)）。MCP のツールは無い。CLI はマスターに無い ID を断り、何も書かない。変更は次のリクエストから効く（再起動なし）。
- **トークンの通知先がマスターから消えている**（`notify_remove`）とき、`notify_id` なしの依頼は断らずデフォルトの送り先にし、サーバーに警告ログを残す。受付後に消えた場合は、依頼で指定した ID と同じ扱い（デフォルトへは回さない。§5.10）。
- **`notify_id` なし**（省略・`null`・`""`）でトークンに通知先も無いとき：デフォルトの送り先（`[webhook]`・`[webhook.sessions."<名>"]`）に届く。
- **通知先がある**（依頼の指定かトークンの通知先）：その依頼の `queue.started`・`queue.failed`・自動クローズの判定の `pane.idle_report`（§5.9）・自動クローズの対象にならない依頼（`autoclose: false`）の `pane.idle_report` は、その送り先**だけ**に届く。デフォルトの送り先には送らない。`[webhook]` が無くても届く。
- マスターに無い `notify_id` は `not_found`（`field: notify_id`）、形の誤りは `invalid_args`（`field: notify_id`）。何も送らず、キューにも入れない。
- **依頼につながらない通知**（手で流した `dispatch` の作業の `pane.idle_report`・`pane.asking`）は、`notify_id` があるペインでも、デフォルトの送り先に届く。
- **ペインを使い回しても、前の依頼の通知先は残らない**。指示文を送ったペインのメモ（サーバーだけが書く `notify_to`。`note_set` では書けない）に、その依頼の通知先 ID を入れる（なければ消す）。`dispatch`（手で流す）が指示文を送ったときも消す。受理を確かめられなかった（`accepted: false`）送信でも、送ったなら入れ替わる。
- `queue_list`・`queue_get`・本文（payload）には `notify_id` を載せない。順番待ちの依頼は `queue.json` に ID を保存し、再起動後も同じ送り先に届く。
- `dispatch_task` の `note.from`（誰が頼んだか。ペインのメモと `queue_get`・`queue_list` に残る。Issue #253）は通知の送り先ではない。サーバーはそこへ何も届けず、呼び出し元が自分の完了の中継で読む。
