# API 仕様：dispatch_task

[API 仕様](endpoints.md) の続き。§5 ツールのうち、§5.7 `dispatch_task` と順番待ち（順番待ちのツールは [endpoints-queue.md](endpoints-queue.md)）を定める。

改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール（続き）

### 5.7 `dispatch_task` と順番待ち（Issue #177）

#### `dispatch_task`（`/ops` のみ）

`repo`・`skill`・`issues`（`merge-closeout` は `pr`・`head`、`pr-batch`・`merge-sweep` は `prs`、`pr-flow`・`resolve-conflicts` は `pr` だけ、`impl` はどれも無し）・`comment` から、空きペインを選んで `dispatch` と同じ組み立て（`render.Dispatch`）・送信で依頼する。git・worktree はサーバーでは扱わない（NFR-SEC-7 のまま）。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `session` | string | 任意 | [API 仕様 §4.1](endpoints.md#41-session-引数と許可セッション)。空きペインを探す・依頼を持つセッション |
| `repo` | string | 必須 | `owner/name` |
| `base` | string | 任意 | ベースブランチ。`command` に `--base <base>` として付く（`merge-closeout`・`pr-flow`・`impl`・`resolve-conflicts` には付けられない。`pr-batch`・`merge-sweep` は付けられる） |
| `skill` | string | 必須 | `issue-sweep`・`refine-sweep`→`sweep`、`bug-fix-wt`・`impl`・`resolve-conflicts`→`fix`（`impl`・`resolve-conflicts` は Issue #254）、`merge-closeout`→`merge`、`pr-batch`→`pr-batch`（複数の PR 向けの条件。Issue #211）、`merge-sweep`→`merge-sweep`（複数の PR を 1 本の統合 PR にまとめる。ベースへのマージは許さない条件。Issue #216）、`pr-flow`→`pr-flow`（PR 1 本のレビュー・修正・コメント。`comment` の 1 行目が旗だけでできていて `--merge` があるときだけ `profile` が `pr-flow-merge`＝通常マージを許す条件になる。無いときはマージしない。Issue #224）、調査系 16 個（`code-review`・`code-review-en`・`code-review-git`・`code-review-git-en`・`doc-drift`・`doc-drift-en`・`doc-drift-git`・`doc-drift-git-en`・`spec-audit`・`spec-audit-en`・`spec-audit-git`・`atomic-review`・`halt-review`・`halt-review-en`・`design-review`・`design-review-en`）→`investigate`。それ以外（`pr-merge`・`merge-chain`・未知）は `invalid_args`（`details.field` は `skill`）。勝手に `merge` にはしない。受け付ける 25 個の名前は、`tools/list` の `dispatch_task` の `inputSchema` の `properties.skill.enum` に全部載る（機械で読める。受付の判定と同じ 1 つの表から作るので、片方だけ足して食い違わない。Issue #212） |
| `issues` | integer[] | `issue-sweep` は必須。`bug-fix-wt` は `comment` が空なら必須 | Issue 番号（1 以上・重複なし・20 個まで）。`bug-fix-wt` は `comment` に直す内容があれば省略できる（`null`・`[]` も同じ。`issues` も `comment` も空（未指定・空白のみ）なら `invalid_args`（`details.field = "issues"`）。Issue #240）。`refine-sweep`・調査系は省略できる（リポジトリ全体。`refine-sweep` は付けてもよい）。`merge-closeout`・`pr-batch`・`merge-sweep`・`pr-flow`・`impl`・`resolve-conflicts` に付けると（1 件でもあれば）`invalid_args` |
| `prs` | integer[] | `pr-batch`・`merge-sweep` は必須 | `pr-batch`・`merge-sweep` の PR 番号（1 以上・重複なし・1〜20 個）。無い・0 個・21 個以上・重複・0 以下は `invalid_args`（`details.field` は `prs`）。この 2 つ以外の skill に付けると（空配列でも）`invalid_args`（`field: "prs"`）。この 2 つに `pr`・`head`・`close`・`yes` を付けても `invalid_args`。`pr-flow`・`impl`・`resolve-conflicts` に付けても `invalid_args`（`field: "prs"`） |
| `front` | boolean | 任意 | 既定 `false`。`true` なら、そのセッションの順番待ちの先頭（`waiting` の中でいちばん前。先頭へ入れた依頼があればその後ろ＝先頭へ入れた順）に入れる。走っている依頼・`starting` は追い越さない。`waiting` がほかに無ければ末尾と同じ。同じ `repo` の先のスイープに止められている依頼（[スイープの待ち](endpoints-queue.md#スイープの待ちissue-199)）は、先頭でも前のスイープが終わるまで流れない（Issue #201） |
| `plugin_dir` | string | 任意 | Claude Code の plugin のフォルダの絶対パス（`.claude-plugin/plugin.json` があること）。`agent` が `claude` のときだけ（ほかは `invalid_args`）。置き場所は `config.toml` の `plugin_dir_roots`（既定 `~/.nefos-base/skills/`）の下だけ。絶対パスでない・制御文字か `'` を含む・無い・ディレクトリでない・`plugin_dir_roots` の外・`denied_paths` の下・`plugin.json` が一般ファイルでない／読めない／`name` が `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` に合わない、はどれも `invalid_args`（`details.field` は `plugin_dir`。理由は出し分けない）。`command` の 1 行目と空きペインの選び方が変わる（[`plugin_dir`](endpoints-queue.md#plugin_dirissue-203)。Issue #203） |
| `comment` | string | 任意（`issues` の無い `bug-fix-wt` と `impl` は必須） | 末尾の追加条件になる（1 行 1 条件。`extra_rules` と同じ検証）。`impl` では実装する内容をここに書く（未指定・空白と改行だけ・値なしのフラグだけは `invalid_args`（`field: "comment"`）。先頭の値なしフラグは `command` に写る）。`resolve-conflicts` のフラグは `command` に写さない。`issues` の無い `bug-fix-wt` では直す内容をここに書く（本文は `command` に入れない）。先頭に並べた値なしのフラグ（`--single-pr` など）は `command` にも写る。`pr-batch` は、先頭に並べた `--review fix\|ai`・`--max-fix <N>` も `command` に写る（下の組み立て）。`--base`・`--base=` は、`comment` のどこに書いても `invalid_args`（`details.field = "comment"`。`--baseline` など別の語には当たらない。ベースは `base` 引数）。`wait` の判定には使わない |
| `agent` | string | 必須 | `omp`・`claude`・`codex`。`idle` のペインは同じエージェントが起動しているものだけを空きとみなす（`cwd` も、`plugin_dir` があれば `plugin_dir` も同じときだけ） |
| `cwd` | string | 必須 | リポジトリ直下の、許可されたフォルダの下の既存ディレクトリ。省略は `invalid_args`（`details.field = "cwd"`）。`idle` のペインは、いまの作業フォルダがこの `cwd` と同じときだけ使う（違えば選ばず次の空きへ。空きが無ければ待つ。`cd` は送らない）。`pane_start` と同じ `CheckCWD`（無い・許可外は `forbidden_path`。git は走らない）。キューに入れる前に検証する |
| `title` | string | 任意 | 省略すると `{リポ名} {skill} {PR #n または #issues}`（例 `nefos-spec merge-closeout PR #175`）。省略した既定が 80 字を超えるときは、入らない後ろの Issue を `他 N 件` にまとめる（それでも超えるときは 80 字で切る。省略で `invalid_args` にしない）。渡す title は 80 字まで・制御文字なし |
| `model`・`thinking` | string | 任意 | 規則は `pane_start` と同じ。省略（または `null`）した項目は旗を付けず、エージェントの既定に任せる（`omp` は `~/.omp/agent/config.yml`。片方だけ指定したときは指定した方だけ付ける）。`shell` から起動するときだけ旗になる（`idle` のペインには渡さない） |
| `wait` | boolean | 任意 | 既定 `true`。空きが無いとき `true` なら順番待ち、`false` ならすぐ `no_free_pane` |
| `pr`・`head` | integer・string | `merge-closeout` のとき必須（`resolve-conflicts` は `pr` が必須。`pr-flow` は `pr` が必須で、`--merge` のときは `head` も必須） | PR 番号（1 以上）と、head の 40 桁の小文字 hex の完全 SHA。短い SHA・大文字・桁違いは `invalid_args`。`head` は `merge-closeout`・`pr-flow` 以外に付けると `invalid_args`。`pr` は `merge-closeout`・`pr-flow`・`resolve-conflicts` 以外に付けると `invalid_args`。`resolve-conflicts` は `pr` が必須（無い・1 未満は `field: "pr"`）で、`issues`・`prs`・`head`・`close`・`yes`・`base` が付いていると `invalid_args`（`details.field` はその引数）。`pr-flow` は `pr` が無い・1 未満・`issues`・`prs`・`close`・`yes`・`base` が付いているとき `invalid_args`（`details.field` はその引数）。`pr-flow` の `head` は `--merge` のとき必須（無い・40 桁の小文字 hex でないときは `invalid_args`（`field: "head"`）で、キューに入れず omp にも送らない）。`--merge` が無くても付いていれば同じ形の検査をして `--head` で渡す（無くても受け付ける）。`pr-flow` の `comment` の 1 行目が `--fix`・`--post-comments`・`--merge`・`--head <sha>` だけでできているときだけ、旗が `command` に写る（この順・重複なし。旗のあとに文が続く 1 行目は旗として読まず、何も写さず `--merge` も効かない。2 行目以降・ほかの旗は見ない）。1 行目の語の区切りは半角スペースとタブだけで、全角スペース（U+3000）は区切りにしない（全角スペースを含む語は旗でないので、旗を 1 つも読まない）。1 行目の `--head <sha>` が `head` と違うとき、または `head` が無いときは `invalid_args`（`field: "head"`） |
| `close` | string | 任意（`merge-closeout`） | close する Issue 番号を `"#120 #121"` の形で。文字列だけ（配列・数値・形違いは `invalid_args`）。省略と空文字は 1 件も close しない |
| `yes` | boolean | 任意（`merge-closeout`） | `true` で `command` に `--yes` を付ける |
| `autoclose` | boolean | 任意 | 既定 `true`。`false` なら受理しても自動クローズの対象にしない（自動クローズの対象は `dispatch_task` が受理したペインだけ。手で流す `dispatch` は対象外で `autoclose` を取らない。Issue #180）。受理したらメモに `accepted_via: "task"` を書く |
| `note` | object | 任意 | 受理したペインのメモに載せる項目（Issue #253。下の「`note`」） |

組み立て（`dispatch` の「指示文の組み立て」と同じ形）：

| 項目 | 内容 |
|------|------|
| `command` | `issue-sweep` など：`/<skill> #<issue>… <comment 先頭のフラグ>… [--base <base>]`（例 `/issue-sweep #172 #173 --single-pr --base main`。`refine-sweep` は `issues` を省略すると `/refine-sweep <comment 先頭のフラグ>… [--base <base>]`。`issues` の無い `bug-fix-wt` は `/bug-fix-wt <comment 先頭のフラグ>… [--base <base>]`。`impl` は `/impl <comment 先頭のフラグ>…`）。`resolve-conflicts`：`/resolve-conflicts #<pr>`。`merge-closeout`：`/merge-closeout <pr> --head <sha> [--close "#N #M"] [--yes]`（スキルの呼び出し。自動の挿入ではない）。`pr-flow`：`/pr-flow #<pr> [--fix] [--post-comments] [--merge] [--head <sha>]`（旗は `comment` の 1 行目が旗だけでできているときだけ写す。`--head <sha>` は `head` があるとき最後に付く。`--merge` があれば `profile` は `pr-flow-merge`、無ければ `pr-flow`）。`merge-sweep`：`/merge-sweep #<pr>… [--base <base>]`（`comment` の旗は `command` に写さない。`--max-fix <N>`（CI 落ちの直しの上限。既定 3）は `comment` の追加条件として渡る）。`pr-batch`：`/pr-batch #<pr>… [--review fix\|ai] [--max-fix <N>] [--base <base>]`。`--review`・`--max-fix` は `comment` の先頭に並べた旗（`--review fix`・`--max-fix 3`。書いた順に 1 回ずつ。`--review` は `fix`・`ai`、`--max-fix` は 0〜999）から写し、無ければ付けない。値が不正（`--review x`・`--max-fix abc`・`--review=fix`・値なし）か同じ旗が 2 回あれば `invalid_args`（`field: "comment"`）。`comment` 全文はこれまでどおり末尾の追加条件にもなる。`plugin_dir` があるときは、どの skill も 1 行目の `/<skill>` が `/<plugin.json の name>:<skill>` になる（例 `/nefos-base:issue-sweep #135 #136 --single-pr --base main`。`skill` の検証と `profile` の対応は素の名前のまま）。`merge-closeout` 以外の `command` に `/merge-closeout` は付かない |
| `task` | 固定の短い 1 文（`<repo> の #<n>… を <skill> で扱う（ベース <base>）。`、`<repo> の PR #<n> をマージする。`、`issues` の無い `bug-fix-wt` は `リポジトリ <repo> を bug-fix-wt で扱う（ベース <base>）。対象の Issue は無い。直す内容は、下の「条件」の末尾に書いてある。それをバグ報告として扱い、症状のヒアリングから始めない。`（`base` が無ければ括弧ごと無し。引数なしの `/bug-fix-wt` がユーザーへのヒアリングを始めないように書く）、`impl` は `リポジトリ <repo> を impl で扱う。対象の Issue は無い。実装する内容は、下の「条件」の末尾に書いてある。それを要件として扱い、要件のヒアリングから始めない。`、`<repo> の PR #<n> のコンフリクトを resolve-conflicts で解消する。コンフリクトは git merge --signoff で解消し、rebase と force push はしない。解消方法はユーザーに聞かない。git reset --hard は使わず origin/<head> から worktree を作る。push の前の確認はせず、通常の push をする。`（2 文目以降は `comment` に何を書いても必ず入る）、`<repo> の PR #<n> を pr-flow で扱う（<旗>）。`、`<repo> の PR #<n>… を pr-batch でマージまで進める（ベース <base>）。`、`<repo> の PR #<n>… を merge-sweep で1本の PR にまとめる（ベース <base>）。`）。人の名前・経緯は足さない |
| 条件 | 同じ `skill`＋`issues`（または `pr`）＋`comment`＋ペインなら `dispatch` と同じ順・同じ文面（共通 → profile → `comment` の各行）。`merge` は共通を付けない |
| `note` | `repo` と `items`（`#172`・`PR #175`。`pr-batch`・`merge-sweep` は PR ごとに `PR #n`）に、`note` 引数の項目を重ねる（下の「`note`」）。送信後に保存し（P-23）、`shell` から起動したときは指定した `model`・`thinking` も書く（省略した項目は書かない） |

##### `note`（Issue #253）

キー・型・上限・秘密検査は [`note_set`](endpoints.md) の `set` と同じ（例：`from`・`started_by`・`items`・`next`）。読み取り専用のキー（`updated_at`・`log`・`accepted_via`・`notify_to`）・未知のキー・型違い・上限超えは `invalid_args`、秘密に見える値は `secret_detected` で、何も積まず送らない。省略・`null`・`{}` は渡していない扱い。

- サーバーの `repo`・`items` の上に `note` を重ねる。`items` は `note` が勝つ（`null`・`[]` は消す）。`repo` は常に `dispatch_task` の `repo`（`note.repo` は検証だけして使わない）。
- `shell` から起動するときに指定した `model`・`thinking` 引数は、`note` の同じキーより優先してペインのメモに書く。指定しなければ `note` の値を書く。`accepted_via`・`notify_to` はサーバーだけが書く。
- 渡さないキーは、ペインのメモの前の値を残す（`note_set` のマージと同じ）。
- 重ねた結果は `queue.json` に保存し、順番待ち・再起動・再送のあとも残る。`note` を渡した依頼は [`queue_get`・`queue_list`](endpoints-queue.md#queue_listreportops) にも出る（`shell` から起動して受理した依頼は、ペインのメモと同じく起動時の `model`・`thinking` 引数を重ねた値）。再起動の整理で受理済みと分かった依頼も、ペインのメモに `note` と `accepted_via` を書く（このときは起動したかが分からないので、起動時の引数は重ねない。tmux サーバーが起動し直していれば、同じペイン ID は別のペインなので書かない）。`report_to`・`approval` は、検証した項目だけに書き直して保存する。
- `note.from` は「誰が頼んだか」をペインのメモに残すもので、呼び出し元が自分の完了の中継で読む。サーバーはそこへ通知を届けない。webhook の送り先は `notify_id`、無ければトークンに決めた通知先（[§5.11](endpoints-notify.md#511-dispatch_task-の-notify_id)。Issue #195・#198）。

応答はすぐ返る。順番待ちに入れたとき：

```json
{"ok": true, "queue_id": "q_0123456789abcdef0123456789abcdef", "state": "waiting", "position": 2}
```

空きペインへ流したとき（`dispatch` の応答に `queue_id`・`pane` を足した形。`state` はペインの状態、`started` は `shell` から起動したか。`plugin_dir` つきで `shell` から起動したときは `start_command` の末尾に ` --plugin-dir '<実パス>'` が出る）：

```json
{"ok": true, "queue_id": "q_...", "state": "working", "pane": "T2", "accepted": true, "started": false,
 "sent": "/issue-sweep #172 --single-pr --base main\n\n## やること\n...", "note_saved": true}
```

受理されなかった（`accepted: false`）ときは、そのペインを `pane_close` と同じ経路で閉じ、`shell` から 1 回だけ再送する（応答は再送の結果。受理されれば上の形）。再送も受理されなかった・閉じられなかったときは `ok: false`・`state: "failed"`、送れなかった（`tmux_error` など）ときはそのエラー（`details.queue_id` つき）。いずれも予約を解除し、依頼は `failed`（`queue_get` の `reason` は `not_accepted`・`close_failed`・`interrupted` かエラーコード）になる。

受理を確かめきれなかった（Enter は送った）ときは、3 つに分ける（Issue #258）。

- **送れていない根拠がある**（受理待ちの終わりに画面が読めて `idle` で、次のどれか：会話の記録を読めて指示が無い・`Enter` のあとずっと画面が読めて作業中にならなかった・入力欄に指示か貼り付けの印が残っていると読める）：受理されなかったものと同じく、閉じて 1 回だけ再送し、それでも駄目なら `failed`（`not_accepted`・`accepted: false`）。再送の回で送れなければ（Enter を送らなかった場合も）、`idle` を確かめて入力欄の指示を C-c で捨てる（ペインは閉じない）。
- **作業中と読める**（`working` など）：失敗と扱わない。ペインを閉じず・再送せず・`failed` にせず、受理と同じく作業中の依頼として持つ（応答は `accepted: null`、`state` はペインの状態）。`idle` でも上の根拠が無いもの（画面が読めない間があり、会話の記録でも入力欄でも確かめられない）は、読めない間に受理して終えたことがあるので、同じ扱いにして再送しない。
- **画面が読めない**（3 秒まで読み直しても `unknown`）：応答は `accepted: null`・`state: "unknown"`。依頼は `starting` のまま持ち、ペインを空けない。画面が読めたら決める：作業中なら受理済み、`idle` なら貼り直さずに確かめ直す。会話の記録にあれば受理済み、記録を読めて無いか、記録では確かめられないが入力欄に指示（または貼り付けの印）が残っていると読めれば、入力欄を片付けて上の「送れていない根拠がある」と同じ扱い（再送か `failed`）、どちらでもなければ受理は不明のまま作業中の依頼として持つ（再送しない）。`shell` に戻った・ペインが消えたなら `failed`（`not_accepted`）。

貼ったあとの Enter の送信が失敗しても（高負荷の時間切れなど）、期限まで受理を待ち、`idle` なら送り直す。最後まで受理されず `idle` のときだけ、入力欄を片付けてから `tmux_error` で `failed` にする。受理を確かめられなかった指示が残っているかもしれない `idle` のペインには、次の指示を貼る前に、入力欄にその指示か貼り付けの印が残っていると読めるときだけ C-c で片付ける（読めなければ C-c を打たない。画面が読めない・片付けられないときは貼らずにエラー。`dispatch`・`send_text` も同じ。入力欄を読めない tern の画面では、読まずに C-c を打つ）。

**残る制限**：入力欄に残った指示の後ろを人が書き足すと、残りと読めず C-c を打たないので、次の指示が後ろに続けて送られることがある。再送の回で `idle` と読めない（画面が読めない・作業中）ときはキーを送らないので、`failed` でも指示が入力欄に残ることがある（次の指示を貼る前に片付ける。ただし覚えているのはサーバーのメモリだけで、再起動すると片付けない）。確かめ直しの前にサーバーを再起動すると、作業中でなければ `failed`（`interrupted`）になる。画面が読めないままの依頼は `starting` のままで、取り消せない。会話の記録で確かめられない依頼（claude・codex、記録がまだ無い omp、短い指示）は、送れていなくても入力欄から読めなければ作業中として持つので、`idle` のペインで何も始まっていないことがある（`pane_tail` で確かめて送り直す）。逆に、作業が画面の取得の間に始まって終わると、送れていないと判断することがある。画面が `idle` のまま止まり記録にも出ていないだけの omp は、送れていないと判断して閉じることがある（ログに作業の跡があれば `working` と読むので閉じない）。遅れて処理される Enter がキーの列に残っていると、C-c より先に効いて指示が送信されることがある。

| 拒否 | エラー |
|------|--------|
| 引数・指示文・`cwd`・メモの検証に落ちた | `invalid_args`（`details.field` は `skill`・`issues`・`prs`・`comment`・`plugin_dir`・`cwd` など）・`forbidden_path`・`forbidden_control_char`・`text_too_long`・`secret_detected` など。何も送らず、キューにも入れない |
| 同じ依頼がある | `duplicate_request`（`details.queue_id`・`state`・`pane`）。`title`・`base` が違っても同じ依頼。`comment` も見ない（ただし `issues` の無い `bug-fix-wt` と `impl` は `comment` の内容が鍵で、違えば別の依頼） |
| 空きが無く `wait: false` | `no_free_pane` |

#### 空きペインの選び方と共通のロック

- 空きは `shell` と `idle` を区別せず、`session` のペインを T1→T2→T3→T4→B1→B2→B3→B4 の順に見て最初の 1 つ。`idle` は、`agent` と同じエージェントが起動していて、いまの作業フォルダが依頼の `cwd` と同じで、`plugin_dir` が依頼と同じもの（依頼に `plugin_dir` が無ければ plugin なしで起動したペインだけ。あれば同じ `plugin_dir` で起動したペインだけ。[`plugin_dir`](endpoints-queue.md#plugin_dirissue-203)）だけ（違うペインは飛ばす。`shell` は `cwd` へ移って起動するので `cwd` を問わず、常に空き）。予約中（`starting`）と、`dispatch_task` が受理して作業中のペインは除く。順番待ちがあるときは、`waiting` の並び（作った順。`front: true`・`queue_move_front` で先頭へ入れた依頼は前）で先に入れた依頼から流す（あとから来た依頼が追い越さない。例外は[スイープの待ち](endpoints-queue.md#スイープの待ちissue-199)だけ）。
- 空き→予約中→作業中は、サーバーの 1 つのロックで一度に切り替える。tmux への送信はロックを持たずに行い（予約をロック内で確定 → 送信 → 結果をロック内で反映）、送信の間も別のペインの操作は止まらない。
- 既存の `dispatch`（`pane` 指定）も同じロックの対象で、そのペインが予約中・作業中なら `invalid_state`（[§5.6](endpoints-report.md#56-dispatchops-のみ)）。

#### 順番待ちのスイープ・`plugin_dir`・`queue_*`・`sweep_status`

`queue_list`・`queue_get`・`queue_move_front`・`sweep_status`・`queue_cancel`、スイープの待ち（Issue #199）、`plugin_dir`（Issue #203）、順番待ちの自動消化・再送・再起動、イベント、保存・重複・保持は [API 仕様：順番待ちのツール](endpoints-queue.md) に分けた（節番号は §5.7 のまま）。
