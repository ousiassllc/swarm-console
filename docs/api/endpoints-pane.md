# API 仕様：ペインを見る・操作するツール

[API 仕様](endpoints.md) の続き。§5 ツールのうち、§5.1 見る（`panes_status`・`pane_tail`・`report_read`）と §5.2 操作する（`send_escape`・`pane_start`・`pane_close`・`file_get`・`dir_list`）を定める。§5.1 の `ask_card`・§5.2 の `ask_pick` は [API 仕様：質問カードを読む・答える](endpoints-ask.md) に、§5.2 の `send_text` は [API 仕様：ペインへテキストを送る](endpoints-send.md) に分けてある。

改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール

### 5.1 見る

`session`（任意）を取るツールの、省略の規則・ペインの解決・応答の絞り方は [API 仕様 §4.1](endpoints.md#41-session-引数と許可セッション) にまとめてある。下の表の `session` はどれも同じ意味。

#### `panes_status`

対象セッションの全ペインを 1 回で返す。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `session` | string | 任意 | 対象のセッション。省略は全セッションではなく、§4.1 の規則（許可が 1 つならそれ、そうでなければ `session_required`）。`sessions` にない名前は `invalid_args`、許可外は `session_forbidden` |

```json
{
  "at": "2026-10-31T22:10:05+09:00",
  "host": {"load1": 98.2, "mem_free_gb": 41.3},
  "layout": {"rows": 2, "cols": [4, 4]},
  "panes": [
    {
      "pos": "B4", "id": "%12", "agent": "omp", "state": "working",
      "title": "agent: funid #982", "cwd": "/mnt/nvme/ousiassllc/funid-sweep-982",
      "elapsed": "42m", "activity": "Running go test ./...",
      "changed_ago": "20s",
      "model": "anthropic/claude-opus-5-5", "thinking": "high",
      "note": {"from": "agent-b", "origin": "agent", "started_by": "かな", "repo": "ousiassllc/funid", "items": ["#982"], "next": "完了したら #983 を入れる", "model": "anthropic/claude-opus-5-5", "thinking": "high"}
    }
  ],
  "warnings": []
}
```

- `title` は tmux の `pane_title`。omp が tern の画面（TSP）を出しているペインは `""`（最後のフレームの JSON を出さない）。
- `agent` は `omp`・`claude`・`codex`・`null`。`activity` はエージェントがいま何をしているかの 1 行（取れなければ `null`。120 字で切ったペインにだけ、`note` のあとに `"truncated": true` が付く。切っていなければキーごと出さない）。`report` の JSON の `panes[]` も同じ。
- `note` はメモの要約（`from`・`origin`・`started_by`・`repo`・`items`・`next`・`model`・`thinking`・`accepted_via` だけ。空の項目は出さない。`accepted_via` は受理の経路 `task`・`manual`。Issue #180）。`origin` は `user`・`agent`（FR-NOTE-2）。メモがなければ `null`。
- `model`・`thinking` は、起動時に指定した値（`pane_start`・`dispatch`。メモの同じ値）。`changed_ago` の次、`note` の前に、トップレベルと `note` の両方に同じ値で出る。無ければキーごと出さない。`report` の JSON の `panes[]` も同じ。値はスナップショット（`snapshot_ttl`、既定 2 秒）から読むので、起動・`note_set` の直後は最大 `snapshot_ttl` 遅れて載る（`note_get` は即時。既存の `note` の要約と同じ挙動）。
- `plugin_dir` は、`dispatch_task` の `plugin_dir` で起動した `claude` のペインだけに付く（検証済みの実パス。`changed_ago` のあと、`note` の前。`report` の `json` の `panes` も同じ。Issue #210）。作業中でも `idle` に戻っても、エージェントが起動し直される（pid が変わる）まで付く。plugin なしで起動したペイン・`shell`・サーバーが起動を覚えていないペイン（手で起動したものなど）はキーごと出さない（`null` でも空文字でもない。呼び出し側は、キーが無ければ plugin なし（または不明）と読む）。
- `reserved` は、`pane_reserve` で専用にしたペイン（`dispatch_task` の依頼を流さない）だけに `true` が付く（`plugin_dir` のあと、`note` の前。専用でないペインはキーごと出さない。`report` の `json` の `panes` も同じ。Issue #234）。作業中でも `idle` に戻っても、外すまで付く（[endpoints-queue.md](endpoints-queue.md) `pane_reserve`）。
- `subagents` は、そのペインの `omp` が動かしているサブエージェントの一覧（Issue #220）。`state` が `running` のサブエージェントが 1 つ以上あるペインは、本体が入力待ちでも `state` を `working` で返す（全部終わったら本体の状態に戻る。`running` のまま `updated_at` が 45 分（`agent.SubagentStaleAfter`）より古いものは、`running` と数えず、`subagents[].state` も `stopped` で返す。Issue #222）。1 件以上あるペインだけに付く（`note` の次。`report` の `json` の `panes` には付かない）。サブエージェントのいないペイン・`omp` 以外のペイン・pid の分からないペインはキーごと出さない（`null` でも `[]` でもない。呼び出し側は、キーが無ければ「いない」と読む）。一覧は平らで、親子は `parent`（`omp` 本体の直下は `null`、孫は子の `id`）で表す。開始の古い順。1 件は `id`（一覧の中で一意）・`agent`（どのエージェントのサブエージェントか。`omp`・`claude`。ペインの `agent` と同じ）・`name`・`parent`・`state`（`running`・`done`・`aborted`・`error`・`stopped`）・`stage`・`pct`（`0`〜`100`。サブエージェント自身の進捗の報告。無ければ `null`）・`started_at`・`updated_at`（RFC 3339）・`elapsed_sec`（`running` は開始から今まで、ほかは開始から最後のやり取りまで）・`ctx_tokens`（最後のモデル呼び出しのトークン数）・`cost_usd`・`log`（会話の記録のパス）・`recent_file`（最後に書き換えたファイル。無ければ `null`）。`omp` のセッションの記録（`~/.omp/agent/sessions/<作業フォルダ>/<日時>_<id>/` の `.jsonl` と `changes.jsonl`）から読む。終わったもの（`done`・`aborted`・`error`・`stopped`）は、状態を変えたまま最後のやり取りから 10 分一覧に残り、過ぎると外れる。`omp` の再起動より前から止まっている記録は `stopped`（`running` にしない）。他のエージェントは `agent.SubagentProbe` を実装すれば同じ形で載る（`claude` は未対応。今は `agent` は常に `omp`）。
- `warnings[]` は `{"code": "layout_changed", "message": "..."}` の配列（コード：`layout_changed`・`tmux_unavailable`・`session_missing`・`pane_unreadable`）。
- `tmux_unavailable`（`panes` は空）は、ペインの一覧（`list-panes`）を読めなかったとき。一時的な失敗（1 回 3 秒の上限の超過、サーバーが混んでいて接続できない、応答の途中で切れた、プロセスを起動できない）は 200 ms あけて合わせて 3 回まで呼ぶので、そのぶん応答が遅れる（上限の超過が続くと約 9.5 秒）。それでも読めないときだけ返すので、一時的な不調が続けば tmux が動いていても返る（少しあとに呼び直す）。サーバーが居ない・`tmux` が無いなどは呼び直さない。呼び直すのは読み取りの `list-panes` だけで、`send-keys` などの書き込みは 1 回だけ。
- 応答は 1 つのセッションに絞る（§4.1）。`pos` はそのセッション内の位置（接頭辞なし。3 列×2 段なら `T1`〜`T3`・`B1`〜`B3`）、`layout` はそのセッションのペインから計算し、`host` は全体の負荷のまま。`host.mem_free_gb` は `/proc/meminfo` を読めないとき 0 になり、「空きが 0 GB」と区別する印はない（`report`・`host_status` の `mem.available` で見分ける。P-95）。`warnings` はそのセッションの分と全体の警告（`tmux_unavailable`）だけ。

#### `pane_tail`

1 ペインの最後の n 行を、枠線・TODO 表示・ステータス行を取り除いた本文だけで返す。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `pane` | string | 必須 | |
| `session` | string | 任意 | §4.1 |
| `lines` | int | 任意 | 既定 30、1〜200 |
| `raw` | bool | 任意 | `true` なら飾りも残す |

```json
{"pane": "B4", "lines": 30, "text": "...\n...", "truncated": false}
```

`unknown` のペインは飾りの除去をせず `raw` 相当で返す。`pane` は対象のセッション内の位置（接頭辞なし）。

omp が tern の画面（TSP。`capture-pane` が空）を出しているペインは、会話の記録から組み立てた画面（直近の指示・応答・`▸ <ツール>: <意図>`）を返す（`raw` でも同じ。飾りの行は付くが、`tsp;f;{…}` のフレームは出さない。[P-112](../architecture/decisions.md)）。

#### `ask_card` → [endpoints-ask.md](endpoints-ask.md#ask_card)

#### `report_read`

| 引数 | 型 | 必須 |
|------|-----|------|
| `pane` | string | 必須 |
| `session` | string | 任意 |

```json
{
  "exists": true, "path": "/tmp/swarm-console/reports/B4.md", "updated_at": "2026-10-31T22:01:00+09:00", "text": "...", "truncated": false,
  "summary": {
    "ok": true,
    "status": "完了",
    "what_done": "#172 の修正を入れ、PR #174 を出した",
    "result": "PR #174、head 4eda7cda6d65b8032c3951b2a6c9505108f0a711、CI pass",
    "ask": "なし",
    "next": "レビュー待ち",
    "truncated": false
  }
}
```

`summary` は、最終報告の先頭にある `## 要点` ブロック（キーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」。無いときは「なし」。書式は [機能要件 FR-R4](../requirements/functional.md)）を読んだもの。JSON のキーは `what_done`（やったこと）・`result`（結果）・`ask`（悠太さんに聞きたいこと）・`next`（次の一手）。任意のキー「状態」（`- 状態: 完了` などの状態行。この行だけは箇条書きの記号の無い `状態: 完了` も受ける。Issue #180）があれば `status` に値をそのまま入れる（無ければ `""`。`ok: true` のときは項目を省かずに必ず出す。2 回書かれた・値が空なら `malformed_key`）。`text` は今までどおり全文（20,000 字まで）で、`summary` は `text` と同じ 20,000 字の窓の中だけを読む。

- 各値は 1,000 字まで。超えたら切って `summary.truncated: true`（値は足さない）。
- 読めなかったときは `"summary": {"ok": false, "error": "<理由>"}` だけで、値は 1 つも入れない（作らない・推測しない）。`error` は固定の語：`missing_block`（`## 要点` が窓の中に無い。窓の外にあるときを含む）・`truncated_block`（ブロックが窓の終わりまで続き、終わりが読めない）・`missing_key`（4 つのキーのどれかが無い）・`malformed_key`（未知のキー・同じキーの重複・`- キー: 値` の形でない行・空の値）。
- ブロックは `## 要点` の行から、次の空行か次の見出し（`#` で始まる行）まで。行は `- キー: 値`（`*` も、`:` は全角も可）で、キーは 4 つを 1 回ずつ。コードブロックの中の見出しは数えない。
- 要点は報告ファイルだけから読む。GitHub には問い合わせない。ファイルはシンボリックリンクを辿らずに開く（`O_NOFOLLOW`。P-30）。

ファイルがなければ `{"exists": false}`（`summary` も付かない）。`path` のファイル名は、セッション内の位置ではなく全体の位置から付く（既定セッションは `T1.md`、それ以外の `1:T1` は `1_T1.md`。ER §7）ので、別のセッションのファイルは衝突しない。

### 5.2 操作する（`/ops` のみ）

共通の返り値：`{"ok": bool, "state": "...", ...}`。操作後の状態はスナップショットを取り直した結果。

#### `ask_pick` → [endpoints-ask.md](endpoints-ask.md#ask_pick)

#### `send_text` → [endpoints-send.md](endpoints-send.md#send_text)

#### `send_escape`

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `pane` | string | 必須 | |
| `session` | string | 任意 | §4.1 |
| `confirm` | bool | 必須 | `true` でなければ `confirm_required` |

```json
{"ok": true, "state": "idle", "interrupted": true}
```

- ツールの説明に「**オーナーの OK があるときだけ使う**」と書く。
- 実行は `note_log` に `Esc を送った（中断）` として自動で残る。
- 送って状態が変わらなければ `{"ok": false, ...}`。
- 質問中（`asking`）は、質問の枠にフォーカスがある限り（質問が出た直後の既定の状態）、1 回目の Esc は質問を取り消さず、入力欄へフォーカスを移すだけ（omp v19。tern の画面・普通の画面、1 問・複数問のどれでも同じ。`testdata/screens/omp/ask-v19-unfocused.txt`）。そのため、1 回送って 2 秒たっても質問のままなら、Esc をもう 1 回だけ送る（取り消されて `ask` は `Ask input was cancelled` で終わる）。すでに入力欄にフォーカスがあれば 1 回目で取り消され、2 回目は送らない。2 回送っても質問のままなら `{"ok": false, "state": "asking", "interrupted": false}`。作業中・`idle` は 1 回だけ送る（作業中のエージェントを続けて中断しない）。メモのログは何回送っても 1 行（P-134）。

#### `pane_start`

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `pane` | string | 必須 | `shell` のペインのみ |
| `session` | string | 任意 | §4.1 |
| `agent` | string | 必須 | `omp`・`claude`・`codex` |
| `cwd` | string | 必須 | 許可したフォルダ（`allowed_roots`）の下の既存ディレクトリ。選べる候補は `dir_list` で調べる |
| `title` | string | 必須 | 80 字まで、制御文字なし。タイトルは `agent: <title>` になる |
| `model` | string | 任意 | 起動時のモデル（例 `anthropic/claude-opus-5-5`）。100 字まで、全体が `^[A-Za-z0-9._:/@-]+$`（`@` は omp の `@slow` などのセレクタ用）。空文字は `invalid_model`。カタログとの照合・実在確認はしない。省略（または `null`）すると旗を付けず、エージェントの既定（omp なら `config.yml`）で起動する |
| `thinking` | string | 任意 | 起動時の思考の強さ。`off`・`minimal`・`low`・`medium`・`high`・`xhigh`・`max`・`auto` のどれかと完全一致（小文字）。空文字・それ以外は `invalid_thinking`。`claude` は `low`・`medium`・`high`・`xhigh`・`max` だけ、`codex` は指定できない（下表）。省略（または `null`）すると旗を付けない |

```json
{"ok": true, "state": "idle", "agent": "omp", "cwd": "/mnt/nvme/ousiassllc/funid-sweep-982", "title": "agent: funid #982"}
```

`cd <cwd>` → エージェントの起動コマンド、の順に送り、`start_timeout` 以内に `idle` になったかを返す（ならなければ `ok: false`）。`cwd` はシェルに渡す前にクォートし、制御文字・`'` を含むものは `invalid_args`。

**起動時の `model`・`thinking`**（`dispatch` の `shell` からの起動でも同じ。Issue #124）。起動コマンド（`[agents.<name>] command` で上書きしたあとのもの）の末尾に、指定された旗だけを足した 1 行を送る。引用符もほかの旗も足さない。`command` がすでに `--model` を含んでいても末尾に足す（二重指定はクライアントの責任）。

| agent | `model` | `thinking` |
|-------|---------|------------|
| `omp` | ` --model=<値>` | ` --thinking=<値>` |
| `claude` | ` --model=<値>` | ` --effort=<値>`（`low`・`medium`・`high`・`xhigh`・`max` のときだけ。`off`・`minimal`・`auto` は対応する値が無いので `invalid_thinking`。非公式の `--thinking` は使わない） |
| `codex` | ` --model=<値>`（`-m` は使わない） | 専用の起動旗が無いので `thinking_not_applicable`（汎用の `--config` は使わない） |

- 値は何かを送る前にすべて検査する。1 つでも落ちたら、タイトル・`cd`・起動コマンドのどれも送らず、ペインは変わらない。検査の順は `model` の値（`invalid_model`）→ `thinking` の値（`invalid_thinking`）→ エージェントとの組み合わせ（`claude` の `invalid_thinking`・`codex` の `thinking_not_applicable`）。値の検査はペインの状態を見る前に行う。
- 指定して起動したときだけ、応答に `model`・`thinking`（指定したものだけ）・`start_command`（実際に送った 1 行）を足し、`ok: true` ならメモの `model`・`thinking`（指定した項目だけ）に書く（`note_saved`。メモを書けなければ `false`）。指定しなければこれらのキーは出さず、メモも作らない。`start_command` は応答だけに出し、監査ログには残さない（FR-SAFE-8）。

```json
{"ok": true, "state": "idle", "agent": "omp", "cwd": "/mnt/nvme/ousiassllc/funid-sweep-982", "title": "agent: funid #982", "model": "anthropic/claude-opus-5-5", "thinking": "high", "start_command": "omp --model=anthropic/claude-opus-5-5 --thinking=high", "note_saved": true}
```

#### `pane_close`

| 引数 | 型 | 必須 |
|------|-----|------|
| `pane` | string | 必須 |
| `session` | string | 任意 |

```json
{"ok": true, "state": "shell", "steps": ["/exit", "cd ~", "clear", "title"], "note_archived": true}
```

終了コマンド → `cd ~` → `clear` → タイトル消し、を 1 つずつ「文字列 → 1 秒 → Enter → 1 秒」で送る（`shell` のペインは終了コマンドを飛ばす）。終了コマンドの前に、入力欄に残った文字を C-c 1 回で送らずに捨てる（そのあと 1 秒。貼り付けの確認メニューが開いていれば先に閉じる。画面が読めてメニューが無いと確かめるまで `accept_timeout` を上限に待ち、確かめられなければ何も打たずに `tmux_error`（`details.reason: "paste_menu_unconfirmed"`）。残したまま終了コマンドを打つと、残った指示が送信されて作業が動き出す。Issue #259）。終了コマンドのあとは、ペインの状態が `shell` に戻るまで、スナップショットを 500 ms ごとに取り直して待ってから `cd ~` 以降を送る（終了が遅れる `omp` に `cd ~` が入力されないようにする）。`shell` に戻ったあと、`cd ~` の前に C-c と C-u（1 回の send-keys、そのあと 1 秒）で入力欄を空にする（tern の応答 `tsp;e;…` が入力欄に残っていると、`cd ~` と `clear` がそれにくっついて `cd ~clear` になるため。Issue #193）。タイトル消しのあとに画面が入力欄の空のプロンプトになったか確かめ、ならなければ C-c・C-u・`cd ~`・`clear` を 1 回だけやり直す（`steps` には 1 回目の手順だけ載る。やり直しの確認も 1 回ごとに下の同じ上限まで待つ）。`shell` に戻ったかは `panes_status` と同じ状態の判定（前面コマンド・プロセス木 `/proc`、取れなければ画面で補う）で見る。`/proc` が読めないときは、前面コマンドが shell なら戻ったとみなし、終了後も画面に残ったエージェントの表示では判定しない（正常に終了したのに `exit_timeout` にならない）。待つ上限は `accept_timeout` と `start_timeout` の長いほう（既定 30 秒。Issue #187。サーバーの負荷が高いと 10 秒では足りず、時間切れを返したあとでペインが閉じてメモが残った）。上限までに戻らなければ、`cd ~`・`clear`・タイトル消しは送らず、エラー `exit_timeout`（`details.pane`・`details.state`）だけを返す。結果の JSON（`ok`・`state`・`steps`・`note_archived`）は返らない。メモは履歴へ移さず、最終報告ファイルも `archive/` へ移さない。終了コマンドはすでに送ってあるので、呼び出し側は `pane_close` を呼び直してよい（そのときペインが `shell` なら終了コマンドは飛ばす）。`shell` に戻ったあとは、最後に画面が `~` のプロンプトだけになったかを同じ上限まで待って確かめ、なっていなければ `ok: false`（片付けたあとの描き直しが高負荷で遅れても、上限までに片付けば `ok: true`・`note_archived: true`。上限を超えて `ok: false` を返したあと、ペインが閉じていてメモがペインに残っていたら、呼び直すと `ok: true` でメモを 1 回だけ履歴へ移す。呼び直しをさらに重ねてもメモは失われない。Issue #187・P-135）。確かめられたとき（`ok: true`）だけ、ペインのメモを履歴へ移そうとし、最終報告ファイルを `archive/` へ移す。`idle`・`shell` 以外は `invalid_state`。

`note_archived` は「ペインのメモを履歴へ移したか」で、`ok` とは別の値。この呼び出しで移したときと、同じペインを前の `pane_close` がすでに閉じてメモを移していたとき（応答を受け取れずに呼び直した・同時に 2 本呼んだ。そのあと新しいエージェントを動かしていない間。Issue #180 仕様 8）が `true`。`ok: true` でも `note_archived: false` になるのは次の 2 つ（どちらもエラーにはならず、`ok` は変わらない）。閉じられたかは `ok` で見る。

- **移すメモがなかった**：そのペインにメモがなかった（メモを書いていないペイン）。ログは出ない。呼び直しても害はない。前の `pane_close` が移したメモは、そのあと同じペインで `pane_start`・`dispatch`・エージェントの起動（`idle` での `pane_close`）をするか、tmux サーバーが起動し直すまでは `true` として返す（覚えているのはサーバーのメモリだけで、サーバーを起動し直したあとの呼び直しは `false`）。
- **メモを履歴へ移すのに失敗した**（`notes.json` に書けないなど）：メモは移っていないので `false`。サーバーのログに WARN「メモを履歴へ移せませんでした」が出る。

**失敗の応答**：エラー（`exit_timeout`・`tmux_error`・`invalid_state` など）には `details.note_archived`（`boolean`）が付く。`false` ならメモは移しておらず、ペインに残っている（Issue #259）。

**残る制限**：(1) `pane_close` は待ちを含めて最長 1 分を超えることがある。クライアント側の打ち切りが先に来ると応答を受け取れないので、打ち切りは 90 秒以上にする（呼び直してよい）。(2) omp の設定 `input.confirmClear` を `off`（既定）以外にすると、C-c 1 回では入力欄が空にならず、残った文字が終了コマンドと一緒に送られることがある。(3) 高負荷で tmux の呼び出しが 3 秒を超えると `tmux_error` になる。

`ok: false` のときはメモを移そうとしないので、`note_archived` は `false`。`note_archived: true` は、この呼び出しか、同じ閉じた状態のうちの前の `pane_close` が履歴へ移せたときだけ。最終報告ファイルを `archive/` へ移すのに失敗しても `ok`・`note_archived` は変わらず、ログに WARN「最終報告を archive へ移せませんでした」が出る。自動クローズ（[§5.8](endpoints-autoclose.md)）が内部で呼ぶ `pane_close` は、最終報告を新しい `archive/` ファイルではなく、自動クローズが先に置いた控えの場所へ移して置き換える（`archive/` に同じ最終報告が 2 つできない。Issue #182）。このツールの引数にはなく、手での `pane_close` は今までどおり。自動クローズの `pane.idle_report` の `note_archived` は、その内部の呼び出しの `note_archived` と同じ値（Issue #183）。

「`~` のプロンプトだけ」には、fish（tide）・starship のように枠で囲んだ複数行のプロンプトも含む。含むのは次を全部満たすものだけ：3 行以内、先頭行が `╭┌╔┏` で始まり `~` を含む、末尾行が `╰└╚┗` で始まりプロンプトの記号（`$ # % > ❯ ❮ ➜ »`。`❮` は tide の vi モード記号）で終わる、間の行は無いか縦線（`│├┃║`）だけ。枠の中に出力が残っていれば片付いていない。枠は右端まで閉じていてもよい（tide の `tide_right_prompt_frame_enabled`。先頭行が `╮┐╗┓`、末尾行が `╯┘╝┛` で終わる。両方そろったときだけで、末尾行は右端の水平線・空白・`╯┘╝┛` を除いた残りがプロンプトの記号で終わること）。枠の中身が出力や入力のもの（`~` を含まない上枠、記号で終わらない末尾行、間に文字のある行）は、閉じていてもプロンプトとみなさない。

#### `file_get`（`/ops` のみ）

ompが撮ったスクショ・動画をサーバーから取るツール（scp 不要）。ペインには何も送らない（読むだけ）。`/report` には出さない（`ops` スコープのトークンでも `/report` では `unknown_tool`）。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `path` | string | 必須 | サーバー上のファイルの絶対パス 1 つ。`session` は取らない |

```json
{"path": "/mnt/nvme/ousiassllc/funid/shot.png", "mime": "image/png", "size": 183204, "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08", "data_base64": "iVBORw0KGgo..."}
```

キー順は `path`・`mime`・`size`・`sha256`・`data_base64`。`path` は実パス（シンボリックリンクを解決したもの）、`size` はバイト数、`sha256` は元のバイト列の SHA-256（小文字の hex。サーバー上のファイルをそのままハッシュした値と一致する）、`data_base64` は標準の base64（パディングあり）。`mime` は拡張子ではなく中身（先頭バイト）から決める。

**許可リスト**（取れるのは、この下の実パスだけ。P-91）

- 呼び出し元のトークンが触れるセッション（[§4.1](endpoints.md#41-session-引数と許可セッション)）のペインの、現在の `cwd` の下。ただし `cwd` が `/` かホームディレクトリそのものなら、その `cwd` は入れない（下記）
- レポート置き場 `report_dir`（既定 `/tmp/swarm-console/reports`）の下
- `config.toml` の `file_get_roots` に足した根の下（既定は空）

判定は `filepath.EvalSymlinks` で実パスにしたうえで、同じく実パスにした根の配下かどうかで行う（根自体がシンボリックリンクでもよい。`/a/b` と `/a/bc` は別。文字列の接頭辞では比べない）。`denied_paths` の一致・配下も断る。

**広すぎる `cwd` は根にしない**：ペインの `cwd` を `filepath.EvalSymlinks` で実パスにし、それが `/` またはホーム（`$HOME`。実パスにしたもの、解決前の値とも比べる。ホームが取れないときは `/` だけ）と完全に一致するときは、その `cwd` を許可リストに入れない（`cwd` が `/` やホームを指すシンボリックリンクでも同じ。実パスにできない `cwd` も入れない）。`~/projects/x` のようなホームの下の作業フォルダ、ホームの親は、これまでどおり入れる。`file_get_roots`・`report_dir` に明示したものは、`/` やホームでもそのまま許可する（除外はペインの `cwd` 由来の根だけ。外した `cwd` と同じパスが明示の根にあれば、そちらで許可される）。外した `cwd` の下を指したときは `path_forbidden`（`outside_roots`）。

**判定の順序と結果**（上から最初に当たったもの）

| 条件 | エラー（`details.reason`） |
|------|---------------------------|
| `path` が空・制御文字を含む・引数の型が違う | `invalid_args` |
| 相対パス | `path_forbidden`（`not_absolute`） |
| `..` の成分を含む（結果が許可リストの中に戻るものも断る） | `path_forbidden`（`dotdot`） |
| ファイル名が秘密のもの：`.env`・`.env.*`・`*.pem`・`*.key`・`id_*`・`config.toml`・`tokens.toml`・`profiles.toml`（大文字小文字は区別しない。入力の名前・実パスの名前の両方で見る。例 `id_rsa.png`、無害な名前のリンクで実体が `secret.key`） | `path_forbidden`（`secret`） |
| 実パスが許可リストの外 | `path_forbidden`（`outside_roots`）。存在しなくても同じ（外のパスの存在を漏らさない）。宛先が存在しないシンボリックリンクは宛先をたどって判定する（宛先が外なら存在しなくても `outside_roots`、中なら次の `not_found`）。たどりきれないリンク（循環・たどる回数の上限 40 回超え）も `outside_roots` |
| 実パスが `denied_paths` の一致・配下 | `path_forbidden`（`denied`） |
| 実パスが tokens.toml・profiles.toml・notes.json の実パスと一致（名前が普通でも） | `path_forbidden`（`secret`） |
| 許可リストの中だが存在しない | `not_found` |
| 実パスの拡張子（小文字）が `png`・`jpg`・`jpeg`・`webp`・`gif`・`mp4` 以外 | `unsupported_type`（`extension`） |
| 通常ファイルでない（ディレクトリ・FIFO・デバイス。FIFO で固まらないよう非ブロッキングで開く） | `unsupported_type`（`not_regular`） |
| サイズが上限（`file_get_max_bytes`、既定 20 MiB = 20971520 バイト）を超える。ちょうど上限は通る | `too_large`（`details.max`） |
| 先頭バイトが拡張子の形式と合わない（PNG：`\x89PNG\r\n\x1a\n`、JPEG：`FF D8 FF`、WebP：`RIFF????WEBP`、GIF：`GIF87a`・`GIF89a`、MP4：4 バイト目から `ftyp`。`.jpg`・`.jpeg` は JPEG） | `unsupported_type`（`content`） |

サイズは読む前に `stat` で判定する。読むときは、先に先頭 12 バイトだけ読んで拡張子の形式と比べ、合わなければ残りを読まずに `unsupported_type`（`content`）にする（拡張子だけ画像の大きなファイルを全部は読まない）。合えば、`stat` のサイズ＋1 バイトのバッファ 1 つへ残りを読む（読み込みを倍々に確保し直さない）。確認のあとに大きくされたときは、上限＋1 バイトまでだけ読み足して `too_large` にする（上限を超えて読まない）。同時に呼ばれる `file_get` の数は制限しない（1 回の最大はメモリ上でファイル本体・base64・JSON 本文の約 3 倍。上限は `file_get_max_bytes`）。シンボリックリンクは解決した実パスを `O_NOFOLLOW` で開く（最後の成分の差し替えを拒否）。開いたあとに `/proc/self/fd/<fd>` の実パスを読み、確認した実パスと違えば（確認後に途中のディレクトリがリンクへ差し替えられた場合）`path_forbidden`（`unreadable`）で断り、中身は読まない。**Linux の `/proc/self/fd` が必須**：読めない環境（`/proc` が無い・マウントされていない・Linux 以外）では、確かめられないので許さず、`internal`（`path_forbidden` ではない）を返す。つまり `file_get` はそのような環境では常に失敗し、確認を飛ばして読むことはない（NFR-SEC-17）。

**監査ログ**：成功・拒否のどちらも 1 行に、`client`（トークン名）・`tool: file_get`・`path`（解決できたときは実パス、断った場合は入力のまま。512 字で切る）・`size`（バイト。ファイルを開けたときだけ。`stat` で上限超えと分かったときは実際のサイズ、種類違いのときは `stat` のサイズ、成功のときは読んだ長さ。確認のあとに大きくされて上限を超えたときは実際のサイズが分からないので記録しない）・`code`（`ok` またはエラーコード）を残す。`data_base64`・ファイルの中身は残さない（NFR-SEC-12）。

#### `dir_list`（`/ops` のみ）

`pane_start` の `cwd` に選べるディレクトリを、1 階層ずつ返すツール。ペインには何も送らない（読むだけ）。`file_get` と同じく `/report` には出さない（`ops` スコープのトークンでも `/report` では `unknown_tool`）。許可するフォルダは全セッション共通の `allowed_roots` なので、`session` は取らない。ディレクトリの作成・削除・ファイルの一覧は範囲外。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `path` | string | 任意 | 一覧するディレクトリの絶対パス。省略すると `allowed_roots` そのものを返す |
| `limit` | int | 任意 | 返す件数の上限。既定 200、1〜500（範囲外・整数でないものは `invalid_args`、`details.field` = `"limit"`） |

```json
{"path": "/mnt/nvme/ousiassllc", "entries": [{"name": "funid-sweep-982", "path": "/mnt/nvme/ousiassllc/funid-sweep-982", "git": true}], "truncated": false}
```

キー順は `path`・`entries`・`truncated`（`entries` の各項目は `name`・`path`・`git`）。`path` は実パス（シンボリックリンクを解決したもの）で、`path` を省略したときは出さない。`entries` は名前順（バイト順）で、`path` の直下のサブディレクトリだけ（再帰しない。ファイルは返さない）。各項目の `path` は `<path>/<name>`（`path` を省略したときは `allowed_roots` の各根。名前順）で、そのまま `pane_start` の `cwd` や次の `dir_list` の `path` に渡せる。`git` は、そのディレクトリの直下に `.git`（ディレクトリでも、git worktree のファイルでも）があるとき `true`（中身は見ない）。載せる項目が `limit` を超えるときは先頭から `limit` 件を返し `"truncated": true`（ちょうど `limit` 件なら `false`）。空なら `"entries": []`。

**載せないもの**：隠しディレクトリ（`.` で始まる名前。`.git` など）、ファイル、`pane_start` の `cwd` として通らないもの。つまり `denied_paths` の一致・配下、宛先が存在しない・ディレクトリでないシンボリックリンク、実パスが `allowed_roots` の外へ出るシンボリックリンク（実パスが中に収まるリンクは載せる。`path` はリンクのまま）、秘密のファイル名と同じ名前のもの（`id_rsa`・`*.pem`・`*.key` など。下記）、`'`・制御文字を含む名前。載せないものは、エラーにせず一覧から省くだけ。`allowed_roots` が存在しない・`denied_paths` の下のときも、その根は省く。

**判定は `file_get`・`pane_start` と同じ実装を共有する**。`path` の検証は `file_get` の判定（§ 上の表の `invalid_args`〜`not_found` の順序。根は `allowed_roots`）と同じで、`details.reason` の語彙も同じ。

| 条件 | エラー（`details.reason`） |
|------|---------------------------|
| `path` が空・制御文字を含む・引数の型が違う・未知のキー | `invalid_args` |
| 相対パス | `path_forbidden`（`not_absolute`） |
| `..` の成分を含む | `path_forbidden`（`dotdot`） |
| 名前が秘密のもの（`file_get` と同じ規則。`id_*`・`*.pem`・`*.key`・`.env`・`.env.*`・`config.toml`・`tokens.toml`・`profiles.toml`） | `path_forbidden`（`secret`） |
| 実パスが `allowed_roots` の外（存在しなくても同じ。外のパスの存在を漏らさない。外へ出るシンボリックリンクを `path` に指定したときも） | `path_forbidden`（`outside_roots`） |
| 実パスが `denied_paths` の一致・配下 | `path_forbidden`（`denied`） |
| `allowed_roots` の中だが存在しない | `not_found` |
| 存在するがディレクトリでない | `path_forbidden`（`not_directory`） |
| 読み取れない（権限など） | `path_forbidden`（`unreadable`） |

**不変条件**：`dir_list` が返した `path` は、`pane_start`（`dispatch` の `shell` のとき）の `cwd` で `forbidden_path` にならず、その `path` を指定した `dir_list` も成功する。載せるかどうかは `pane_start` の `cwd` の判定と `dir_list` の `path` の判定の両方を通るかで決める。

**監査ログ**：成功・拒否のどちらも 1 行に、`client`・`tool: dir_list`・`path`（解決できたときは実パス、断った場合は入力のまま。512 字で切る。`path` を省略したときは空）・`code` を残す。`size` は持たない。

#### `dispatch` → §5.6
