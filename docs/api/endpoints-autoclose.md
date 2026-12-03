# API 仕様：自動クローズと閉じたあとの `pane.idle_report`

[API 仕様](endpoints.md) の続き。§5.6 `dispatch`・§5.7 `dispatch_task`（[endpoints-report.md](endpoints-report.md#57-dispatch_task-と順番待ちissue-177)）が受理したペインを、完了したときに自動で閉じる動きと、その通知。ツールは増えない（`pane_close` の経路を使う）。

改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール（続き）

### 5.8 自動クローズ（Issue #177・#180）

`dispatch`・`dispatch_task` が受理して作業を終えたペインは、次をすべて満たしたときだけ、サーバーが `pane_close` と同じ経路（`/exit`・`cd ~`・`clear`。git は使わない。worktree とブランチは残る）で閉じる（FR-DIS-20〜22）。

1. 最終報告（`<report_dir>/<受理時の位置>.md`）の `## 要点` の状態行が `- 状態: 完了`。`判断待ち`・`失敗`・状態行が無い・ほかの値・要点が読めないときは閉じない。「結果」などの自由文は読まない。
2. その最終報告が受理より後に書かれている（通常ファイルで、更新時刻が受理より後。リンクは辿らない）。
3. 入力待ち（`idle`）を 15 秒あけて 2 回続けて見る（その間に `idle` 以外を見たら数え直す）。
4. 画面の下 60 行にバックグラウンドのジョブの行（`waiting on N job(s)`・`waiting on N service(s)`・`Waiting for background job …`・`Stopped waiting · N background job(s) still running`）が無い。共通の条件で「完了と書く前にジョブを終わらせる」を求めていて、画面の判定は保険。

対象は、サーバーが受理して投入したペインだけ（`dispatch`・`dispatch_task` が `accepted: true` になったペイン）。利用者が自分で開いて使っているペインは対象にならない。`autoclose: false` で受理したペインと、`config.toml` の `[autoclose]`（`exclude_sessions`・`exclude_panes`。ペインの名前はコードに書かない）で外したセッション・ペインは閉じない。受理したときと別のペイン（tmux サーバーの再起動・エージェントの起動し直し）かもしれないとき、`asking`・`stalled`・`unknown` のときも閉じない。

閉じる手順は次の順。どれかが失敗したら閉じず、`closed: false` と理由を通知する（試し直さない。ペインのメモのログにも固定の文で残る）。

1. 最終報告を `<report_dir>/archive/<位置>-<unix 秒>.md` へコピーする（[ER §7](../architecture/er-config.md#7-最終報告ファイル)。0600・`archive/` は 0700・リンクを辿らない・同名は `-1`… の別名）。
2. メモ（現行メモ）を同じ名前の `.note.json` に書き出す（メモが無ければ作らない）。
3. 両方そろったのを確かめる。メモがあるのに `.note.json` が無ければ失敗（`archive_note_failed`）。
4. `pane_close` と同じ経路で閉じる。失敗したら 1・2 の控えを消す（元の最終報告は残る）。取り直したら作業中だった（`invalid_state`）ときは失敗にせず、入力待ちを数え直す。

閉じている間のペインは予約中で、`dispatch`（ペイン指定）は `invalid_state`（`details.state: "closing"`）、順番待ちは流れ込まない。閉じたペインは空き（`shell`）になり、順番待ちが自動で流れる。閉じるかどうかを決めたペインは対象から外れ、次に受理されるまで対象に戻らない。対象のペインが `working`・`asking`・`stalled` になった（利用者が続きを始めた）ときも外れる。

### 5.9 閉じたあとの `pane.idle_report`（Issue #180 仕様 4）

自動クローズの対象のペインは、`idle` になって最終報告が書けても、その時点では `pane.idle_report` を出さない。閉じるかどうかを決めたあとに **1 回だけ** 出す（`queue.closed` は無い）。送り先・署名・`Authorization`・再送・台帳は今までの `pane.idle_report` と同じ。対象でないペインは今までどおり、`idle` になって最終報告が書けた回ごとに出す。

```json
{"event": "pane.idle_report", "event_id": "evt_…", "session": "0", "pane": "T2", "pane_id": "%3",
 "note": {"from": "kana", "repo": "ousiassllc/swarm-console", "items": ["#172"], "next": ""},
 "report_path": "/tmp/swarm-console/reports/T2.md",
 "summary": {"ok": true, "status": "完了", "what_done": "…", "result": "PR #180・CI 緑", "ask": "なし", "next": "なし", "truncated": false},
 "state_changed_at": "2026-12-03T10:00:00Z",
 "queue_id": "q_0123456789abcdef0123456789abcdef", "status": "完了", "closed": true, "close_reason": "done",
 "report_archive": "/tmp/swarm-console/reports/archive/T2-1780000000.md",
 "note_archive": "/tmp/swarm-console/reports/archive/T2-1780000000.note.json"}
```

今までの項目（`event`〜`state_changed_at`。FR-STATE-3）に次を足す。対象でないペインの件にも同じ項目が付く（`closed: false`・`close_reason: "not_target"`・`queue_id`・控えのパスは `""`）。

| 項目 | 内容 |
|------|------|
| `queue_id` | `dispatch_task` の依頼。`dispatch` で受理したペイン・対象でないペインは `""` |
| `status` | 要点の状態行（`summary.status` と同じ。読めない・無いときは `""`） |
| `closed` | 閉じたか |
| `close_reason` | `done`（閉じた）・`status_pending`・`status_failed`・`status_missing`・`status_unknown`・`unobservable`（ジョブ行を読めないエージェント）・`archive_report_failed`・`archive_note_failed`・`close_failed`・`not_target` |
| `report_archive`・`note_archive` | 閉じる前に控えを置いたパス（サーバーが組み立てたものだけ）。閉じなかったとき・メモが無いときは `""` |

`state_changed_at` は入力待ちを見始めた時刻、`event_id` は同じペイン・同じ受理で変わらない値。最終報告の本文は載せない（要点の `summary` だけ。各値 1,000 字まで）。足りないときは受け手が `report_read` で読む。`comment`・`task`・`head`・`cwd`・トークン・`url`・署名の鍵も載せない（NFR-SEC-18）。形は固定で、再送・再起動後も 1 バイトも変わらない。
