# API 仕様：自動クローズと閉じたあとの `pane.idle_report`

[API 仕様](endpoints.md) の続き。§5.7 `dispatch_task`（[endpoints-task.md](endpoints-task.md#57-dispatch_task-と順番待ちissue-177)）が受理したペインを、完了したときに自動で閉じる動きと、その通知。ツールは増えない（`pane_close` の経路を使う）。

改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール（続き）

### 5.8 自動クローズ（Issue #177・#180）

`dispatch_task` が受理して作業を終えたペインは、次をすべて満たしたときだけ、サーバーが `pane_close` と同じ経路（`/exit`・`cd ~`・`clear`。git は使わない。worktree とブランチは残る）で閉じる（FR-DIS-20〜22）。

1. 最終報告（`<report_dir>/<受理時の位置>.md`）の `## 要点` の状態行が `- 状態: 完了`。`判断待ち`・`失敗`・状態行が無い・ほかの値・要点が読めないときは閉じない。「結果」などの自由文は読まない。
2. その最終報告が受理より後に書かれている（通常ファイルで、更新時刻が受理より後。リンクは辿らない）。
3. 入力待ち（`idle`）を 15 秒あけて 2 回続けて見る（その間に `idle` 以外を見たら数え直す）。
4. 画面の下 60 行にバックグラウンドのジョブの行（`waiting on N job(s)`・`waiting on N service(s)`・`Waiting for background job …`・`Stopped waiting · N background job(s) still running`）が無い。共通の条件で「完了と書く前にジョブを終わらせる」を求めていて、画面の判定は保険。

対象は、`dispatch_task` が受理して投入したペイン（`accepted: true` になったペイン）だけ。手で流した `dispatch` が受理したペインは対象にならず、`queue.json` の `active`・`closable` にも入らない。そのペインの前の `dispatch_task` の対象があれば、`dispatch` の受理で外れる（閉じない。Issue #180 の追加。P-132）。利用者が自分で開いて使っているペインも対象にならない。`dispatch_task` の `autoclose: false` で受理したペインと、`config.toml` の `[autoclose]`（`exclude_sessions`・`exclude_panes`。ペインの名前はコードに書かない）で外したセッション・ペインは閉じない。受理したときと別のペイン（tmux サーバーの再起動・エージェントの起動し直し）かもしれないとき、`asking`・`stalled`・`unknown` のときも閉じない。

`dispatch` を呼べるクライアントは `config.toml` の `[ops]` `manual_dispatch_clients`（`tokens.toml` の `name` の配列）で限れる。ないクライアントの `dispatch` は、引数の検証より前に `manual_dispatch_forbidden`（`details.use: "dispatch_task"`）で断り、何も送らず、メモも書かない。キーを書かない（既定）と全員に許し、起動時に WARN を 1 回出す。空の配列 `[]` はだれにも許さない。`dispatch_task` は設定によらず呼べる（FR-DIS-23。[ER §5](../architecture/er-config.md)）。

受理した経路は、ペインのメモの `accepted_via`（`task`＝`dispatch_task`、`manual`＝`dispatch`）に、受理したとき（`accepted: true`）サーバーが書く。メモが無ければ作り、同じペインで次に受理されたら上書きする。`note_set` では書けず・消せない（`invalid_args`・`details.reason: "read_only"`）。`note_get`・`note_history`（履歴へ移ったメモにも残る）・`panes_status` と `report` の各ペインの `note`（値があるときだけ `accepted_via` を出す）に出る。書けなかった（メモの保存失敗）ときは送信が済んでいるのでエラーにせず、WARN ログだけ。

閉じる手順は次の順。どれかが失敗したら閉じず、`closed: false` と理由を通知する（試し直さない。ペインのメモのログにも固定の文で残る）。

1. 最終報告を `<report_dir>/archive/<位置>-<unix 秒>.md` へコピーする（[ER §7](../architecture/er-config.md#7-最終報告ファイル)。0600・`archive/` は 0700・リンクを辿らない・同名は `-1`… の別名）。
2. メモ（現行メモ）を同じ名前の `.note.json` に書き出す（メモが無ければ作らない）。
3. 両方そろったのを確かめる。メモがあるのに `.note.json` が無ければ失敗（`archive_note_failed`）。
4. `pane_close` と同じ経路で閉じる。このとき 1 の控えのパスを `pane_close` に渡し、`pane_close` は最終報告を新しい `archive/` ファイルへ移さず、**その控えの場所へ移して置き換える**（`archive/` に同じ最終報告が 2 つできない。Issue #182）。置き換えた控えの権限は 0600（メモの控えと同じ。エージェントが書いた最終報告の権限は引き継がない）。控えのパスは `pane.idle_report` の `report_archive` と同じ。手での `pane_close` は渡さないので、今までどおり新しい `archive/` ファイルへ移す。失敗したら 1・2 の控えを消す（元の最終報告は残る）。取り直したら作業中だった（`invalid_state`）ときは失敗にせず、入力待ちを数え直す。

閉じている間のペインは予約中で、`dispatch`（ペイン指定）は `invalid_state`（`details.state: "closing"`）、順番待ちは流れ込まない。閉じたペインは空き（`shell`）になり、順番待ちが自動で流れる。閉じるかどうかを決めたペインは対象から外れ、次に受理されるまで対象に戻らない。対象のペインが `working`・`asking`・`stalled` になった（利用者が続きを始めた）ときも外れる（ただし、`pane.idle_report` を置いている対象は、動き出しただけでは外れない。§5.9）。対象のペインは予約しないので、順番待ちの次の依頼は閉じるのを待たずにそのペイン（空きの `idle`）へ流れ、受理で対象から外れる（閉じない）。

### 5.9 閉じたあとの `pane.idle_report`（Issue #180 仕様 4）

自動クローズの対象のペインは、`idle` になって最終報告が書けても、その時点では `pane.idle_report` を出さない。閉じるかどうかを決めたあとに **1 回だけ** 出す（`queue.closed` は無い）。送り先・署名・`Authorization`・再送・台帳は今までの `pane.idle_report` と同じ。対象でないペインは今までどおり、`idle` になって最終報告が書けた回ごとに出す。

出さずに置いた回は、決める前に対象から外れても出ないまま消さない。置いたときに読んだ要点・最終報告のパス・入力待ちを見始めた時刻を `queue.json` の対象に残し、次のときは閉じずに、`closed: false` の件を出す（再起動をまたいでも出す）。

- `close_reason: "superseded"`：決める前に対象から外れた（順番待ちの次の依頼・手で流した `dispatch` が受理された、ペインが `shell` になった・消えた、別のエージェント・tmux サーバーになった）。1 回だけ出す。順番待ちの次の依頼ではペインを予約した時点（その依頼の `queue.started` より前）、手の `dispatch` では検証が通って指示文を貼る直前に送信箱へ入れる。何も送らずに断られた手の `dispatch`（`start_options_not_applicable` など）では外れない（Issue #261）。送りは非同期なので、受け手が応答せず再送になったときは、次の作業が始まったあとに届くことがある（前の作業のものかは `status`・`queue_id` で見分ける）。置いたときの「完了」などはもう言えないので、`status`・`summary.status` は `"superseded"`（ほかの要点は空）にし、置いたときに読んだ要点は `held_summary`（`summary` と同じ形）に分ける。`event_id` は決めたときと同じ値。
- ペインが `working`・`asking`・`stalled` になっただけ（omp の再開など）では、置いた通知を出さず、対象にも残す。動いている間は待つ上限（次項）に数えない。`idle` に戻ったら上限を数え直し、次の入力待ちで出す通知（`done`・`status_pending` など）が、その依頼の 1 件になる（`superseded` を出してから、もう 1 件出すことにならない）。再起動をまたいでも変わらない。
- `close_reason: "wait_timeout"`：置いてから `[ops] autoclose_hold_limit`（既定 5 分）たっても決まらない（ジョブ行が残る・`idle` が続かないなど）。置いた通知を、置いたときの要点のまま出すが、対象からは外さず、閉じてよくなれば閉じる（閉じている最中は触らない）。そのあとに自動クローズが決めた通知（`closed: true`・`done` など）は、`wait_timeout` の件とは別の `event_id` で出す（受け手が捨てない）。`wait_timeout` の `event_id` は、この続きが無いときと同じ値。

最終報告は次の `dispatch` で `archive/` へ移るので、`wait_timeout`・`superseded` の要点は置いたときに読んだものを載せる（`report_path` は元のパス）。

```json
{"event": "pane.idle_report", "event_id": "evt_…", "session": "0", "pane": "T2", "pane_id": "%3",
 "note": {"from": "kana", "repo": "ousiassllc/swarm-console", "items": ["#172"], "next": "", "accepted_via": "task"},
 "report_path": "/tmp/swarm-console/reports/T2.md",
 "summary": {"ok": true, "status": "完了", "what_done": "…", "result": "PR #180・CI 緑", "ask": "なし", "next": "なし", "truncated": false},
 "state_changed_at": "2026-12-03T10:00:00Z",
 "queue_id": "q_0123456789abcdef0123456789abcdef", "status": "完了", "closed": true, "close_reason": "done",
 "report_archive": "/tmp/swarm-console/reports/archive/T2-1780000000.md",
 "note_archive": "/tmp/swarm-console/reports/archive/T2-1780000000.note.json", "note_archived": true}
```

今までの項目（`event`〜`state_changed_at`。FR-STATE-3）に次を足す。対象でないペインの件にも同じ項目が付く（`closed: false`・`close_reason: "not_target"`・`queue_id`・控えのパスは `""`・`note_archived: false`）。

| 項目 | 内容 |
|------|------|
| `queue_id` | `dispatch_task` の依頼。対象でないペイン（手で `dispatch` したペインを含む）は `""` |
| `note.accepted_via` | 受理の経路（`task`・`manual`。無ければ `""`）。`note` の形を固定するので、メモが無くても常に出す |
| `status` | 要点の状態行（`summary.status` と同じ。読めない・無いときは `""`。`superseded` の件は `"superseded"`） |
| `held_summary` | `close_reason` が `superseded` の件だけ。置いたときに読んだ要点（`summary` と同じ形）。ほかの件には出さない |
| `closed` | 閉じたか |
| `close_reason` | `done`（閉じた）・`status_pending`・`status_failed`・`status_missing`・`status_unknown`・`unobservable`（ジョブ行を読めないエージェント）・`archive_report_failed`・`archive_note_failed`・`close_failed`・`superseded`（決める前に対象から外れた）・`wait_timeout`（置いてから 5 分たっても決まらない。閉じずに通知だけ出す）・`not_target` |
| `report_archive`・`note_archive` | 閉じる前に控えを置いたパス（サーバーが組み立てたものだけ）。閉じなかったとき・メモが無いときは `""` |
| `note_archived` | `pane_close` の `note_archived`（endpoints-pane.md）と同じ意味で、閉じたときの `pane_close` がメモを履歴へ移したか（Issue #183）。`true` は、閉じて（`closed: true`）、履歴へ移せたときだけ。`false` は、閉じなかったとき（`closed: false`）・メモが無いペイン（`note_archive` も `""`）・閉じたが履歴へ移せなかったとき（`note_archive` の控えは `archive/` にあり、ログに WARN「自動クローズで閉じたペインのメモを履歴へ移せませんでした」）。形は固定で、常に出す |

`state_changed_at` は入力待ちを見始めた時刻、`event_id` は同じペイン・同じ受理で変わらない値（`wait_timeout` のあとに決めた通知だけは別の値）。最終報告の本文は載せない（要点の `summary` だけ。各値 1,000 字まで）。足りないときは受け手が `report_read` で読む。`comment`・`task`・`head`・`cwd`・トークン・`url`・署名の鍵も載せない（NFR-SEC-18）。形は固定で、再送・再起動後も 1 バイトも変わらない。
