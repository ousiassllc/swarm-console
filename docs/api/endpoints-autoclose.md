# API 仕様：自動クローズと `queue.closed`

[API 仕様](endpoints.md) の続き。§5.7 `dispatch_task` と順番待ち（[endpoints-report.md](endpoints-report.md#57-dispatch_task-と順番待ちissue-177)）が受理したペインを、完了したときに自動で閉じる動きと、そのイベント。ツールは増えない（`pane_close` の経路を使う）。

改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール（続き）

### 5.8 自動クローズと `queue.closed`（Issue #177）

`dispatch_task` が受理して作業を終えたペインは、完了の 4 条件（5 分 idle・受理後の最終報告の更新・omp のログ停止とジョブ無し・質問中でもエラーでもない）をすべて満たしたときだけ、サーバーが `pane_close` と同じ経路（`/exit`・`cd ~`・`clear`。git は使わない。worktree とブランチは残る）で閉じる（FR-DIS-20〜22）。対象は `dispatch_task` が受理したペインだけで、手で `dispatch` したペイン・利用者が開いているペインは閉じない。止まっている（`stalled`）ペインも閉じない。判定の信号の表は [FR-DIS-20](../requirements/functional-report.md#自動クローズの判定fr-dis-20)。

- 閉じる前に、最終報告を `<report_dir>/archive/<位置>-<unix 秒>.md` へコピーし、メモを同じ名前の `.note.json` に書き出す（[ER §7](../architecture/er-config.md#7-最終報告ファイル)。0600・`archive/` は 0700・リンクを辿らない・同名は `-1`… の別名）。両方できたときだけ閉じる。できなかったときは閉じず、ログとペインのメモのログ（`note_get` の `log`）に固定の理由（`archive_report_failed`・`archive_note_failed`・`close_failed`・`refresh_failed`）を残し、1 分から倍の間隔（上限 30 分）で、5 回まで試し直す。
- 対象のペインが `working`・`asking`・`stalled` になったら（利用者が続きの作業を始めたなど）、対象から外す（`queue.json` の `closable` からも消える）。作業が終わって `idle` に戻っても前の依頼の対象には戻らず、閉じない。次に `dispatch_task` が同じペインへ受理した依頼が新しい対象になる。`unknown` は外さず、`idle` の数え直しだけになる。
- 閉じている間のペインは予約中で、`dispatch`（ペイン指定）は `invalid_state`（`details.state: "closing"`）、順番待ちは流れ込まない。閉じたペインは空き（`shell`）になり、順番待ちが自動で流れる。
- 閉じたら `queue.closed` を、依頼ごとに 1 件出す。ログ（`queue.closed`。`queue_id`・`pane`・`report_archive`・`note_archive`）には常に出し、`[webhook]` を設定していれば `queue.started`・`queue.failed` と同じ送り先・署名・`Authorization`・再送・台帳で POST する（FR-STATE-16。P-129）。`pane.idle_report` にパスを足さないのは、あの件は idle になった時点で本文を固定するため。

```json
{"event": "queue.closed", "event_id": "evt_…", "session": "0", "pane": "T2", "pane_id": "%3",
 "queue_id": "q_0123456789abcdef0123456789abcdef", "repo": "ousiassllc/swarm-console", "skill": "issue-sweep",
 "issues": [172, 173], "pr": 0, "title": "swarm-console issue-sweep #172 #173",
 "report_archive": "/tmp/swarm-console/reports/archive/T2-1780000000.md",
 "note_archive": "/tmp/swarm-console/reports/archive/T2-1780000000.note.json", "at": "2026-11-29T01:10:00Z"}
```

本文の項目は `queue.started` と同じ（`pane`・`pane_id`・`issues`・`pr` の規則も同じ）から `reason` を除き、`report_archive`（閉じる前に最終報告をコピーしたパス。サーバーが組み立てたもの。`pane_close` が移した元のファイル（別名）とは別にできる。中身は同じ）・`note_archive`（メモを書き出したパス。メモが無かったときは `""`）・`at`（閉じた時刻。RFC 3339・UTC）を足したもの。**最終報告・メモの中身は載せない**（パスだけ）。`comment`・`task`・`note`・`head`・`cwd`・トークン・`url`・署名の鍵も載せない（NFR-SEC-18）。形は固定で、再送・再起動後も 1 バイトも変わらない。
