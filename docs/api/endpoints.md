# API 仕様

Nefos Hub（リポジトリ・バイナリ名は swarm-console）は MCP（Streamable HTTP、JSON-RPC）サーバー。このドキュメントは窓口・認証・エラー・全ツール・prompts・resources の入出力を定める。振る舞いの要件は [機能要件](../requirements/functional.md)、データ構造は [ER / データモデル](../architecture/er.md) を参照する。

この文書は 1 ファイル 300 行の上限（Linterly）のため、次のファイルに分けている。節番号は分割前の通し番号のまま、どのファイルでも同じ番号で引く。

- [API 仕様（本書）](endpoints.md)：§1 接続、§2 認証、§3 エラー、§4 共通の決まり
- [API 仕様：ペインを見る・操作する](endpoints-pane.md)：§5 ツール：§5.1 見る、§5.2 操作する（`ask_card`・`ask_pick`・`send_text` 以外）
- [API 仕様：質問カードを読む・答える](endpoints-ask.md)：§5 ツール：§5.1 見る のうち `ask_card`、§5.2 操作する のうち `ask_pick`
- [API 仕様：ツール呼び出し](endpoints-toolcalls.md)：§5.1 のうち `pane_tool_calls`・`pane_tool_output`（Issue #227）
- [API 仕様：ペインへテキストを送る](endpoints-send.md)：§5 ツール：§5.2 操作する のうち `send_text`
- [API 仕様：サーバーの状態・メモ](endpoints-state.md)：§5 ツール：§5.3 サーバーの状態、§5.4 メモ
- [API 仕様：レポート・指示・prompts・上限](endpoints-report.md)：§5 ツール：§5.5 `report`、§5.6 `dispatch`、§6 prompts と resources、§7 上限一覧
- [API 仕様：dispatch_task](endpoints-task.md)：§5 ツール：§5.7 `dispatch_task`
- [API 仕様：順番待ちのツール](endpoints-queue.md)：§5.7 のうち、スイープの待ち・`plugin_dir`・`queue_list`・`queue_get`・`queue_move_front`・`sweep_status`・`queue_cancel`・順番待ちの自動消化・イベント・保存
- [API 仕様：自動クローズ](endpoints-autoclose.md)：§5 ツール：§5.8 自動クローズ・§5.9 閉じたあとの `pane.idle_report`
- [API 仕様：通知先](endpoints-notify.md)：§5 ツール：§5.10 `notify_add`・`notify_list`・`notify_remove`・`notify_set_secret`、§5.11 `dispatch_task` の `notify_id`

## 1. 接続

| 項目 | 内容 |
|------|------|
| プロトコル | MCP（Streamable HTTP、JSON-RPC 2.0）。`initialize`・`tools/list`・`tools/call`・`prompts/list`・`prompts/get`・`resources/list`・`resources/templates/list`・`resources/read` |
| 待ち受け | `config.toml` の `listen_addr`（tailnet IP:48120。tailnet の IP で 48120 以外のポートは起動拒否。テスト用のループバックはどのポートでも可）。`0.0.0.0` では待ち受けない |
| 窓口 | `POST /report`（見るだけ）、`POST /ops`（見る＋操作）。他のパスは 404 |
| ヘッダー | `Content-Type: application/json`、`Accept: application/json, text/event-stream`、`Authorization: Bearer <トークン>` |
| メソッド | `POST` のみ。`GET`・`DELETE` は 405（ステートレス運用。P-02） |
| 本文上限 | 256 KiB。超えたら 413 |
| 文字コード | UTF-8 |

### 1.1 窓口ごとに使えるもの

| 窓口 | ツール | prompts | resources |
|------|--------|---------|-----------|
| `/report` | `report`・`sessions_list`・`panes_status`・`pane_tail`・`ask_card`・`report_read`・`host_status`・`agent_auth_status`・`note_get`・`note_history`・`queue_list`・`queue_get`・`sweep_status`・`pane_tool_calls`・`pane_tool_output`（15） | `report` | 全部（読み取りのみ） |
| `/ops` | 上の 15 ＋ `ask_pick`・`send_text`・`send_escape`・`pane_start`・`pane_close`・`pane_reserve`・`dispatch`・`dispatch_task`・`queue_cancel`・`queue_move_front`・`notify_add`・`notify_list`・`notify_remove`・`notify_set_secret`・`note_set`・`note_log`・`file_get`・`dir_list`（計 33） | `report`・`dispatch` | 全部 |

`/report` の `tools/list` には操作のツール（`/ops` だけの 18 個。`pane_reserve`・`dispatch_task`・`queue_cancel`・`queue_move_front`・`notify_*`・`file_get`・`dir_list` を含む）は載らない。`tools/call` で呼んでも `-32601`（Method not found）相当の `unknown_tool` で拒否する。`file_get`・`dir_list` は `ops` スコープのトークンでも `/report` では呼べない（`/ops` で呼ぶ）。

### 1.2 curl からの呼び出し例

```sh
# sc.sh <tool> '<json>'（既定は /ops。SOCKS5 localhost:<port> 経由の curl）
sc.sh panes_status '{}'
sc.sh ask_pick '{"pane":"T2","n":1}'
```

```sh
# 実体（トークンは環境変数 SWARM_CONSOLE_TOKEN。ログに出さない）
curl --socks5-hostname localhost:<port> -sS "http://<tailnet-ip>:48120/ops" \
  -H "Authorization: Bearer $SWARM_CONSOLE_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"panes_status","arguments":{}}}'
```

## 2. 認証

```mermaid
sequenceDiagram
    participant C as クライアント
    participant S as Nefos Hub

    C->>S: POST /ops（Authorization なし）
    S-->>C: 401 {"error":{"code":"unauthorized"}}
    C->>S: POST /ops（Bearer: report スコープのトークン）
    S-->>C: 403 {"error":{"code":"forbidden_scope"}}
    C->>S: POST /report（Bearer: report スコープのトークン）
    S-->>C: 200 JSON-RPC 応答
    C->>S: POST /ops（Bearer: ops スコープのトークン）
    S-->>C: 200 JSON-RPC 応答
```

| 状況 | HTTP | `error.code` |
|------|------|-------------|
| `Authorization` なし／`Bearer` でない／トークン不一致／失効済み | 401（`WWW-Authenticate: Bearer`） | `unauthorized` |
| `report` スコープのトークンで `/ops` | 403 | `forbidden_scope` |
| `ops` スコープのトークンで `/report` | 通る（P-03） | — |
| 未知のパス | 404 | `not_found` |
| `POST` 以外 | 405 | `method_not_allowed` |
| 本文が 256 KiB 超 | 413 | `payload_too_large` |
| 本文を読み取れない（上限超過以外の読み取りの失敗） | 400 | `invalid_args` |

トークンの比較は定数時間。「トークンがない」「違う」「失効済み」で応答を変えない。トークンは `swarm-console token add <名前> --scope ops|report`（サーバー上）で発行し、`token revoke <名前>` で無効にする。依頼の完了通知の送り先をトークンに決めるには `token add --notify-id <ID>`・`token set-notify <名前> <ID>|--clear`（[通知先 §5.11](endpoints-notify.md#511-dispatch_task-の-notify_id)）。

トークンには、触れる tmux セッション（許可セッション）を付けられる：`token add <名前> --scope ops|report [--sessions 0,1]`（`--sessions` を省略すると `config.toml` の `sessions` 全部）。許可の検査は上の HTTP の 401・403 とは別に、ツール層が `session` を取るツールごとに行う（§4.1）。許可セッションを変えるには `token revoke` してから `token add --sessions` で発行し直す。

swarm-viewer 向けの接続文字列は `swarm-console pair [--scope report|ops] [--sessions 0,1] [--name <表示名>]` で出す（FR-PAIR）。`--scope`（既定 `report`。それ以外の値は使い方の誤りで、トークンを発行しない）のトークンを自動の名前で 1 つ発行する。名前は `report` が `viewer-<ホスト名>-<yyyymmdd>`、`ops` が `viewer-ops-<ホスト名>-<yyyymmdd>`（どちらも重なれば `-2`・`-3`…）。`swarm-viewer://pair?v=1&url=<URLエンコード>&token=<TOKEN>[&name=<表示名>][&sessions=0%2C1]` を標準出力に 1 行だけ出す（形式は `--scope` によらず `v=1` のまま）。`url` は `listen_addr` の tailnet の IP・ポート 48120・窓口の path（`report` なら `/report`、`ops` なら `/ops`）から作る（決められなければトークンを発行せず終了）。viewer は `url` の path で `report`／`ops` を見分ける。全体は 4,096 バイト以内で、同じパラメータは 1 回だけ。平文のトークンが標準出力に入るので、履歴・ログ・チャットに貼らず、使い回さず、なくしたら `token revoke` して `pair` をやり直す。`--scope ops` のトークンはペインへの送信・中断・起動・終了ができるので、標準エラーに強い警告（スマホをなくしたらすぐ `token revoke` する・`--sessions` で絞ることを勧める）を出す（`--sessions` を付けたときも警告は出す）。発行済みのトークンは `swarm-console token list`（名前・scope・許可セッション・発行日時・失効日時。ハッシュと平文は出さない）で見られる。

`pair --qr` は、標準出力の接続文字列（1 行のまま）に加えて、同じ文字列の QR を標準エラーに出す（FR-PAIR-8。QR にもトークンが入るので撮影・共有しない。QR に入りきらない大きさならトークンを発行せずエラー）。

## 3. エラー

### 3.1 形式

HTTP レベルの失敗（400・401・403・404・405・413）と、ツールの失敗（`isError: true`）は同じ本文形式を使う。メッセージは日本語の固定文で、どのクライアントからでも同じになる。

```json
{"error": {"code": "invalid_state", "message": "このペインは作業中のため操作できません", "details": {"pane": "B4", "state": "working"}}}
```

- ツールの失敗は JSON-RPC の `result` に入れ、`isError: true`、`content[0].text` に上の JSON を入れる（JSON-RPC レベルの `error` は引数のスキーマ違反・未知のメソッドだけ）。
- **事前条件・権限の失敗**（何も送らなかった）は上のエラー。**送信したが期待した状態にならなかった**ときはエラーにせず、`ok: false` と現在の `state` を返す（例：`send_text` を貼ったが受理されなかった）。
- `details` は、拒否の理由が分かる最小限だけ（トークン・本文・メモの内容・秘密に見えた値は入れない）。

### 3.2 エラーコード

| コード | 意味 | 主に出るツール |
|--------|------|--------------|
| `unauthorized` | 認証なし・不一致・失効 | 全部（HTTP 401） |
| `forbidden_scope` | 窓口とスコープが合わない | 全部（HTTP 403） |
| `not_found` | HTTP では未知のパス（404）。ツールでは `file_get`・`dir_list` の `path` が許可リストの中にあるのに存在しない、`queue_get`・`queue_cancel`・`queue_move_front`・`sweep_status` の `queue_id` が無い、`notify_remove` の `id`・`dispatch_task` の `notify_id` が通知先のマスターに無い（または許可外のセッションの依頼）、`pane_tool_output` の `id` が記録に無い（`details.field` は `id`） | HTTP 404・`file_get`・`dir_list`・`queue_get`・`queue_cancel`・`queue_move_front`・`sweep_status`・`pane_tool_output` |
| `unknown_tool` | その窓口に出ていないツール | `/report` で操作系 |
| `invalid_args` | 引数の型・必須・未知のキー・値の範囲（`ask_pick` の `answers` の `ns` が空・重なる・複数選択でない質問に付いた、`n` が `ns`・`text` と一緒に付いた、を含む）。HTTP では本文を読み取れないとき（400。上限超過は 413 `payload_too_large`） | 全部・HTTP 400 |
| `pane_not_found` | `pane` を、決めたセッションの位置・ID に解決できない（別の許可外セッションのペインに当たるときは `session_forbidden`、許可内の別セッションなら `invalid_args`） | `pane` を取る全部 |
| `session_required` | `session` を省略できない（許可セッションがちょうど 1 つではない）。メッセージ `session を指定してください`。`details` は `{"allowed_count": <許可セッション数>}`（許可の一覧は出さない） | `session` を取る全部（§4.1） |
| `session_forbidden` | 許可されていないセッション（指定した `session`、または解決したペインのセッション）。メッセージ `このセッションは許可されていません`。`details` は `{"session": "<名前>"}` | `session` を取る全部（§4.1） |
| `unsupported_agent` | `unknown` のペインで、`pane_tail`・メモ系以外。`pane_tool_calls`・`pane_tool_output` は `omp` 以外のペイン（`claude`・`codex`・`unknown`）で（endpoints-toolcalls.md） | `ask_card`・`ask_pick`・`send_text`・`send_escape`・`dispatch`・`pane_close`・`pane_tool_calls`・`pane_tool_output` |
| `invalid_state` | ペインの状態が許可表に合わない（`details.state`）。`dispatch` は、`dispatch_task` が予約中（`starting`）・受理して作業中のペインも断る（`details.state` は `starting`・`working`。§5.7）。`queue_move_front` は `waiting` 以外の依頼（`starting`・`failed`・受理済みで作業中）を断る（`details.state`・あれば `details.pane`） | 操作系全部・`queue_move_front` |
| `not_asking` | 質問カードが出ていない | `ask_pick` |
| `option_out_of_range` | `n` が選択肢の範囲外 | `ask_pick` |
| `custom_not_allowed` | `text` を受け付けないカード | `ask_pick` |
| `cursor_mismatch` | カーソルが目的の位置に合わず中止（Enter は送っていない）。`details.reason` は `not_checked`（チェックが付かない）・`native_form`（tern の画面で質問が複数のフォームに `n` だけで答えた）・`question_mismatch`（`answers` で、画面の質問が答えようとしている質問と違う）・`form_ended`（`answers` で、次の質問が開かずに `Submit` やフォームの終わりになった）・`offscreen`（omp の html フォームの選択肢やカーソルが画面の外にあって確かめられない）・`at_submit`（カーソルが `Submit` の行にある質問が複数のフォームに `n`・`text` だけで答えた）など。`answers` のときは `details.question`（質問の番号）。途中で答えを戻したときは `details.restored`（戻せなければ `false` と `details.left`） | `ask_pick` |
| `confirm_required` | `confirm: true` がない | `send_escape` |
| `forbidden_control_char` | 貼り付け本文に許可しない制御文字 | `send_text`・`dispatch` |
| `text_too_long` | 8000 字超 | `send_text`・`dispatch` |
| `forbidden_path` | 許可外のフォルダ／ファイル | `pane_start`・`dispatch`・`send_text` |
| `no_free_pane` | `dispatch_task` に `wait: false` が付いていて、空きペイン（`shell`・`idle`）が無い。メッセージ `空きペインがありません（wait: false のため順番待ちに入れていません）`。キューに残さない | `dispatch_task` |
| `duplicate_request` | 同じ `repo`＋`skill`＋（`merge-closeout`・`pr-flow`・`resolve-conflicts` は `pr`、`pr-batch`・`merge-sweep` は `prs`、`issues` の無い `bug-fix-wt` と `impl` は `comment` の内容（各行の前後の空白と空行を除く SHA-256）、ほかは `issues`。`prs`・`issues` は順序なし）の依頼が、待ち中・`starting`・作業中・`failed`（7 日以内）にある。`details` は `queue_id`・`state`（`waiting`・`starting`・`failed`・作業中は `working`）・`pane`（`starting` と作業中のとき）。何も入れず送らない | `dispatch_task` |
| `file_unreadable` | `file` が読めない・UTF-8 でない | `send_text` |
| `path_forbidden` | `file_get`・`dir_list` の `path` が許可されていない（相対パス・`..` を含む・許可リストの外・秘密のファイル・`denied_paths`。ペインの `cwd` が `/` やホームそのものなら、その `cwd` の下は許可リストの外）。`details.reason` は `not_absolute`・`dotdot`・`outside_roots`・`secret`・`denied`・`unreadable`（`dir_list` だけ、ディレクトリでないときの `not_directory` も）。許可リストの外は存在の有無によらずこのコード。`dir_list` の許可リストは `allowed_roots` | `file_get`・`dir_list` |
| `unsupported_type` | `file_get` で取れる種類ではない。`details.reason` は `extension`（拡張子が png・jpg・jpeg・webp・gif・mp4 以外）・`content`（先頭バイトが拡張子の形式と合わない）・`not_regular`（ディレクトリ・FIFO・デバイスなど通常ファイルでない） | `file_get` |
| `too_large` | `file_get` のファイルが `file_get_max_bytes`（既定 20 MiB）を超える。`details.max` は上限（バイト） | `file_get` |
| `secret_detected` | 秘密に見える文字列（`details.field` に項目名だけ） | `note_set`・`note_log`・`dispatch` |
| `invalid_model` | `model` が文字種（`^[A-Za-z0-9._:/@-]+$`）か長さ（100 字）に合わない、または空文字（`details.field` は `model`） | `pane_start`・`dispatch` |
| `invalid_thinking` | `thinking` が空、許可リスト（`off`・`minimal`・`low`・`medium`・`high`・`xhigh`・`max`・`auto`）の外、または `claude` で `off`・`minimal`・`auto`（`details.field` は `thinking`） | `pane_start`・`dispatch` |
| `thinking_not_applicable` | そのエージェントに `thinking` の専用の起動旗が無い（今は `codex`。`details.field` は `thinking`）。キーは送らない | `pane_start`・`dispatch` |
| `start_options_not_applicable` | 起動済み（`idle`）のペインへの `dispatch` に `model` または `thinking` が付いた。メッセージ `すでに起動中のペインには model / thinking を指定できません`。キーもペーストも送らない | `dispatch` |
| `merge_profile_required` | 自由文の `dispatch` で、`profile` が `merge` 以外なのに `command` を空白で区切ったトークンのどれかが `/merge-closeout`（`task`・`extra_rules` の本文は見ない）。メッセージ `マージは profile=merge で頼んでね`。`details.field` は `command`。何も送らない（自動では `profile` を切り替えない。Issue #175） | `dispatch` |
| `manual_dispatch_forbidden` | `config.toml` の `[ops] manual_dispatch_clients` にないクライアントが `dispatch`（手動の投入）を呼んだ（Issue #180。P-132）。メッセージ `このクライアントは dispatch（手動の投入）を使えません。作業は dispatch_task で流してください`。`details` は `{"use": "dispatch_task"}`。引数の検証より前に断り、何も送らず、メモも書かない | `dispatch` |
| `busy_timeout` | 同じペインの前の操作が `lock_timeout` 内に終わらない | 操作系全部 |
| `exit_timeout` | `pane_close` の終了コマンドを送ったあと、`accept_timeout` と `start_timeout` の長いほう（既定 30 秒）の内にペインが `shell` へ戻らない（`details.state` は最後に見た状態。`cd ~` 以降は送っていない） | `pane_close` |
| `tmux_error` | tmux の呼び出しに失敗。`details.reason: "paste_menu_unconfirmed"` は、入力欄を片付ける前に貼り付けの確認メニューが無いと確かめられなかった（何も打っていない） | 全部 |
| `internal` | 想定外のエラー | 全部 |

## 4. 共通の決まり

| 項目 | 内容 |
|------|------|
| `pane` 引数 | 位置（`"T1"`・`"work:B2"`・`"w1.T2"`）または tmux ID（`"%0"`）。位置は大文字小文字を区別しない。決めた `session` の中だけで探す（§4.1） |
| `session` 引数 | 任意の string。`session` を取るツール（§4.1）の対象の tmux セッション。省略の意味は許可セッション数で決まる（§4.1） |
| 返り値 | `content[0].text` に JSON を 1 つ入れる（キー順は固定）。`report` の `markdown` 形式だけは markdown 本文 |
| 切り詰め | 長い文字列は上限（§7）で切り、切ったら同じオブジェクトに `"truncated": true` を付ける |
| 時刻 | RFC 3339（`+09:00` などサーバーのローカルオフセット付き） |
| 期間表示 | `42m`・`20s`・`1h05m` のように短く。`null` は不明 |
| 未知の引数キー | `invalid_args` で拒否（打ち間違いの検知） |
| 操作の返り値 | 基本形 `{"ok": bool, "state": "<状態>", ...}`。`ok: true` は「思った状態になった」ことを確かめたあと |

### 4.1 `session` 引数と許可セッション

許可セッションは、トークンの `allowed_sessions`（なければ全部）と `config.toml` の `sessions` の共通部分。`session`（string、任意）を取るツール：`panes_status`・`report`・`host_status`・`pane_tail`・`pane_tool_calls`・`pane_tool_output`・`ask_card`・`report_read`・`note_get`・`ask_pick`・`send_text`・`send_escape`・`pane_start`・`pane_close`・`pane_reserve`・`dispatch`・`dispatch_task`・`note_set`・`note_log`。`sessions_list`（`all` を取る。§5.3）・`note_history`・`agent_auth_status`・`file_get`・`dir_list`・`queue_list`・`queue_get`・`queue_cancel`・`queue_move_front`・`sweep_status` は取らない（`queue_*`・`sweep_status` は依頼の `session` が許可セッションに入るものだけを扱い、許可外の依頼は一覧に出ず `not_found` になる。§5.7）。

| `session` | 結果 |
|-----------|------|
| 指定、`sessions` にない名前 | `invalid_args`（`details.field` = `"session"`） |
| 指定、`sessions` にあるが許可外 | `session_forbidden`（`details.session` = 指定した名前） |
| 指定、許可内 | そのセッション（読み取りも操作も同じ） |
| 省略、許可がちょうど 1 つ | その 1 つ（引数なしで動く。単一セッション運用と同じ） |
| 省略、許可が 2 つ以上（または 0） | `session_required`（全セッションの合算は返さない） |

`pane` を取るツールは、決まったセッション S のペインだけを候補にする（別のセッションの `T1` は当たらない）。

- 当たる指定：tmux ID（`%12`）、S 内の位置（`T1`。接頭辞なし）、全体の名前（既定セッション以外は `1:T1`、`pane_names` の固定名）、`<S>:<S 内の位置>`。
- S の中に無く、tmux ID か全体の名前が別のセッションのペインに当たるとき：そのセッションが許可外なら `session_forbidden`（`details.session` はそのペインのセッション）、許可内で S と違うなら `invalid_args`（`details.field` = `"pane"`。`session` を合わせて指定し直す）。
- どのセッションにも当たらない、または許可内で解決できないときだけ `pane_not_found`。

1 つのセッションに絞った応答（`panes_status`・`report`・`pane_tail` と `note_get` の `pane`・`report` の `attention` の `pane`・`sessions_list` の `panes`）：

- 位置は S 内の位置（接頭辞なし。3 列×2 段なら `T1`〜`T3`・`B1`〜`B3`、4 列×2 段なら `T1`〜`T4`・`B1`〜`B4`。命名は FR-POS-2 のまま）。固定名はそのまま。`layout` も S のペインだけから計算し直す。
- `warnings` は S の分だけ（`layout_changed` は S の並び。`pane_unreadable` は S のペイン。`session_missing` は欠けているセッションごとに 1 件で、メッセージは `tmux セッションが見つかりません: <名前>`）。`tmux_unavailable` は全体の警告なので常に入る。
- 最終報告ファイル名だけはセッション内の位置ではなく全体の位置から付く（`report_read` の `path`・`dispatch` の `{report_path}`。既定セッションは `T1.md`、それ以外の `1:T1` は `1_T1.md`。ER §7）。別のセッションのファイルは衝突しない。

## 改訂履歴

| 版 | 日付 | 変更内容 | 変更理由 |
|----|------|---------|---------|
| 1.0 | 2026-10-31 | 新規作成 | 初版 |
| 1.1 | 2026-11-01 | `host_status` に `update`（新しい版の確認結果）を追加 | Issue #7 |
| 1.2 | 2026-11-01 | `host_status.update` に自己更新の状況 `apply`（`off`・`idle`・`probation`・`failed`・`blocked`）を追加 | Issue #7（自己更新で確定） |
| 1.3 | 2026-11-01 | 300 行超過ファイルを分割（§5 ツール以降を endpoints-pane.md・endpoints-state.md・endpoints-report.md へ移動）。内容の変更なし | Issue #3 |
| 1.4 | 2026-11-01 | `pane_close` の「`~` のプロンプトだけ」に枠付き複数行プロンプトを含むと明記（実装の取りこぼしを修正。判定の意味は変えない） | Issue #19 |
| 1.5 | 2026-11-01 | `report` の JSON に `host`（CPU・スワップ・ディスクの使用率）・`usage`・`omp`・`update`・`auth`、`kind` の `auth_expired`・`auth_expiring` を追加（`attention[]` のキー・型は変えない）。`host_status` に同じ値を追加 | Issue #21〜#25 |
| 1.6 | 2026-11-02 | `report` の `pane` 指定の JSON でも、ログインの要対応・`usage`・`omp`・`update`・`auth`・`host` は絞らず常に入れると明記（ペインの項目だけ絞る）。例の `used` を JSON の数値表記（`48`）にそろえた | Issue #21〜#25（実装時の確認） |
| 1.7 | 2026-11-02 | `pane_close` が終了コマンドのあと `shell` に戻るまで待つと明記し、エラーコード `exit_timeout` を追加（戻らなければ `cd ~` 以降は送らない） | Issue #30 |
| 1.8 | 2026-11-02 | `pane_close` の `exit_timeout` はエラーだけを返す（`ok`・`steps`・`note_archived` は返らない）、終了コマンドは送ってあり呼び直してよい、`shell` に戻ったかの判定は `panes_status` と同じで `/proc` に依ると明記 | Issue #30 |
| 1.9 | 2026-11-02 | `pane_close` の `shell` に戻ったかの判定は、`/proc` が読めないとき前面コマンドが shell なら戻ったとみなす（1.8 の「`/proc` に依る」を改めた） | Issue #35 |
| 1.10 | 2026-11-02 | endpoints-report.md：「足した値の形」で、`auth`・`attention[]` は `report` の JSON だけと明記し、`host_status` と共通なのは `cpu`・`swap`・`disk`（`report` では `host.` の下）・`usage`・`omp`・`update` と直した（1.5 の「`host_status` に同じ値を追加」の範囲を正した）。実装は変えない | Issue #61 |
| 1.11 | 2026-11-02 | endpoints-report.md：指示文の `{report_path}` の `<位置>` は `:`・`/`・`\` を `_` にする（er-config §7 への参照を足した）。実装は変えない | Issue #74・#75（Issue #69 の仕様書側の追記） |
| 1.12 | 2026-11-02 | §1：tailnet の IP の `listen_addr` は 48120 以外のポートを起動拒否（ループバックは任意のポート）。endpoints-pane.md：`panes_status`・`report`（json）の各ペインは、`activity` を 120 字で切ったときだけ `"truncated": true` を付ける（実装を仕様に合わせた） | Issue #72・#70 |
| 1.13 | 2026-11-02 | トークンごとの許可セッションと `session` 引数（§4.1）、エラー `session_required`・`session_forbidden`（§3.2）、`sessions_list` の追加（ツール数 /report 9→10、/ops 17→18）。`panes_status` の `session` 省略は全セッションではなく §4.1 の規則に変更（許可セッションが 2 つ以上のトークンには破壊的変更）。endpoints-pane.md・endpoints-state.md・endpoints-report.md も同じ | セッション分割運用（許可セッションの分離） |
| 1.14 | 2026-11-03 | `file_get`（`/ops` のみ。許可リスト内の画像・動画を base64 で返す）を追加（ツール数 /ops 18→19、/report は 10 のまま）。エラー `path_forbidden`・`unsupported_type`・`too_large`（§3.2。`not_found` は `file_get` の存在しないパスにも使う）。endpoints-pane.md §5.2・endpoints-report.md §7 も同じ | Issue #82 |
| 1.15 | 2026-11-04 | `file_get` の許可リスト：ペインの `cwd` が `/` やホームそのもの（実パス）のときは、その `cwd` を根に入れない。明示した `file_get_roots`・`report_dir` はそのまま許可。外した `cwd` の下は `path_forbidden`（endpoints-pane.md §5.2、§3.2） | Issue #82 |
| 1.16 | 2026-11-04 | `file_get`（endpoints-pane.md）：宛先が存在しないシンボリックリンク・循環は、宛先が外なら存在の有無によらず `outside_roots`（宛先が許可の中なら `not_found`）。先頭 12 バイトを先に読み、形式が違えば残りを読まず `unsupported_type`。同時実行は制限しないと明記。`/proc/self/fd` が読めないときは `internal`（Linux の `/proc` が必須）。監査ログの `size`：stat 後に肥大化して上限を超えたときは記録しない | Issue #82（PR #84 の独立レビューの指摘） |
| 1.17 | 2026-11-04 | §2：`swarm-console pair`（swarm-viewer の接続文字列を 1 行出す。`report` スコープのトークンを 1 つ発行）と `token list` を追記 | Issue #83 |
| 1.18 | 2026-11-05 | endpoints-report.md §5.5・endpoints-state.md §5.3：`host.mem`（`host_status` は `mem`。`available`・`total_gb`・`used_gb`・`used_percent`。`mem_free_gb`・`mem_total_gb` は残す）と、`usage` のアカウントごとの `reason`（`without_usage`・`no_email`・`null`）を追加。どちらも既存のキーを足すだけで、値は変えない | Issue #86・#87 |
| 1.19 | 2026-11-05 | endpoints-report.md §5.5：`host.mem` は `/proc/meminfo` を読めないときも `host` のほかの値（`load1` など）を残し、`available: false`・数値 `null`（`mem_free_gb` は 0。読み手は `mem.available` を見る。P-95） | Issue #86 |
| 1.20 | 2026-11-05 | endpoints-pane.md §5.1・endpoints-state.md §5.3・endpoints-report.md §5.5：`/proc/meminfo` を読めないときは `panes_status` の `host.mem_free_gb`、`host_status` の `mem_free_gb`・`mem_total_gb` も 0 になると明記（`report`・`host_status` の `mem.available` で見分ける。`panes_status` には印がない。P-95） | Issue #86 |
| 1.21 | 2026-11-08 | `dir_list`（`/ops` のみ。`pane_start` の `cwd` に選べるディレクトリを 1 階層ずつ返す読み取りツール）を追加（ツール数 /ops 19→20、/report は 10 のまま）。`path_forbidden`・`not_found` の対象に `dir_list` を追加（`not_directory` を追記。§3.2）。§2：`pair --scope report`・`pair --scope ops`（`ops` は `/ops` の接続文字列と強い警告。既定は従来どおり `report`）。endpoints-pane.md §5.2 も同じ | Issue #90 |
| 1.22 | 2026-11-09 | §2：`pair --qr`（同じ接続文字列の QR を標準エラーに出す。標準出力は変えない） | Issue #89 |
| 1.23 | 2026-11-16 | endpoints-pane.md `pane_close`：「`~` のプロンプトだけ」の枠付きプロンプトは、右端まで閉じたもの（tide の右の枠。行末が `╮` と `╯`）と記号 `❮` も含むと改めた（1.4 以降の「右端まで閉じた箱はプロンプトとみなさない」を、中身が出力・入力の箱だけに絞った） | Issue #97（#19 の再発） |
| 1.24 | 2026-11-17 | endpoints-pane.md `send_text`・endpoints-report.md `dispatch`：Enter から 2 秒たっても `idle` のままなら、期限（1 秒 + `accept_timeout`）の中で 2 秒おきに Enter を送り直す。送り直しても受理されなければ `ok: false` のまま | Issue #101 |
| 1.25 | 2026-11-17 | endpoints-pane.md `send_text`・endpoints-report.md `dispatch`：`dispatch` が omp を起動した直後（`started: true`）は、受理を待つ上限（Enter の送り直しを含む）を `accept_timeout` から `start_timeout`（既定 30 秒）に延ばす（決着は 1 秒 + `start_timeout` 以内。受理されなければ `ok: false` のまま）。Enter を送り直したら回数と経過時間をログに残す | Issue #103 |
| 1.26 | 2026-11-17 | endpoints-pane.md `pane_close`：`note_archived` は「この呼び出しでメモを履歴へ移したか」で、`ok: true` でも移すメモがなかったとき（メモのないペイン、すでに移っていた同じペインへの 2 回目以降の `pane_close`）と移すのに失敗したとき（ログに WARN）は `false` になると明記。実装は変えない（今の動きに仕様書を合わせた） | Issue #105 |
| 1.27 | 2026-11-19 | endpoints-pane.md `ask_pick`：omp v19 の質問フォームは選んだ Enter のあと `Submit` の行へ移るので、もう 1 回 Enter を送って確定する。複数選択は Space でチェックを付けてから Enter。質問が複数のフォームは、次の質問が開いたら `card_closed: false` ですぐ返す（`ask_card` は開いている質問だけを返す） | Issue #111 |
| 1.28 | 2026-11-20 | endpoints-pane.md `send_text`：`task`・`profile`・`extra_rules`（`dispatch` と同じ形に組み立てて貼る。見出しだけ「## 追加の指示（…）」。全文を `sent` に返す）と、作業中（`working`・`stalled`）のペインへ送ったときの `reaction`（`acted`・`ignored`・`unverified`）・`reaction_basis` を追加（会話の記録で判断。待つ上限は `start_timeout`〜`accept_timeout` の長いほう。`acted` なら `ok`・`accepted` は `true`）。`text`・`file` の使い方と `idle` のペインへの動きは変えない（decisions.md P-109） | Issue #120 |
| 1.29 | 2026-11-20 | endpoints-pane.md：`panes_status` の `title` は、omp が tern の画面（TSP）を出しているペインでは `""`。`pane_tail`・`ask_card` はその画面でも会話の記録から読む。`ask_pick` は tern の画面では質問 1 つの番号選択だけ（質問が 2 つ以上は `cursor_mismatch`、`text` は `custom_not_allowed`） | Issue #121 |
| 1.30 | 2026-11-21 | endpoints-pane.md `pane_start`・endpoints-report.md `dispatch`：任意の `model`・`thinking` を追加（起動コマンドの末尾に ` --model=<値>`、omp は ` --thinking=<値>`、claude は ` --effort=<値>`（`low`〜`max` だけ）。codex の `thinking` は不可）。応答に `model`・`thinking`・`start_command`、メモ・`panes_status`・`report`（json・markdown の列）に `model`・`thinking`。エラーコード `invalid_model`・`invalid_thinking`・`thinking_not_applicable`・`start_options_not_applicable` を追加（decisions.md P-115〜P-121）。endpoints-state.md `note_set`：`model`・`thinking` の検査。指定しない呼び出しの応答・golden は変えない | Issue #124 |
| 1.31 | 2026-11-28 | endpoints-pane.md が 300 行を超えたので、§5.2 の `send_text`（`task`・`reaction` の節を含む）を endpoints-send.md に分け、冒頭のファイル一覧を更新（endpoints-pane.md には移動先へのリンクを置く。節番号・`file_get`・`dir_list`・`pane_start` の節は動かさない）。内容の変更なし | Issue #160・#161 |
| 1.32 | 2026-11-28 | §2・§3.1・§3.2：本文を読み取れないとき（256 KiB 超以外の読み取りの失敗）は HTTP 400・`invalid_args` を返すと明記（HTTP レベルの失敗は 400・401・403・404・405・413。実装 `internal/server/handler.go` に仕様書を合わせた。実装は変えない） | Issue #165 |
| 1.33 | 2026-11-28 | endpoints-send.md `send_text`：`file` は開いた fd の実パス（Linux の `/proc/self/fd`）が検証したパスと違えば `forbidden_path`（`details.field=file`・`reason=outside_roots`）、`/proc/self/fd` を読めないときは `internal` で断ると明記（実装 `internal/safety/file.go`・`opened.go` に仕様書を合わせた。実装は変えない） | Issue #157・#171 |
| 1.34 | 2026-11-29 | §3.2：エラーコード `merge_profile_required` を追加。endpoints-report.md §5.6 `dispatch`：`profile` に `merge`（共通の条件を付けない組み込みの profile）を足し、`merge` 以外で `command` が `/merge-closeout` なら `merge_profile_required`、`send_text` は `profile: merge` を受けない（`invalid_args`）。endpoints-pane.md `report_read` と `pane.idle_report`：先頭の `## 要点` ブロックを読んだ `summary`（`ok`・`what_done`・`result`・`ask`・`next`・`truncated`）を追加（各値 1,000 字まで。読めなければ `{ok: false, error}`）。endpoints-report.md §7：`summary` の上限の行を追加 | Issue #175・#176 |
| 1.35 | 2026-11-29 | §1.1 の窓口ごとのツール（`/report` 12・`/ops` 24）、§3.2 のエラーコード `duplicate_request`・`no_free_pane`（`not_found`・`invalid_state` の説明も）、§4.1 の `session` 引数（`dispatch_task` は取る。`queue_*` は取らない）。endpoints-report.md に §5.7 `dispatch_task`・`queue_list`・`queue_get`・`queue_cancel`（空きペインの自動選択・順番待ち・`dispatch` と共通のロック）、§5.6 の拒否に予約中・作業中のペインを追加 | Issue #177 |
| 1.36 | 2026-11-29 | endpoints-report.md §5.7：順番待ちの自動消化（ペインが空いたら流す）・`accepted: false` の再送（ペインを閉じて 1 回だけ）・再起動時の `starting` の整理を追記し、`dispatch_task` の失敗の説明（`reason`: `not_accepted`・`close_failed`・`interrupted`）を直す。イベント `queue.started`・`queue.failed`（ログと webhook。本文の項目と理由コード）を追加 | Issue #177 |
| 1.37 | 2026-11-29 | endpoints-autoclose.md §5.8（新しいファイル。endpoints-report.md が 300 行を大きく超えないよう分けた）：完了したペインの自動クローズ（対象は `dispatch_task` が受理したペインだけ。4 条件をすべて満たしたときだけ。閉じる前に `archive/` へ最終報告をコピーしメモを書き出す。閉じている間の `dispatch` は `invalid_state`・`details.state: "closing"`）と、イベント `queue.closed`（ログと webhook。`report_archive`・`note_archive` のパスだけを載せる）を追加 | Issue #177 |
| 1.38 | 2026-11-29 | endpoints-report.md §5.6・§5.7：`merge_profile_required` は `command` のトークンのどれかが `/merge-closeout` のとき（先頭だけではない）。`dispatch_task`：`comment` のどこにあっても `--base`・`--base=` は `invalid_args`、`cwd` は必須で `idle` のペインはいまの作業フォルダが同じときだけ空き、`queue_cancel` は `waiting` と `failed` を消せる（`starting`・作業中は消さない）。決定事項の節を追加。endpoints-autoclose.md §5.8：対象のペインが作業中になったら対象から外す。§3.2 のエラー表も同じ | Issue #175・#177 |
| 1.39 | 2026-12-03 | endpoints-autoclose.md §5.8・§5.9（Issue #180）：自動クローズの条件を「要点の状態行が `状態: 完了`・受理後の最終報告・入力待ちを 15 秒あけて 2 回・ジョブ行無し」に置き換え（5 分 idle・omp のログ・会話の記録は使わない）。対象に `dispatch` の受理を足し、`autoclose`（既定 `true`）と `[autoclose]` の除外を追加。閉じる順（控え → メモ → 確かめ → `pane_close`）と、失敗は試し直さず通知。`queue.closed` をやめ、決めたあとの `pane.idle_report` 1 本に `queue_id`・`status`・`closed`・`close_reason`・`report_archive`・`note_archive` を足す。endpoints-pane.md `pane_close`：同じペインへの呼び直し・同時の 2 本目も、前の呼び出しが移したメモは `note_archived: true`。endpoints-pane.md `report_read`・`pane.idle_report` の `summary` に `status`。endpoints-report.md §5.6・§5.7：`autoclose` |
| 1.40 | 2026-12-04 | §3.2：エラーコード `manual_dispatch_forbidden` を追加。endpoints-report.md §5.6 `dispatch`：`autoclose` 引数をやめ（渡すと `invalid_args`）、`[ops] manual_dispatch_clients` で呼べるクライアントを限り、受理でメモに `accepted_via: "manual"`。§5.7 `dispatch_task`：`autoclose` の対象は `dispatch_task` だけ、受理でメモに `accepted_via: "task"`。endpoints-autoclose.md §5.8・§5.9：対象は `dispatch_task` が受理したペインだけ（`dispatch` の受理は前の対象を外す）、`accepted_via` と `pane.idle_report` の `note.accepted_via`。endpoints-state.md `note_get`・`note_set`・`note_history`、endpoints-pane.md `panes_status`：`accepted_via`（`note_set` では書けない） | Issue #180（手で流した `dispatch` のペインが閉じられた。ボットが `dispatch` を手動と同じ形で使うと区別できない） |
| 1.41 | 2026-12-04 | endpoints-autoclose.md §5.8・§5.9：`close_reason` に `superseded`（決める前に対象から外れた）・`wait_timeout`（置いてから 5 分たっても決まらない）を追加。置いた通知は出ないまま消さない。endpoints-report.md §5.7：省略した `title` の既定が 80 字を超えるときの縮め方。endpoints-pane.md `report_read`：`summary.status` は `ok: true` なら常に出す（無ければ `""`）と実装に合わせた | PR #181 の独立レビューの指摘（Issue #180） |
| 1.42 | 2026-12-05 | endpoints-autoclose.md §5.8・§5.9：置いた `pane.idle_report` は、ペインが動き出しただけでは出さず、次の入力待ちの 1 件にする。`superseded` の件は `status`・`summary.status` が `superseded`、置いた要点は新しい `held_summary`。`wait_timeout` は通知だけ出して対象から外さず、閉じたときの通知は別の `event_id` | PR #181（Issue #180） |
| 1.43 | 2026-12-05 | endpoints-autoclose.md §5.8・§5.9：自動クローズが閉じるときの最終報告の `archive/` のファイルを 1 つにする（`pane_close` が自動クローズの控えの場所へ移して置き換える。権限は 0600）。`pane.idle_report` に `note_archived`（閉じたときの `pane_close` の `note_archived` と同じ。閉じなかった・メモが無い・移せなかったときは `false`）を追加。endpoints-pane.md `pane_close`：自動クローズが呼ぶときの最終報告の移し先を明記（手での `pane_close` は変わらない） | Issue #182・#183 |
| 1.44 | 2026-12-05 | endpoints-pane.md：`ask_card` は質問が複数のフォームの全問（`questions`・`current`）を返す。`ask_pick` に `answers`（質問ごとの答えをまとめて渡し、`Submit` まで進む。応答に `answers`）。`send_escape`：質問中は質問が残れば Esc をもう 1 回送る。§3.2 `cursor_mismatch` の `details.reason` に `question_mismatch`・`form_ended`。1 問だけのカードの `ask_pick`（`n`・`text`）の動きは変えない | Issue #185 |
| 1.45 | 2026-12-07 | endpoints-pane.md `pane_close`・§3.2 `exit_timeout`：`shell` に戻るまでの待ちと、片付けたあとの画面（`~` のプロンプトだけ）の確認の待ちの上限を、`accept_timeout` から `accept_timeout` と `start_timeout` の長いほう（既定 30 秒）にする。高負荷で 10 秒を超えて遅れ、`ok: false`・`note_archived: false` を返したあとでペインが閉じてメモが残った。`ok: false` のあとの呼び直しはメモを 1 回だけ移す（P-135） | Issue #187 |
| 1.46 | 2026-12-09 | endpoints-notify.md §5.10・§5.11（Issue #195）：通知先のマスター（SQLite）の `notify_add`・`notify_list`・`notify_remove`（`/ops` だけ。計 27 ツール）と `dispatch_task` の `notify_id`（あればその送り先だけ・なければ `[webhook]`。ペインを使い回しても前の通知先は残らない。依頼につながらない通知はデフォルト）。§3.2 の `not_found`・`invalid_args` に `notify_*`・`notify_id` を追加。CLI `notify add|list|remove` | Issue #195 |
| 1.47 | 2026-12-12 | endpoints-report.md §5.7・endpoints-queue.md（新しいファイル。endpoints-report.md が行数の上限を超えないよう、§5.7 の順番待ちのツールを分けた。Issue #199〜#203）：`dispatch_task` に `front`（順番待ちの先頭へ）・`prs`（`pr-batch`）・`plugin_dir`（`claude` の plugin。`config.toml` の `plugin_dir_roots`）、`skill` に `refine-sweep`（`sweep`）・`pr-batch`（`merge`）。同じ `repo` のスイープ系は 1 本ずつ流し（待たされた依頼に `held_by`。後ろのほかの依頼は追い越す）、`queue_list`・`queue_get` に `held_by`・`prs`。新ツール `queue_move_front`（`/ops` のみ）・`sweep_status`（`.sweep/` を読む。`/report`・`/ops`）。§1.1 のツール数（`/report` 13・`/ops` 29）・§3.2・§4.1 | Issue #199〜#203 |
| 1.48 | 2026-12-14 | endpoints-pane.md `panes_status`・endpoints-report.md `report`（json）：`plugin_dir`（`dispatch_task` の `plugin_dir` で起動した `claude` のペインだけ。無ければキーごと出さない）。endpoints-report.md §5.7 `dispatch_task`：`skill` の `enum` に受け付ける 21 個の名前を全部載せる（`tools/list`）。`pr-batch` の profile を `pr-batch`（複数の PR 向けの条件。`merge` は変わらない）に。`claude` への指示文は、1 行目の `/スキル名` を打ち、残りを貼る | Issue #210〜#213 |
| 1.49 | 2026-12-15 | endpoints-notify.md §5.10（Issue #197）：通知先ごとの署名の鍵（secret）。`notify_add` の `secret`（任意）と新しい `notify_set_secret`（`/ops` だけ。計 30 ツール）。`notify_add`・`notify_list` の応答に `has_secret`。鍵は書き込み専用で、値はどの応答・ログにも出ない。署名は `[webhook] secret` と同じ形で、鍵が無い送り先は署名なし | Issue #197 |
| 1.50 | 2026-12-15 | endpoints-report.md §5.7 `dispatch_task`・endpoints-queue.md：`skill` に `merge-sweep`（複数の PR を、まとめのブランチ 1 本に取り込んで統合 PR を 1 本作る。`profile` は `merge-sweep`＝ベースへのマージを許さない条件。`prs`（`pr-batch` と同じ検証）で受け、`command` は `/merge-sweep #<pr>… [--base <base>]`）。`skill` の `enum` は 22 個。重複の鍵は `repo`＋`skill`＋`prs`。`pr-batch` は変わらない | Issue #216 |
| 1.51 | 2026-12-17 | endpoints-pane.md `panes_status`：`subagents[]`（`omp` が動かしているサブエージェントの一覧。いないペインはキーごと出さない）。 | Issue #220 |
| 1.52 | 2026-12-17 | endpoints-report.md §5.7 `dispatch_task`・endpoints-queue.md：`skill` に `pr-flow`（PR 1 本のレビュー・修正・コメント。`pr` 必須で `issues`・`prs` などは `invalid_args`。`comment` の 1 行目の `--fix`・`--post-comments`・`--merge` が `command` に写り、`--merge` があるときだけ `profile=pr-flow-merge` で通常マージを許す）。受け付ける skill は 23 個。 | Issue #224 |
| 1.53 | 2026-12-17 | endpoints-pane.md `panes_status`：`state` が `running` のサブエージェントがいる `omp` のペインは、本体が入力待ちでも `working`（`stalled` にもしない）。`updated_at` が 45 分より古い `running` は数えない（`subagents[].state` も `stopped`）。 | Issue #222 |
| 1.54 | 2026-12-18 | endpoints-pane.md が 300 行を超えたので、`ask_card`（§5.1）・`ask_pick`（§5.2）を endpoints-ask.md に分け、冒頭のファイル一覧を更新。内容の変更なし | Issue #160・#161 |
| 1.55 | 2026-12-18 | endpoints-report.md §5.7 `dispatch_task`（`pr-flow`）：`comment` の 1 行目の語は半角スペースとタブだけで区切る（全角スペースは区切りにせず、含む語は旗でないので旗を 1 つも読まない）。1 行目の `--head <sha>` が `head` 引数と違う・`head` 引数が無いときは `invalid_args`（`field: "head"`。以前は `head` 引数が無いと黙って捨てていた）。 | Issue #226 |
| 1.56 | 2026-12-18 | endpoints-toolcalls.md（新しいファイル）：ツール `pane_tool_calls`（ツール呼び出しの一覧。`id`・`tool`・`started_at`・`finished_at`・`state`・`input_summary`・`output`（末尾 2,000 字）・`call_line`・`result_line`。既定 50 件・上限 100 件・`before` で古い方へ遡る）と `pane_tool_output`（出力の全文を `offset`・`limit` で 1 回 20,000 字まで）を追加（見る 13→15、/ops 30→32。`omp` のみ。ほかは `unsupported_agent`）。結果が無いまま止まった呼び出しは `state: error`・`error_reason: interrupted`。秘密に見える値は `[redacted]` に置き換える（`contains_secret`）。§1.1・§3.2（`unsupported_agent`・`not_found`）・§4.1・endpoints-report.md §7 も同じ。既存ツールの応答は変えない | Issue #227 |
| 1.57 | 2026-12-21 | endpoints-ask.md：`ask_pick` の `answers` の 1 つに `ns`（複数選択の質問に選ぶ番号を複数まとめて渡す）。リクエスト・応答の例、`not_multi`・`not_checked`、tern の画面の照合を追記。errors に `ns` の `invalid_args` | Issue #235 |
| 1.58 | 2026-12-21 | endpoints-ask.md：`ask_pick` の `answers` の 1 つに `ns` と `text` を一緒に入れて、複数選択の質問にチェックした番号と「その他」の文章を 1 問の答えとして渡せる。リクエスト・応答（`picks`／`picked` と `custom`）の例、tern の画面は `custom_not_allowed` で断ることを追記。`n`・`ns`・`text` だけの答えと、1 問だけのカードの `n`・`text` は変えない | Issue #237 |
| 1.59 | 2026-12-22 | §1.1：ツール 32→33（`pane_reserve` を追加）。endpoints-queue.md `pane_reserve`（ペインを専用にする・外す。専用のペインには `dispatch_task` の依頼を流さず、自動クローズもしない。応答は `ok`・`pane`・`reserved`）、endpoints-pane.md `panes_status` の `reserved`（専用のときだけ `true`）。機能要件は functional-report.md FR-DIS-31（functional.md は行数の上限のため改訂履歴に足さない）・FR-SESS-4 | Issue #234 |
| 1.60 | 2026-12-24 | endpoints-ask.md：`ask_card`・`ask_pick` が omp v19.8 の html フォームを読んで答える。`ask_card` にそのフォームだけの `multi`・`selected`・`questions[].answered` を足し、`cursor_mismatch` の `details.reason` に `unsupported_field`・`not_focused`・`custom_filled`・`clipped` を足した | Issue #242 |
| 1.61 | 2026-12-24 | endpoints-report.md §5.7 `dispatch_task`・endpoints-queue.md：`bug-fix-wt` は `comment` に直す内容があれば `issues` を省略できる。重複の鍵はそのとき `comment` のハッシュ。機能要件は functional-report.md FR-DIS-11・15 と functional.md FR-STATE-15（functional.md は行数の上限のため改訂履歴に足さない） | Issue #240 |
| 1.62 | 2026-12-24 | endpoints-report.md §5.7 `dispatch_task`：`model`・`thinking` を省略すると `omp` でも旗を付けない（固定の既定をやめ、`omp` 自身の既定に任せる）。endpoints-queue.md の P-130 の決定事項 (9) に置き換えを注記。機能要件は functional-report.md FR-DIS-12（functional.md は行数の上限のため改訂履歴に足さない） | Issue #244 |
| 1.63 | 2026-12-27 | endpoints-ask.md：`ask_card` は、本文が長いカードで選択肢が画面の外にあっても `asking: true` を返し、`blocked: "offscreen"` を付ける。`ask_pick` はスクロールしたカードを `Home` で戻してから答え、戻せなければ `cursor_mismatch`（`details.reason: offscreen`） | Issue #246 |
| 1.64 | 2026-12-28 | endpoints-report.md §5.7：`dispatch_task` に `note`（`note_set` と同じ項目。`repo` はサーバー、`items`・その他は呼び出し側が勝ち、起動時の `model`・`thinking` 引数は `note` より優先）。endpoints-queue.md：`note` を渡した依頼は `queue_get`・`queue_list` に `note` を出し、受理後の作業中は `queue_list` の `accepted` と `queue_get`（`state: working`）で引ける。endpoints-notify.md §5.11：`note.from` と `notify_id` の違い | Issue #253 |
| 1.65 | 2026-12-28 | endpoints-report.md §5.7 `dispatch_task`・endpoints-queue.md：`skill` に `impl`（`comment` の実装内容だけ）と `resolve-conflicts`（`pr` だけ）を足す。どちらも profile `fix`。重複の鍵は `impl` が `comment` のハッシュ、`resolve-conflicts` が `pr`。機能要件は functional-report.md FR-DIS-11・15・33 と functional.md FR-R11・FR-O11、functional-webhook.md FR-STATE-15 | Issue #254 |
| 1.66 | 2027-01-01 | endpoints-notify.md §5.10（Issue #262）：通知先ごとの `Authorization` のトークン。`notify_add` の `token`（任意）、`notify_set_secret` の `token`（`secret`・`token` は渡した方だけを書き換え、1 つ以上が必須）、`notify_add`・`notify_list`・`notify_set_secret` の応答に `has_token`。トークンは書き込み専用で、値はどの応答・ログにも出ない。ヘッダーは `[webhook] token` と同じ形で、トークンが無い送り先には付けない | Issue #262 |
| 1.67 | 2027-01-01 | 300 行の上限のため、endpoints-report.md の §5.7 を endpoints-task.md へ移動。内容の変更なし | Issue #257 |
| 1.68 | 2027-01-01 | endpoints-pane.md `panes_status`：`tmux_unavailable` を返すのは、`list-panes` の一時的な失敗を 3 回まで呼び直しても読めないときだけ（サーバーが居ないなどは変えない） | Issue #260 |
| 1.69 | 2027-01-01 | endpoints-autoclose.md §5.9：次の依頼・手の `dispatch` で外れる置いた `pane.idle_report` は、指示文を送る前に出す（本文の形は変えない） | Issue #261 |
| 1.70 | 2027-01-01 | endpoints-ask.md：画面に収まらない html フォームも `ask_card` が質問文と全選択肢を返し、`ask_pick` が番号・文章・複数選択で答える。`Submit` の段からの回答、途中で断ったときの印の戻し（`details.restored`・`left`）、`cursor_mismatch` の `at_submit` を追加 | Issue #257 |
| 1.71 | 2027-01-01 | `send_text`・`dispatch`・`dispatch_task`：受理を確かめきれないときは `accepted: null`（失敗ではない。順番待ちは再送も `failed` もしない。ただし `idle` で会話の記録にも無いものは再送し、駄目なら `failed(not_accepted)`）。受理は会話の記録でも確かめ、高負荷では待ちを `start_timeout` まで延ばし、貼り付けの改行は LF で送る。`pane_close`：入力欄に残った文字を送らずに捨て、エラーに `details.note_archived` を付ける（decisions.md P-155・P-156） | Issue #258・#259 |
| 1.72 | 2027-01-01 | `dispatch_task`：画面が読めず受理を決められない依頼は `starting` のまま持ち、読めたら確かめ直す。Enter の送信の失敗では受理を待って送り直し、残った指示は次に貼る前に片付ける。会話の記録で受理を確かめたペインは作業中と読む。`pane_close`：画面が読めるまで待ってから入力欄を片付ける（`details.reason: "paste_menu_unconfirmed"`）。`pane.idle_report`（`superseded`）：手の `dispatch` は貼る直前、順番待ちは `queue.started` より前に出す | Issue #258・#259・#261 の独立レビューの指摘 |
| 1.73 | 2027-01-01 | endpoints-ask.md：`ask_pick` が途中で断ったときの戻しは、開いている質問と今の印を確かめてから行う。`details.form_closed`、`cursor_mismatch` の `not_submitted`（`Submit` の Enter が効かない）を追加。html フォームでないカードも `restored: false`・`left` を返す。画面の外の「その他」に文字が残っていれば `custom_filled` | Issue #257 |
| 1.74 | 2027-01-01 | endpoints-ask.md：選択肢が同じ質問は、前後の質問の行・`Submit`・途中から映る質問文でも何問目かを決める。質問文だけが同じ次の質問にも `answers` で答える。`Enter` の送信がエラーでも届いていれば戻して `restored`・`left` を返す。endpoints-task.md・endpoints-send.md：`dispatch_task` が再送するのは送れていない根拠があるときだけ（会話の記録で確かめられない依頼は、入力欄に残っていると読めるとき） | Issue #257・#258 の最終レビューの指摘 |
| 1.75 | 2027-01-01 | endpoints-ask.md：フォームが閉じうる Enter の送信がエラーのときは、戻すキーを送らず閉じるのを待つ | Issue #257 |
| 1.76 | 2027-01-01 | endpoints-ask.md：質問文が途中から映って開いている質問が決まらないときは、`ask_card` は `blocked`、`ask_pick` は `offscreen` で断る | Issue #257 |
| 1.77 | 2027-01-01 | endpoints-ask.md：断るのは、映る質問文から 1 問に決められないときだけ。選択肢の並びが合っても質問文が別の質問なら結び付けない | Issue #257 |
| 1.78 | 2027-01-01 | endpoints-ask.md：見出しの下に説明がある質問が `blocked` になる残る制限を追記。選択肢の続きの行は開いている質問の判定に使わない | Issue #257 |
| 1.79 | 2027-01-01 | endpoints-ask.md：下の次の質問・`Submit`・映る質問文の終わりから別の質問と分かる画面は結び付けない。残る制限の箇条書きの体裁を直した | Issue #257 |
| 1.80 | 2027-01-01 | endpoints-ask.md：開いている質問と同じ語で始まる見出しの入力欄が前後にあると断る残る制限を追記 | Issue #257 |
| 1.81 | 2027-01-01 | `dispatch`・`send_text`：前の指示が残っているかもしれないペインでも、入力欄に残っていると読めるときだけ C-c で片付けてから貼る | Issue #258 |
| 1.82 | 2027-01-02 | endpoints-notify.md §5.11・endpoints-task.md：`dispatch_task` の通知先は、依頼の `notify_id` → トークンの通知先（`tokens.toml` の `notify_id`）→ デフォルトの順 | Issue #198 |
| 1.83 | 2027-01-02 | endpoints-notify.md 冒頭の FR-STATE の範囲に FR-STATE-20 を含める | Issue #198 |
