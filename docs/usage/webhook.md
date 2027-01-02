# idle になったとき・質問で止まったときの webhook

[README](../../README.md) の続き。webhook の設定と、送る内容・再送を説明する。

ペインが `working` から `idle` になり、そのペインの最終報告ファイル（`report_dir` の `<位置>.md`）が書かれた（更新された）回ごとに、`serve` が設定した URL へ JSON を 1 件 POST します（送り終えた件は二度と送りません。止まったときだけ、下のとおり同じ件を送り直します）（Issue #93。受け手は Grok Bot のルーティンの webhook トリガーなどを想定しています）。**既定はオフ**です。`[webhook] url`（または下の `[webhook.sessions."<名>"] url`）を書かなければ何も送らず、今までどおり動きます。

```toml
[webhook]
url = "https://hooks.example.com/<受け手が決めた経路>"   # 書いたときだけ有効。https のみ（http は ループバックのアドレス（127.0.0.0/8・::1）と localhost だけ）
secret = "<署名の鍵>"                                    # 省略可。本文の HMAC-SHA256 を X-Swarm-Console-Signature: sha256=<hex> に付ける
token = "<受け手のトークン>"                              # 省略可。Authorization: Bearer <token> を付ける
max_attempts = 5          # 最初の 1 回を含む送信の上限回数（1〜10）
retry_interval = "30s"    # 最初の再送までの間隔（1s〜1h）。以後は倍々で、1h を超えない
timeout = "10s"           # 1 回の送信の上限（1s〜1m）
```

- **セッションごとに送り先を分けられます**（Issue #95）。`[webhook.sessions."<セッション名>"]` に、`[webhook]` と同じキー（`url`・`secret`・`token`・`max_attempts`・`retry_interval`・`timeout`）を書きます。セッションに表があればその送り先、無ければ `[webhook]`、どちらも無ければ送りません。表の `url` を空にすると、そのセッションだけ送りません。`max_attempts`・`retry_interval`・`timeout` は書かなければ `[webhook]` の値を受け継ぎますが、**`url`・`secret`・`token` は受け継ぎません**（別の受け手へ鍵・トークンを送らないため）。表の名前は `sessions` にあるものだけで、無い名前は起動時にエラーになります。`[webhook]` だけの書き方は、そのまま今までどおり全セッションの件を 1 つの URL に送ります。

  ```toml
  sessions = ["0", "1"]

  [webhook.sessions."0"]            # セッション 0 → かな
  url = "https://hooks.example.com/<セッション 0 の経路>"
  secret = "<セッション 0 の署名の鍵>"
  token = "<セッション 0 の受け手のトークン>"

  [webhook.sessions."1"]            # セッション 1 → 別の受け手（再送の設定はセッションごとに変えられる）
  url = "https://hooks.example.com/<セッション 1 の経路>"
  secret = "<セッション 1 の署名の鍵>"
  token = "<セッション 1 の受け手のトークン>"
  max_attempts = 3
  ```

  `[webhook]`（どのセッションにも表が無いときの既定の送り先）と併せて書くこともできます。
- **質問で止まったときにも送ります**（Issue #111）。ペインが選択肢の質問（`asking`）になった回ごとに 1 件、`pane.asking` を同じ送り先へ送ります。`event`（`pane.asking`）・`event_id`・`session`・`pane`・`pane_id`・`title`（ペインのタイトル）・`question`（質問の要約。`panes_status` の `activity` と同じ 1 行、120 字まで）・`state_changed_at`（RFC3339・UTC）。例：`{"event":"pane.asking","event_id":"evt_…","session":"0","pane":"B1","pane_id":"%1","title":"FUNID: Implement five P2 features","question":"受け入れ条件「SDK を配布できる」の扱い","state_changed_at":"2026-11-19T12:30:05Z"}`。`asking` を見始めてから `asking` でない状態（`working`・`idle` など）を見るまでが 1 つの回で、同じ質問のまま何度も送りません（次に `asking` になれば、また 1 件）。署名・再送・台帳・秘密の値は下の `pane.idle_report` と同じです。選択肢・レポートの中身は送りません
- **順番待ちの流れ始め・失敗も送ります**（Issue #177）。`dispatch_task` の依頼が流れ始めたとき（`queue.started`）と `failed` になったとき（`queue.failed`）に、依頼ごと・イベントごとに 1 件、同じ送り先（依頼のセッションの送り先）へ、同じ台帳・署名・再送で送ります。`event`・`event_id`・`session`・`pane`・`pane_id`・`queue_id`・`repo`・`skill`・`issues`（`merge-closeout` は `[]`）・`pr`（`merge-closeout`・`pr-flow`・`resolve-conflicts` は PR 番号。それ以外は `0`）・`title`・`reason`（`queue.failed` の固定の理由コード。`not_accepted`・`close_failed`・`interrupted`・送信のエラーコード。`queue.started` は `""`）・`at`（RFC3339・UTC）だけで、`comment`・`task`・最終報告・`head`・`cwd` は載せません。webhook を設定していなくても、順番待ちは動きます（ログには出ます）。
- **依頼した子（ボット）に直接返せます**（Issue #195）。送り先を SQLite のマスターに登録し（`swarm-console notify add <名前> --url <URL>`・`notify list`・`notify remove <ID>`・`notify secret <ID>`、または MCP の `notify_add`・`notify_list`・`notify_remove`・`notify_set_secret`）、`dispatch_task` の `notify_id` にその ID を渡すと、その依頼の通知（`queue.started`・`queue.failed`・`pane.idle_report`）は登録した送り先**だけ**に届きます。トークンに通知先を決めておくと（`swarm-console token add <名前> --scope ops --notify-id <ID>`・`token set-notify <名前> <ID>`・解除は `--clear`）、`notify_id` を付けない依頼もその送り先に届きます（優先順は、依頼の `notify_id` → トークンの通知先 → `[webhook]`。Issue #198）。どちらも無い依頼・手で流した作業・`pane.asking` は、これまでどおり `[webhook]` に届きます。ペインを使い回しても、前の依頼の送り先は残りません。送り先ごとに署名の鍵（secret。Issue #197）を持てます。鍵があれば、`[webhook] secret` と同じ形（`X-Swarm-Console-Signature: sha256=<本文の HMAC-SHA256>`）で署名し、無ければ署名を付けません。鍵は `notify add --secret-file <ファイル>`・`notify secret <ID> --secret-file <ファイル>`（`--clear` で消す。値は引数に書かず 1 行のファイルで渡します）、または `/ops` の MCP の `notify_add`（`secret`）・`notify_set_secret` で登録・更新します。鍵は書き込み専用で、一覧・応答には設定済みかどうか（`has_secret`・「署名あり」）だけが出ます。トークン（Issue #262）も持てます。あれば `[webhook] token` と同じ形（`Authorization: Bearer <token>`）のヘッダーを付けます。登録・更新・消去は MCP の `notify_add`・`notify_set_secret` の `token` だけで、値は書き込み専用です（応答は `has_token` の真偽だけ）。詳しくは [API 仕様 §5.10・§5.11](../api/endpoints-notify.md)。
- **終わったペインは自動で閉じます**（Issue #180）。`dispatch_task` が受理したペインは、最終報告の「## 要点」の状態行が `- 状態: 完了` で、入力待ちを 15 秒あけて 2 回見て、画面にバックグラウンドのジョブの行が無いときに、最終報告とメモを `archive/` に控えてから `pane_close` と同じ経路で閉じます。`判断待ち`・`失敗`・状態行が無いときは開けたままです。手で流した `dispatch` が受理したペインは閉じません（同じペインへ手で `dispatch` が受理されたら、前の `dispatch_task` の対象も外れます）。同じペインで続きを流すときは `dispatch_task` に `autoclose: false` を付けます。利用者が自分で使うペインは `config.toml` の `[autoclose]`（`exclude_sessions = ["1"]`・`exclude_panes = ["0:B3"]` など）で外します。そのペインの `pane.idle_report` は、閉じるかどうかを決めたあとに 1 件だけ送り、`closed`（true/false）・`close_reason`・`status`・`queue_id`・控えのパス（`report_archive`・`note_archive`）・`note_archived`（閉じたときの `pane_close` がメモを履歴へ移せたか。閉じなかった・メモが無い・移せなかったときは `false`）が付きます。自動クローズで閉じたとき、最終報告の `archive/` のファイルは 1 つだけで、`report_archive` のパスがそのファイルです（権限 0600）（自動クローズの対象でないペインは `closed: false`・`close_reason: "not_target"`。決める前に次の依頼・手の `dispatch`・ペインが閉じられたなどで対象から外れたら、`superseded`（`status`・`summary.status` も `superseded`。置いたときの要点は `held_summary`）で 1 件送ります。ペインがまた動き出しただけ（omp の再開）では送らず、次の入力待ちの 1 件にします。5 分（`config.toml` の `[ops]` `autoclose_hold_limit` で変えられます）たっても決まらなければ `wait_timeout` で送りますが、対象からは外さず、閉じてよくなれば閉じて、その通知を続けて送ります）。閉じたペインは空きになり、順番待ちが流れます。`dispatch` を呼べるクライアントは `config.toml` の `[ops] manual_dispatch_clients`（`name` の配列。書かないと全員に許し、起動時に警告を出す。ないクライアントは `manual_dispatch_forbidden`）で限れます。受理したペインのメモには、経路の印 `accepted_via`（`task`・`manual`）がサーバーから付きます。詳しくは [API 仕様 §5.8・§5.9](../api/endpoints-autoclose.md)
- 送る JSON（`pane.idle_report`）：`event`（`pane.idle_report`）・`event_id`（同じ回で同じ値。受け手が重複を捨てるのに使います）・`session`・`pane`（`T1` など）・`pane_id`（`%12`）・`note`（`from`・`repo`・`items`・`next`・`accepted_via`）・`report_path`・`state_changed_at`（RFC3339・UTC）。`summary`（最終報告の先頭の `## 要点` ブロックだけを読んだ要点。`ok`・`status`（状態行）・`what_done`・`result`・`ask`・`next`・`truncated`。読めなければ `{"ok":false,"error":"missing_block"}` などの固定の語だけ。通知は送ります）も付きます。**レポートの全文は送りません。許可した要点オブジェクト（各値 1,000 字まで）だけ送ります**。画面も送りません。要点は件を作るときに 1 回だけ読み、台帳に固定します（再送・再起動後も同じバイト列。GitHub には問い合わせません）。`X-Swarm-Console-Event-Id` ヘッダーにも `event_id` が入ります
- 同じペイン・同じ回（1 回の `idle`）につき 1 件です。最終報告が書かれたとき、本文を決めて台帳（`~/.local/share/swarm-console/webhook-state.json`、600）に書いてから、送り始めます。成功（2xx）するか諦めたら件を消し、二度と送りません（`working` に戻って次の `idle` になれば、新しい回で別の `event_id`）。`idle` になったあとにレポートが書かれる順でも、書かれたときに送ります。前の回の残りのレポートだけでは送りません（レポートがシンボリックリンクなど通常のファイルでないときは「無し」として扱います）。ペインが消えた（続けて 2 回見えない。tmux に接続できない・一覧が空のスナップショットは数えません）・`shell` に戻った・tmux が再起動した回は捨てますが、すでに送ると決めた件は残って届きます
- **配信は at-least-once です**。送信の途中や再送の待ちの間に `serve` が止まった・落ちたときは、再起動後に**同じ件（同じ `event_id`・1 バイトも同じ本文・同じ署名）をもう一度送ります**（成功の応答の直後に落ちた場合も同じです）。受け手は **`event_id` で重複を捨ててください**。署名は本文だけにかかり（時刻は含みません）、リプレイの対策も `event_id` の重複排除で行います。送った回数は再起動をまたいで数えるので、`max_attempts` を超えては送りません（終了で中断した通信は数えません）。**台帳を書けないとき**（読み取り専用・ディスクいっぱい）は、警告のログを出して送りますが、その間の再起動では同じ回に別の `event_id` が付くことがあります（重複排除の保証は、台帳が書けている間だけです）
- 失敗（通信の失敗（応答なしで切れた場合を含む）・タイムアウト・408・425・429・5xx）は `max_attempts` 回まで、`retry_interval` から倍々の間隔で再送します。それでも送れなければ `error` のログ（`webhook を送れませんでした`。`event_id`・回数・理由・応答コード）を残し、件を捨てます（その回は送り直しません。手動の再送はありません）。404 など設定の誤りに見える応答は再送しません。リダイレクトは追いません
- `url`（トークンが入る受け手があります）・`secret`・`token` の値は（セッションごとの値も）、ログ・`report`・エラー文に出ません。`config.toml` の権限は 600 を勧めます。ただし TOML の構文エラーは、行・桁と go-toml が示す 1 文字までを出すことがあります（値の全体は出しません）。**tailnet の外へ送ることになる**ので、送り先は自分で決めたものだけを書いてください。`https` の URL はどのホストでも受け付けるので、ループバック・リンクローカル・プライベートのアドレスを指す URL を書かないのは利用者の責任です
- 設定は `serve` の再起動で反映します。`setup` は `[webhook]` に触れません
