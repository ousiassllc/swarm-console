# ER / データモデル 改訂履歴

[ER / データモデル](er.md) の改訂履歴。

| 版 | 日付 | 変更内容 | 変更理由 |
|----|------|---------|---------|
| 1.0 | 2026-10-31 | 新規作成 | 初版 |
| 1.1 | 2026-11-01 | §5.1 `setup` による書き戻し、`config.toml` の区分を更新 | Issue #5 |
| 1.2 | 2026-11-01 | `config.toml` に `update_check`・`update_check_interval` を追加 | Issue #7 |
| 1.3 | 2026-11-01 | `config.toml` に `update_auto` を追加。§8 自己更新のファイル（`.old`・`.update-pending`・`.update-failed`）を追加 | Issue #7（自己更新で確定） |
| 1.4 | 2026-11-01 | 300 行超過ファイルを分割（§3〜§8 を er-runtime.md・er-config.md へ移動）。内容の変更なし | Issue #3 |
| 1.5 | 2026-11-01 | `config.toml` に `usage_check`・`usage_interval` を追加。実行時の状態（`Snapshot`・`HOST_STATE`）にレポートに足す値を追加 | Issue #21〜#25 |
| 1.6 | 2026-11-02 | §5 config.toml：検証表に `config` が実際に拒否する値（`sessions` の名前・`tmux_socket`・`title_prefix`・期間の下限・`allowed_roots` の空配列・`listen_addr` のゾーンとポート・`agents.<name>` の検証）を追加し、`AGENT_CONFIG` に `status_line_re`・`border_re` を追加。実装は変えない | Issue #45 |
| 1.7 | 2026-11-02 | §7 最終報告の存在判定を、シンボリックリンクを辿らず「無し」とする（P-30 と揃える） | Issue #55 |
| 1.8 | 2026-11-02 | §5 config.toml の検証表：`default_lang`・`report_dir` の行を追加、`pane_names` にキーの形（`<セッション>:<ウィンドウ>.<ペイン番号>`・`sessions` に含まれる）を追加し、`%` 始まりは名前の規則（英字始まり）の帰結と直した。`~` は `~` 単体か `~/…`（`~user` 形式は不可）と直した。実装は変えない | Issue #62 |
| 1.9 | 2026-11-02 | §7 最終報告ファイル：パスとアーカイブ名の `<位置>` は `:`・`/`・`\` を `_` にする（実装の `reportBase` と同じ）と直し、例 `a/b:T1` → `a_b_T1.md` を足した。実装は変えない | Issue #74・#75（Issue #69 の仕様書側の追記） |
| 1.10 | 2026-11-02 | §5 config.toml の検証表：`agents.<name>` の `auth_file` は空文字不可（設定エラー）と追記した。実装は変えない | Issue #76 |
| 1.11 | 2026-11-02 | §5 config.toml の検証表：`listen_addr` は tailnet の IP ならポート 48120 だけ、ループバックはどのポートでも可と直した（`CheckListenAddr` のポート検査。P-73） | Issue #72 |
| 1.12 | 2026-11-02 | §3 tokens.toml に `allowed_sessions`（触れる tmux セッション。省略は `sessions` 全部）と検証・起動時の突き合わせを追加、§4 の `pos`（全体の位置とセッション内の位置）とセッションでの絞り込みを追記、§5 `sessions` に許可との関係と `default_session` は許可に使わない旨を追記、§7 最終報告ファイル名は全体の位置から付く（別セッションと衝突しない）と明記。全体 ER 図に `TOKEN`–`SESSION` を追加（FR-SESS） | セッション分割運用（許可セッションの分離） |
| 1.13 | 2026-11-03 | §2.2 PANE_NOTE に `origin`（`user` \| `agent`。ほかの値は `invalid_args`）と `started_by`（自由な文字列）を追加、要約に出す項目を増やし、§2.4 履歴の検索に `origin`・`started_by`（完全一致）を追記。既存のメモは移行しない（新しい項目は空のまま） | Issue #80 |
| 1.14 | 2026-11-03 | §5 config.toml に `file_get_roots`（既定は空）・`file_get_max_bytes`（既定 20 MiB、1〜100 MiB）を追加し、`denied_paths` は `file_get` の `path` にも効くと追記（P-91）。`setup` が触らない手書き専用のキーにも加えた。既存の config はそのまま動く | Issue #82 |
| 1.15 | 2026-11-04 | §5 config.toml（er-config.md）：`file_get_roots` の説明に、ペインの `cwd` が `/` やホームそのものなら `cwd` は許可に入れず、明示した根はそのまま許可と追記（P-91）。既存の config はそのまま動く | Issue #82 |
| 1.16 | 2026-11-05 | er-runtime.md：HOST_STATE に `mem`（`MemTotal`・`MemAvailable` から。P-93）、`usage` のアカウントに `reason`（P-94）を追記 | Issue #86・#87 |
| 1.17 | 2026-11-05 | er-runtime.md：HOST_STATE の `mem` は、`/proc/meminfo` を読めないときも `host` の他の値を残して取得できずにする（P-95） | Issue #86 |
| 1.18 | 2026-11-16 | §5 config.toml に `[webhook]`（`url`・`secret`・`token`・`max_attempts`・`retry_interval`・`timeout`。既定オフ）、永続ファイルの表と §9 に台帳 `webhook-state.json`（版 2：`server_start`・ペインごとの回・送る約束の outbox。FR-STATE-1〜7）を追加。既存の config はそのまま動く | Issue #93 |
| 1.19 | 2026-11-16 | §5 config.toml の `[webhook]` に、セッションごとの送り先の表 `[webhook.sessions."<名>"]`（キーは `[webhook]` と同じ。名前は `sessions` にあるものだけ）を追加。台帳 §9 の形は変えない | Issue #95 |
| 1.20 | 2026-11-19 | §9 webhook の台帳に `asked`（asking の回で `pane.asking` を作った印。ペイン ID → `event_id`。省略可なので版は 2 のまま）と、outbox に `pane.asking` の本文が入ることを追加。FR-STATE-9〜11 | Issue #111 |
| 1.21 | 2026-11-20 | §9 webhook の台帳に `watch`（受理を確かめられなかった指示の見張り。ペイン ID → `enter`・`retained`・`pid`。省略可なので版は 2 のまま。`watch` を持たない古い台帳もそのまま読める。古いサーバーは `watch` を無視して書き直すときに落とす）を追加。FR-STATE-12 | Issue #118 |
| 1.22 | 2026-11-21 | §2.2 PANE_NOTE に `model`・`thinking`（起動時に指定した値。指定があった項目だけ書く。`note_set` でも `pane_start` と同じ検査）を追加し、要約に出す項目に足した。既存のメモは移行しない（新しい項目は空のまま） | Issue #124 |
| 1.23 | 2026-11-22 | §3 tokens.toml の書き込みを、`tokens.toml.lock`（権限 600・同じフォルダ）への `flock` でプロセス間も直列化する旨に改訂（これまでは書き込みの直列化がプロセス内だけで、`token add`・`token revoke`・`pair` を同時に走らせると後の書き込みが先の変更を消した）。ロックを取れなければ書かずにエラー。tokens.toml の項目・権限は変えない | Issue #127 |
| 1.24 | 2026-11-22 | §5.1 の手書き専用のキーの列挙に `update_check`・`update_auto`・`usage_check` を足し、期間のキーは 9 つ全部（`update_check_interval`・`usage_interval` を含む）に直す（`internal/config/load.go` の全キーと合わせる） | Issue #132 |
| 1.25 | 2026-11-22 | §3 tokens.toml（er-runtime.md）：`token list` はロックを取らない（`tokens.toml.lock` を開かず作らない）旨に改訂。ロックするのは書く `token add`・`token revoke`・`pair`・`setup` だけ。tokens.toml の項目・権限は変えない | Issue #138 |
| 1.26 | 2026-11-22 | 永続ファイルの表に `tokens.toml.lock`（権限 600・中身なし・ロック専用。書く CLI だけが作る）を追加（これまで一覧に無く、設定フォルダの「書くファイル」から漏れていた） | Issue #141 |
| 1.27 | 2026-11-22 | ファイル一覧の最終報告の権限欄、§5 `config.toml` の検証表に `report_dir` の検査の行、§7 の書き手に、`report_dir` の起動時検査（自分の uid 所有・フォルダ・リンクでない・親フォルダの持ち主／書き込み権／リンクも根へ向かって検査。違えば起動拒否、権限だけなら 0700 に直す）を追加（#128 で入った実装を #137 で親フォルダへ広げた。P-122） | Issue #128・#137・#140 |
| 1.28 | 2026-11-22 | §5 `config.toml`（er-config.md）：`report_dir` は `/tmp/swarm-console` の下だけ（P-123）、親フォルダの検査はグループ書き込みを gid == uid のときだけ許す（gid != uid の 0775 は拒否。P-122）。NFR-SEC-20 を参照に足す | Issue #136・#143・#144 |
| 1.29 | 2026-11-28 | §5 `config.toml`（er-config.md）：`update_check_interval` の既定を `24h` から `6h` にした変更（1f45e3a）を改訂履歴に補う。本文は変えない | Issue #79（記録の補完は Issue #163） |
| 1.30 | 2026-11-29 | §6 `profiles.toml`（er-config.md）：ER 図の PROFILE に `inherit_common`、初期値の toml に `[profile.merge]`（`inherit_common = false`）と共通の条件 8（`## 要点` ブロックの指定）、検証表に `merge` は必須にせず無ければ組み込みを使うこと・`inherit_common` の検証・`inherit_common = false` の必須条件の判定基準を追加。§7 最終報告ファイル：書き手の条件（先頭に `## 要点`）と、件を作るとき・`report_read` での要点のパース、§9 の `payload` に `summary` が入ること | Issue #175・#176 |
| 1.31 | 2026-11-29 | §10 順番待ち `queue.json`（er-runtime.md。`dispatch_task` の待ち・予約中・失敗した依頼と、作業中の重複判定の記録）を追加し、ファイル一覧に足す。書き込みは `notes.json` と同じ方式で、`~/.local/share/swarm-console` の下（NFR-SEC-14 の範囲内） | Issue #177 |
| 1.32 | 2026-11-29 | §10 `queue.json`（er-runtime.md）：`entries[]` に `pane_local`・`sending_at`・`resends`、`reason` の値（`close_failed`・`interrupted`）を追加し、再起動時の `starting` の整理と再送の規則を足す（FR-DIS-17・18）。§9（er-config.md）：outbox の件に `queue.started`・`queue.failed`（`payload` は `queue_id`・位置・`repo`・`skill`・`issues` か `pr`・`title`・`reason`・`at` だけ）も入ることを足す（FR-STATE-14・15） | Issue #177 |
| 1.33 | 2026-11-29 | §10 `queue.json`（er-runtime.md）：`closable[]`（自動クローズの対象。ペインごとに 1 件。idle に戻った時点の tmux サーバーの起動時刻とエージェントの pid を持つ）と、`active[]` に依頼の識別（`repo`・`skill`・`issues`・`pr`・`title`）を追加（FR-DIS-20）。§7（er-config.md）：`archive/` に、自動クローズが閉じる前に最終報告のコピーとメモの書き出し（`.note.json`）を置く。§9（er-config.md）：outbox に `queue.closed`（`payload` は `report_archive`・`note_archive` のパスを含む）も入る（FR-STATE-16） | Issue #177 |
| 1.34 | 2026-12-03 | §10 `queue.json`（er-runtime.md）：`active[].no_autoclose`、`dispatch` の受理も `active` に入る（`queue_id` 空）、`closable` は決めたら外す。§5 `config.toml`（er-config.md）：`[autoclose]`。outbox の自動クローズの件は `pane.idle_report`（Issue #180） |
| 1.35 | 2026-12-04 | §2.2 PANE_NOTE（notes.json）：`accepted_via`（`task`・`manual`。サーバーが受理したときに書く。`note_set` では書けない）。§10 `queue.json`（er-runtime.md）：`dispatch` の受理は `active`・`closable` に入れない（前の `closable` を外すだけ。`queue_id` 空の記録は作らない）。§5 `config.toml`（er-config.md）：`[ops] manual_dispatch_clients`（手書き専用） | Issue #180（P-132） |
| 1.36 | 2026-12-04 | §10 `queue.json`（er-runtime.md）：`closable[].held`・`pending_reports`（置いた `pane.idle_report` を、決める前に外れたら出す）。`active` は一覧が空のスナップショットでは外さない。§6（er-config.md）：`profiles.toml` の初期値の見本を `profiles.default.toml` に合わせた | PR #181 の独立レビューの指摘（Issue #180） |
| 1.37 | 2026-12-05 | §5 `config.toml`（er-config.md）：`[ops] autoclose_hold_limit`（置いた `pane.idle_report` を自動クローズが決めるまで待つ上限。既定 5m。下限 30s。30s より短い値・書式の間違いは起動拒否）。§10 `queue.json`（er-runtime.md）：`held_at` の上限が設定になった | PR #181（Issue #180） |
| 1.38 | 2026-12-05 | §10 `queue.json`（er-runtime.md）：`closable` に `resumed`・`timed_out`。置いた通知は動き出しただけでは外さない。`wait_timeout` は対象に残す。§5 `autoclose_hold_limit`・config.toml.example の説明を合わせた | PR #181（Issue #180） |
| 1.39 | 2026-12-05 | §5 `config.toml`（er-config.md）：`[ops] autoclose_hold_limit` の下限 `30s`（`30s` ちょうどは通し、より短い値は起動拒否）。deployment.md §8・config.toml.example も合わせた | PR #181（Issue #180） |
| 1.39 | 2026-12-09 | §11 通知先のマスター `swarm-console.db`（er-runtime.md。SQLite。`notify_destinations`）。§10 `queue.json`：`entries[]`・`active[]` に `notify_id`。§2.2 PANE_NOTE：`notify_to`（サーバーだけが書く）。§9（er-config.md）：outbox の件に `dest` | Issue #195 |
| 1.40 | 2026-12-12 | §5 `config.toml`（er-config.md）：`plugin_dir_roots`（`dispatch_task` の `plugin_dir` を置いてよい根。既定 `~/.nefos-base/skills/`）。§10 `queue.json`（er-runtime.md）：`entries[]` に `prs`・`plugin_dir`・`front`、`active[]` に `cwd`・`plugin_dir`、トップに `plugin_panes`（plugin つきで起動したペイン）、`closable[]` も `cwd`・`plugin_dir` を持つ。重複の鍵に `prs`（`pr-batch`）。いずれも省略可で、無い `queue.json` はそのまま読める | Issue #199〜#203 |
| 1.41 | 2026-12-15 | §11 通知先のマスター（er-runtime.md）：`secret` の列（署名の鍵。書き込み専用）、`user_version` 2 | Issue #197 |
| 1.42 | 2026-12-15 | §6 `profiles.toml`（er-config.md）：組み込みの `merge-sweep`（ベースへのマージを許さない条件。`omit_common` なし・必須ではない）。§10 `queue.json`（er-runtime.md）：`prs`・`profile`・重複の鍵に `merge-sweep` | Issue #216 |
| 1.43 | 2026-12-17 | §6 `profiles.toml`（er-config.md）：組み込みの `pr-flow`（マージ禁止のまま）・`pr-flow-merge`（共通のマージ禁止の 1 行だけ `omit_common` で外し、通常マージだけを許す）。§10（er-runtime.md）：重複の鍵に `pr-flow` の `pr` | Issue #224 |
| 1.44 | 2026-12-24 | §10 `queue.json`（er-runtime.md）：`issues` の無い `bug-fix-wt` の重複の鍵は `comment:<sha256 hex>` | Issue #240 |
| 1.45 | 2026-12-24 | §10 `queue.json`（er-runtime.md）の例：`model`・`thinking` を外した（省略した依頼には保存しない） | Issue #244 |
| 1.46 | 2026-12-28 | §2.2：`dispatch_task` の `note` がメモのキーを書く。§10 `queue.json`（er-runtime.md）：`entries[]` に `note_given`・`server_start`、`active[]` に `noted` | Issue #253 |
| 1.47 | 2026-12-28 | §10 `queue.json`（er-runtime.md）：`impl` の重複の鍵は `comment:<sha256 hex>`、`resolve-conflicts` は `pr` | Issue #254 |
| 1.48 | 2027-01-01 | §11 通知先のマスター（er-runtime.md）：`token` の列（`Authorization` のトークン。書き込み専用）、`user_version` 3 | Issue #262 |
| 1.49 | 2027-01-01 | 300 行の上限のため、§6 profiles.toml を er-config.md から er-profiles.md へ移動。内容の変更なし | Issue #257 |
| 1.50 | 2027-01-01 | er-runtime.md §10：置いた通知を出す時機（手の `dispatch` は貼る直前）、受理を確かめきれない依頼の予約 | Issue #258・#261 の独立レビューの指摘 |
| 1.51 | 2027-01-02 | §3 tokens.toml（er-runtime.md）に `notify_id`（トークンごとの通知先）。300 行の上限のため、改訂履歴を er.md から er-history.md へ移動 | Issue #198 |
| 1.52 | 2027-01-02 | queue.json の `notify_id`（er-runtime.md §10）・ペインのメモの `notify_to`（er.md）に、依頼の `notify_id` が無ければトークンの通知先が入ることを追記 | Issue #198 |
| 1.53 | 2027-01-02 | §3 tokens.toml（er-runtime.md）：`token revoke` は `notify_id` も消す | Issue #198 |
