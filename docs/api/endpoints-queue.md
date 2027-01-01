# API 仕様：順番待ちのツール・スイープの待ち・plugin_dir

[API 仕様](endpoints.md) の続き。§5.7 `dispatch_task` と順番待ちのうち、スイープの待ち（Issue #199）・`plugin_dir`（Issue #203）・`queue_list`・`queue_get`・`queue_move_front`（Issue #201）・`pane_reserve`（Issue #234）・`sweep_status`（Issue #200）・`queue_cancel`・順番待ちの自動消化・イベント・保存を定める。`dispatch_task` 本体は [API 仕様：レポート・指示](endpoints-task.md#57-dispatch_task-と順番待ちissue-177) にある。改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール（続き）

### 5.7 `dispatch_task` と順番待ち（続き）

#### スイープの待ち（Issue #199）

`issue-sweep`・`refine-sweep`（スイープ系）は、作業フォルダのメインのリポジトリの `.sweep/lock` で多重起動を止める（2 時間以内のロックがあれば「他セッションが sweep 実行中」と出してすぐ終わる）ので、サーバーが同じ `repo` のスイープを 1 本ずつ流す。

- 同じ `repo`（大文字小文字を区別しない）のスイープ系の依頼が `starting`・作業中（受理したペインが `idle`・`shell` に戻る、またはペインが消えるまで）のあいだ、スイープ系の `waiting` は流さず順番待ちに残す。前のスイープが終わった次の観測（スナップショット・待ちの変化）で空く。空きペインがあっても流さない。
- **「あとから来た依頼が追い越さない」の例外**：止められているスイープ系の後ろにいる、ほかの依頼（スイープ系でない・別の `repo`）は、空きがあれば先に流す。スイープ系でない依頼は止められない。止められているのが `front: true`・`queue_move_front` で先頭へ入れた依頼でも同じ（先頭でも前のスイープが終わるまで流れない）。
- `queue_list`・`queue_get` の `waiting` の依頼に `held_by`（止めている先のスイープ系の依頼の `queue_id`）が付く。止められていなければ付かない。
- `skill` が異なっても（`issue-sweep` と `refine-sweep`）同じ `repo` なら 1 本ずつ。重複の鍵（`repo`＋`skill`＋`issues`）は変わらない。

#### `plugin_dir`（Issue #203）

- 起動：`shell` のペインから起動するとき（`agent` は `claude` だけ）、`start_command` の末尾に ` --plugin-dir '<検証済みの実パス>'` を付ける（`StartOptions.PluginDir`）。`idle` のペインは起動済みなので付けない（plugin は起動してから読ませられない）。`pane_start`・`dispatch` には `plugin_dir` 引数は無い。
- 空きペイン：専用のペイン（`pane_reserve`）は選ばない。`shell` は常に空き。`idle` は、依頼に `plugin_dir` が無ければ plugin なしで起動したペインだけ、あれば同じ `plugin_dir` で起動したペインだけを空きとみなす。どの `plugin_dir` で起動したかは、`dispatch_task` が受理した依頼が `plugin_dir` つきで、そのペインが `idle` に戻った時点で `queue.json` の `plugin_panes` に覚える（エージェントの pid・tmux サーバーの起動時刻が違えば別のペイン扱い。`shell` に戻る・消えると外す。[ER §10](../architecture/er-runtime.md#10-順番待ちqueuejson)）。
- 重複の鍵に `plugin_dir` は入れない。`skill` の検証と `profile` の対応は素の名前のまま（plugin の名前は `command` の 1 行目にだけ入る）。

#### `queue_list`（`/report`・`/ops`）

引数なし。許可セッションの依頼を順番待ちの並び（作った順。`front: true`・`queue_move_front` で先頭へ入れた依頼は `waiting` の先頭側）で `{"queue": [...]}` に入れて返す。1 件は `queue_id`・`position`（`starting` を先に、そのあとに `waiting` を流れる順に数えた順番。1 から。`failed` は付かない。先頭へ入れた依頼も `starting` は追い越さない）・`queued_at`（RFC 3339）・`repo`・`skill`・`issues`（Issue 番号のある依頼だけ。`merge-closeout`・`pr-batch`・`merge-sweep`・`pr-flow`・`resolve-conflicts` と、`impl`、`issues` を省略した `bug-fix-wt`・`refine-sweep`・調査系のような Issue 番号の無い依頼ではキーが無い）または `pr`（`pr-flow`・`resolve-conflicts`）または `pr`＋`head`（`merge-closeout`）または `prs`（`pr-batch`）・`title`・`state`・`held_by`（止められている `waiting` のスイープ系の依頼だけ。前の依頼の `queue_id`。無ければ出さない）。`state` は `waiting`・`starting`（予約から受理まで）・`failed` だけで、受理された依頼は載らない（ペインの `state` が `working`）。`comment` 全文は載せない。

`note` を渡した依頼（Issue #253）は、各項目に `note`（[`dispatch_task` の `note`](endpoints-task.md#57-dispatch_task-と順番待ちissue-177) を重ねた項目）が付く。受理されて作業中の間は、`queue` とは別の配列 `accepted`（受理した順。無ければ配列ごと省く）に `queue_id`・`queued_at`・`repo`・`skill`・`issues` または `pr`・`head`・`prs`・`title`・`state: "working"`・`pane`・`note` を出す。記録を持つのは、受理したペインが `idle`・`shell` に戻る・消えるまで。`note` の無い依頼の出力は変わらない。

#### `queue_get`（`/report`・`/ops`）

`queue_id`（必須。`q_` ＋ 32 桁の小文字 hex。形違いは `invalid_args`）の依頼を 1 件返す。`queue_list` の項目（`prs`・`held_by` を含む）に、`session`・`base`・`comment` 全文・`agent`・`cwd`・`model`・`thinking`・`profile`・`command`・`task`・`pane`（`starting`・`failed` のとき）・`failed_at`・`reason`（`failed` のとき）を足す。無い・許可外のセッションの依頼・受理されて一覧から外れたものは `not_found`。ただし `note` を渡した依頼は、`note` が付き、受理されて作業中の間も引ける（`queue_list` の `accepted` の 1 件に `session` を足した項目だけ。`task`・`agent` などは持たない）。

#### `queue_move_front`（`/ops` のみ。Issue #201）

`queue_id`（必須。形違いは `invalid_args`）の `waiting` の依頼を、`waiting` の先頭へ移す（`front: true` で入れた依頼よりも前。手で「先頭に回す」操作なので、先に先頭へ入れた依頼より先に流す）。移した依頼は `front` が立ち、あとから `front: true` で入れる依頼はその後ろに入る。順番待ちの先頭を変えるだけで、走っている依頼・`starting` は追い越さない（`position` は `starting` のあと）。同じ `repo` の先のスイープに止められている依頼（`held_by`）は、先頭へ移しても前のスイープが終わるまで流れない。移したあと、先頭の待ちを先に流せるか調べる。

```json
{"ok": true, "queue_id": "q_...", "position": 1}
```

| 拒否 | エラー |
|------|--------|
| `starting`・`failed` | `invalid_state`（`details.state`・あれば `details.pane`） |
| 受理済みで作業中 | `invalid_state`（`details.state` は `working`・`details.pane`） |
| 無い・許可外のセッションの依頼 | `not_found` |
| `queue_id` の形違い・省略 | `invalid_args` |

#### `sweep_status`（`/report`・`/ops`。Issue #200）

`queue_id`（必須。形違いは `invalid_args`）のスイープ系（`issue-sweep`・`refine-sweep`）の依頼について、その依頼の `cwd` のメインのリポジトリ（`git -C <cwd> rev-parse --path-format=absolute --git-common-dir` の親）の `.sweep/` を読んで、issue を進める順と状態を返す。読むだけで書かない。読むのは `.sweep/` の `state.json`・`queue.txt`・`metrics.jsonl` の 3 つだけ（`.sweep/` はリンクでないディレクトリ。ルートを越えない読み方）。`session` 引数は取らない（依頼の `session` が許可セッションに入るものだけ）。

| ファイル | 読み方 |
|---------|--------|
| `state.json` | `phase`（必須・非空の文字列）・`started_at`（必須・RFC 3339）。`mode`・`parallel`・`queue_total`・`processed_count`・`pr_number`・`updated_at` は任意（無ければ `null`）。壊れた JSON・どれかの項目の型違い・必須項目が無い・ファイルが無い・64 KiB 超は `found: false` |
| `queue.txt` | 1 行 1 バッチ（`12,13,14`）。空行は読み飛ばす。形が違う行があれば（64 KiB 超も）`found: false`。ファイルが無ければ `queue` は空（`metrics.jsonl` が無ければ `done` も空） |
| `metrics.jsonl` | 末尾 1,000 行（最大 1 MiB）から。`ts` が `started_at` 以後・`source` が `refine` で始まらない・`issues`（配列）と `status`（文字列）がある行だけを `done` に（古い順）。読めない行は読み飛ばす |

```json
{"ok": true, "found": true, "phase": "implement", "mode": "single-pr", "parallel": 5, "queue_total": 4, "processed_count": 1,
 "queue": [[142], [137]],
 "done": [{"issues": [135, 136], "status": "integrated", "pr": null, "at": "2026-12-12T01:23:45Z"}],
 "pr": null, "updated_at": "2026-12-12T01:30:00Z"}
```

| 項目 | 内容 |
|------|------|
| `phase`・`mode`・`parallel`・`queue_total`・`processed_count`・`updated_at` | `state.json` の値。`phase` 以外は無ければ `null` |
| `queue` | `queue.txt` の残り（進める順。1 バッチ 1 要素の issue 番号の配列） |
| `done` | 終わったバッチ。`issues`・`status`・`pr`（`pr_number`。無ければ `null`）・`at`（`ts`） |
| `pr` | `--single-pr` の最後の PR（`state.json` の `pr_number`。まだ無ければ `null`） |

`{"ok": true, "found": false}` を返すとき：その依頼がまだ受理されていない（`waiting`・`starting`・`failed`）・前のスイープの残り（`state.json` の `started_at` が、その依頼を受理した時刻の 1 分前より前）・`cwd` が記録に無い（この項目を持つ前に受理した古い記録）・`cwd` が git のリポジトリでない・`.sweep/` が無い・読めない・形が違う。エラーは、スイープ系でない依頼が `invalid_args`（`details.field` は `queue_id`）、無い・許可外のセッションの依頼が `not_found`。引けるのは、`queue.json` の `entries`（`waiting`・`starting`・`failed`）・受理済みで作業中（`active`）・`idle` に戻って自動クローズを決める前（`closable`）の依頼で、ペインを閉じた（自動クローズ・手で閉じた）あと・`queue.json` から外れたあとは `not_found`。

#### `pane_reserve`（`/ops` のみ。Issue #234）

ペインを**専用**（利用者が手で使うペイン）にする・外す。専用のペインには `dispatch_task` の依頼を流さない。`autoclose.exclude_panes`（自動クローズだけを外す指定。意味は変えない）とは別の指定。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `pane` | string | 必須 | 位置（`T1`・`work:B2`）または tmux ID（`%12`） |
| `reserved` | boolean | 必須 | `true` で専用にする、`false` で外す。省略・真偽値以外は `invalid_args`（`field: "reserved"`） |
| `session` | string | 任意 | [§4.1](endpoints.md#41-session-引数と許可セッション) |

```json
{"ok": true, "pane": "T1", "reserved": true}
```

- 応答は `ok`（常に `true`）・`pane`（解決したペインの位置。`pane` に `%12` を渡しても位置で返す）・`reserved`（いまの指定）の 3 項目。すでにその状態なら何も変えず、同じ応答を返す。ペインが解けなければ `pane_not_found`。
- **流さない**：専用のペインは、`shell` でも条件の合う `idle` でも、`wait` の有無・`skill` によらず、空きペインとして選ばない（次の空きへ進む）。空きが専用のペインだけのときは、`wait: true` は順番待ち（`waiting`）に入り、`wait: false` は空きが無いときと同じ `no_free_pane` を返して何も入れない。
- **動いている依頼は止めない**：`starting`・作業中（`working`・`asking`・`stalled`）の依頼は、専用にしても止めず、送らずに戻すこともしない。次の依頼から入らない。
- **外すと流れる**：専用を外すと、待っていた依頼を流せるかを見直す（順番待ちの自動消化。`shell`・条件の合う `idle` なら流れる）。
- **自動クローズしない**：専用のペインは自動クローズの対象にしない。すでに対象になっていたペインを専用にしたら対象から外す（閉じない。置いていた `pane.idle_report` は `superseded` で出す）。専用を外しても、次に `dispatch_task` が受理するまで対象には戻らない。閉じている最中のペインは止めない。
- **手の操作はそのまま**：位置を指定する操作（`dispatch`・`send_text`・`send_escape`・`pane_start`・`pane_close`・`pane_tail`・`ask_pick` など）は、専用のペインにもこれまでどおりできる。
- **保存**：専用のペインは `queue.json` の `dedicated_panes`（[ER §10](../architecture/er-runtime.md#10-順番待ちqueuejson)）に、セッション名とセッション内の位置（固定名なら固定名）で保存する。再起動しても残り、実行中の変更はすぐ効く（再起動は要らない）。保存に失敗したら変えず、`internal` を返す。
- `panes_status`（と `report` の `json` の `panes`）の各ペインに、専用のときだけ `reserved: true` が付く（専用でなければキーなし。[endpoints-pane.md](endpoints-pane.md)）。指定が1つも無いときの動きは、これまでと変わらない。
- 呼ぶ側は、`tools/list` に `pane_reserve` があるかで、この版かを見分ける。

#### `queue_cancel`（`/ops` のみ）

`queue_id`（必須）の依頼を取り消す。消せるのは `waiting` と `failed`。`failed` を消すと、その鍵はすぐ重複判定から外れる（消していない `failed` は 7 日残る）。

```json
{"ok": true, "canceled": true, "queue_id": "q_..."}
{"ok": false, "canceled": false, "queue_id": "q_...", "state": "starting", "pane": "T1"}
```

`starting`（`state: "starting"`）と、受理されてペインが作業中（`working`・`asking`・`stalled`。`state: "working"`）の依頼は消さず `ok: false`。`pane` は予約中・作業中のペインの位置。動いている omp には何も送らない（Esc も送らない）。無い・許可外のセッションの依頼は `not_found`。

#### 順番待ちの自動消化・再送・再起動

- 空きペインが無いときの `waiting` は、ペインが空いたら（スナップショットを作るたびの観測、または待ちの変化で）自動で流れる。同じセッション・同じエージェントの待ちは作った順で、1 つのペインに流れる依頼は 1 件だけ。サーバーの起動時にも 1 回流す。GitHub には問い合わせない（FR-DIS-16）。
- `accepted: false` は、そのペインを閉じて 1 回だけ再送する。再送の回数（`resends`）は `queue.json` に保存し、再起動で戻らない。再送も失敗したら `failed` にしてペインを空きに戻し、次の待ちを流す。同じ依頼を並べ直さない。閉じようとしたらペインがもう作業中（`working`・`asking`・`stalled`）なら、重ねて送らず受理として扱う（FR-DIS-17）。
- 受理を確かめきれないとき（`accepted: null`）は失敗と扱わない。作業中と読めれば作業中の依頼にし、画面が読めなければ `starting` のままペインを空けずに持ち、読めたら確かめ直す（受理・再送・`failed` のどれかに決まる）。受理待ちの終わりに `idle` で会話の記録にも無ければ（送れていない根拠）、`accepted: false` と同じく閉じて再送し、駄目なら `failed`（`not_accepted`。指示は入力欄から捨てる）。詳しくは [`dispatch_task`](endpoints-task.md#57-dispatch_task-と順番待ちissue-177)（Issue #258）。
- 再起動のとき `starting` だった依頼：送り始めていなければ `waiting` に戻し、送り始めていてペインが作業中なら受理済み、それ以外（`idle`・`shell`・`unknown`・ペインなし）は送ったか確かめられないので再送せず `failed`（`reason: interrupted`）にする（FR-DIS-18）。

#### イベント（`queue.started`・`queue.failed`）

流れ始めたとき（ペインを予約して送り始めた。再送では増やさない）に `queue.started`、`failed` になったときに `queue.failed` を出す（FR-DIS-19）。ログには常に出す（`queue_id`・`pane`・`failed` は `reason`）。`[webhook]` を設定していれば、`pane.idle_report`・`pane.asking` と同じ送り先（依頼の `session` の `[webhook.sessions."<名>"]`、無ければ `[webhook]`）・署名・`Authorization`・再送・台帳で、依頼ごと・イベントごとに 1 件 POST する（FR-STATE-14・15。P-128）。`event_id` は `event` と `queue_id` から決まり、再送・再起動後も本文は 1 バイトも変わらない。

```json
{"event": "queue.failed", "event_id": "evt_…", "session": "0", "pane": "T2", "pane_id": "%3",
 "queue_id": "q_0123456789abcdef0123456789abcdef", "repo": "ousiassllc/swarm-console", "skill": "issue-sweep",
 "issues": [172, 173], "pr": 0, "title": "swarm-console issue-sweep #172 #173", "reason": "not_accepted", "at": "2026-11-29T01:00:00Z"}
```

| 項目 | 内容 |
|------|------|
| `event` | `queue.started` か `queue.failed` |
| `pane`・`pane_id` | セッション内の位置（`T2`。固定名があればそれ）と tmux のペイン ID（`%3`）。`pane.idle_report` と同じ |
| `issues`・`pr` | `issues` は Issue 番号の無い依頼（`merge-closeout`・`pr-batch`・`merge-sweep`・`pr-flow`・`resolve-conflicts`・`impl`、`issues` を省略した `bug-fix-wt`・`refine-sweep`・調査系）では `[]`、`pr` は `merge-closeout`・`pr-flow`・`resolve-conflicts` 以外のとき `0`（`pr-batch`・`merge-sweep` の対象の PR（`prs`）は通知に載せない。呼び出し側が `queue_id` で覚える） |
| `reason` | `queue.failed` の固定の理由コード：`not_accepted`（再送しても受理されない）・`close_failed`（再送の前にペインを閉じられない）・`interrupted`（再起動のとき、送ったか確かめられなかった）・送信のエラーコード（`tmux_error` など）。`queue.started` は `""` |
| `at` | 流れ始めた・`failed` になった時刻（RFC 3339・UTC） |
| 載せないもの | `comment`・`task`・`note`・`head`・`cwd`・最終報告・トークン・`url`・署名の鍵（全文は `queue_get` だけ。NFR-SEC-18） |

**決定事項（Issue #175・#177。P-130）**：（1）`queue_cancel` は `waiting` と `failed` を消せる（`starting` と、作業中の `working`・`asking`・`stalled` は消さない。前の「待ち中だけ消せる」「`failed` は消さない」は置き換え）。（2）自動クローズの対象のペインが `working`・`asking`・`stalled` になったら対象から外し、次に `dispatch_task` が受理した依頼が新しい対象になる。（3）`cwd` は必須で、`idle` のペインはいまの作業フォルダが `cwd` と同じときだけ空き（違えば次の空きへ。空きが無ければ待つ。`cd` は送らない）。（4）`comment` のどこにあっても単語としての `--base`・`--base=` は `invalid_args`。（5）`command` のトークンのどれかが `/merge-closeout` で `profile` が `merge` 以外ならエラー（`task`・`extra_rules` は見ない）。（6）再送の前の `pane_close` が `working`・`asking`・`stalled` で失敗したら受理として扱う。（7）`merge-closeout` に `base` を付けるとエラー。（8）`issues` は 20 個まで、`comment` 先頭の値なしフラグは 8 個まで。（9）`model`・`thinking` の既定は `agent` が `omp` のときだけ付ける（P-150 で置き換え：既定は付けず、省略した項目はエージェントの既定に任せる）。（10）`idle` のペインは、起動中のエージェントが依頼の `agent` と同じときだけ空き。（11）自動クローズの通知は `pane.idle_report` に足さず、別イベント `queue.closed` にする。（12）自動クローズの「バックグラウンドジョブ無し」は、画面の `waiting on N job(s)` 行で判定する。完了したペインの自動クローズと、閉じるかどうかを決めたあとの `pane.idle_report`（`closed`・理由・控えのパス。`queue.closed` は無い）は [§5.8・§5.9](endpoints-autoclose.md#58-自動クローズissue-177180) にある。

#### 保存・重複・保持

- 待ちは `~/.local/share/swarm-console/queue.json`（600。[ER §10](../architecture/er-runtime.md#10-順番待ちqueuejson)）に保存し、再起動で消えない。GitHub には問い合わせない。
- 重複の鍵は `repo`＋`skill`＋（`merge-closeout`・`pr-flow`・`resolve-conflicts` は `pr`、`pr-batch`・`merge-sweep` は `prs`、`issues` の無い `bug-fix-wt` と `impl` は `comment` の SHA-256、ほかは `issues`。`prs`・`issues` は順序なしで正規化）。`comment` のハッシュは、各行の前後の空白を落として空行を捨て、改行でつないだものから取る（前後の空白・空行だけの違いは同じ依頼。Issue #240）。`plugin_dir`・`front`・`title`・`base`・`head` は見ない。`comment` は `issues` の無い `bug-fix-wt` と `impl` のほかは見ない。待ち中・`starting`・作業中・`failed`（7 日以内）の同じ鍵は入れず `duplicate_request`。作業中の鍵は、受理したペインが `idle`・`shell` に戻る（またはペインが消える）まで持つ。`failed` は 7 日で消える。
